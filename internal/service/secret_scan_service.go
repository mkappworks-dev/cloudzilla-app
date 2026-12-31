package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	backfillDetail  = "history scan"
	scanObjectCache = 8 << 20
)

// Without one, cloudzilla_token findings are dropped: a czp_ lookalike that matches no stored hash is not a secret.
type SecretTokenResolver interface {
	ResolveToken(ctx context.Context, repo *model.Repository, value string) (TokenOutcome, error)
}

type SecretScanNotifier interface {
	NotifySecretAlert(ctx context.Context, repo model.Repository, alert *model.SecretScanAlert, count int)
}

type SecretScanService struct {
	scans    *store.SecretScanStore
	repos    *store.RepoStore
	alerts   *SecretAlertService
	notifier SecretScanNotifier
	tokens   SecretTokenResolver
	rules    SecretRuleSource
	refs     *RefAccessService
	git      config.GitConfig
	cfg      config.SecretScanningConfig
	wake     chan struct{}
	// How often a running scan saves how far it is.
	saveEvery     time.Duration
	maxRemembered int
	maxOpenBytes  int
}

func NewSecretScanService(scans *store.SecretScanStore, repos *store.RepoStore, alerts *SecretAlertService, notifier SecretScanNotifier,
	git config.GitConfig, cfg config.SecretScanningConfig) *SecretScanService {
	if cfg.MaxBlobBytes < 1 {
		cfg.MaxBlobBytes = defaultSecretScanning().MaxBlobBytes
	}
	if cfg.PushTimeout <= 0 {
		cfg.PushTimeout = defaultSecretScanning().PushTimeout
	}
	if cfg.MaxBlobs < 1 {
		cfg.MaxBlobs = defaultSecretScanning().MaxBlobs
	}
	if cfg.BackfillTimeout <= 0 {
		cfg.BackfillTimeout = defaultSecretScanning().BackfillTimeout
	}
	if cfg.BackfillMaxBlobs < 1 {
		cfg.BackfillMaxBlobs = defaultSecretScanning().BackfillMaxBlobs
	}
	return &SecretScanService{scans: scans, repos: repos, alerts: alerts, notifier: notifier, git: git, cfg: cfg,
		wake: make(chan struct{}, 1), saveEvery: scanSaveInterval, maxRemembered: maxRemembered, maxOpenBytes: maxOpenTreeBytes}
}

func (s *SecretScanService) WithTokenResolver(r SecretTokenResolver) *SecretScanService {
	s.tokens = r
	return s
}

func (s *SecretScanService) WithRules(r SecretRuleSource) *SecretScanService {
	s.rules = r
	return s
}

func (s *SecretScanService) WithRefAccess(refs *RefAccessService) *SecretScanService {
	s.refs = refs
	return s
}

func (s *SecretScanService) MarkPending(ctx context.Context, repoID int64) error {
	if err := s.scans.MarkPending(ctx, repoID); err != nil {
		return err
	}
	s.Wake()
	return nil
}

func (s *SecretScanService) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *SecretScanService) HistoryScan(ctx context.Context, repoID int64) (model.SecretHistoryScan, error) {
	return s.scans.State(ctx, repoID)
}

// ScanAgain queues a full history scan, unless one is running or queued: then it reports false.
func (s *SecretScanService) ScanAgain(ctx context.Context, repoID int64) (bool, error) {
	queued, err := s.scans.ScanAgain(ctx, repoID)
	if queued {
		s.Wake()
	}
	return queued, err
}

// ScanRepo does one run from the start of the history. It leaves the scan state alone; RunBackfill sets it.
func (s *SecretScanService) ScanRepo(ctx context.Context, repo *model.Repository) (opened []*model.SecretScanAlert, incomplete bool, err error) {
	w, err := s.scanRepo(ctx, repo, model.SecretScanProgress{}, nil)
	return w.opened, w.incomplete || w.next != nil, err
}

func (s *SecretScanService) scanRepo(ctx context.Context, repo *model.Repository, from model.SecretScanProgress,
	save func(model.SecretScanProgress) error) (*historyWalk, error) {
	unread := &historyWalk{next: from.Next, incomplete: from.Incomplete}
	dir, err := RepoDir(s.git.ReposRoot, repo.OwnerName, repo.Name+".git")
	if err != nil {
		return unread, err
	}
	st, err := openForScan(dir, s.cfg.MaxBlobBytes)
	if err != nil {
		return unread, fmt.Errorf("secret scan: open repo: %w", err)
	}
	w, err := s.scanHistory(ctx, repo, st, from, save)
	if s.refs != nil {
		// A commit may have been published since the run listed the refs.
		s.refs.ReleaseSecrets(ctx, repo)
	}
	return w, err
}

// Far below go-git's default of 96 MiB: memory matters more here than reading speed.
func openForScan(dir string, maxBlobBytes int) (storage.Storer, error) {
	repo, err := gogit.Open(filesystem.NewStorage(osfs.New(dir), cache.NewObjectLRU(scanObjectCache)), nil)
	if err != nil {
		return nil, err
	}
	return &scanStorer{Storer: repo.Storer, maxBlobBytes: int64(maxBlobBytes)}, nil
}

type scanStorer struct {
	storage.Storer
	maxBlobBytes int64
}

// Not go-git's LargeObjectThreshold, which also avoids loading a huge loose file but makes some packed ones very slow.
func (s *scanStorer) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if t == plumbing.BlobObject {
		if size, err := objectSize(s.Storer, h); err == nil && size > s.maxBlobBytes {
			return nil, errBlobTooBig
		}
	}
	return s.Storer.EncodedObject(t, h)
}

// scanHistory is one run of a history scan, from where progress says the last one stopped. save may be nil.
func (s *SecretScanService) scanHistory(ctx context.Context, repo *model.Repository, st storage.Storer, from model.SecretScanProgress,
	save func(model.SecretScanProgress) error) (*historyWalk, error) {
	w := &historyWalk{
		svc: s, repo: repo, st: st, save: save, next: from.Next, incomplete: from.Next != nil && from.Incomplete,
		trees: map[scannedAt]struct{}{}, blobs: map[scannedAt]struct{}{}, diffs: map[pathKey]struct{}{},
	}
	// Not rulesOrDefault: nothing scans again after a history scan, so it fails and is retried.
	w.rules = secretscan.Default()
	var err error
	if s.rules != nil {
		if w.rules, err = s.rules.For(ctx, repo.ID); err != nil {
			return w, fmt.Errorf("secret scan: load rules: %w", err)
		}
	}
	if w.public, err = s.refs.publicRefs(ctx, repo); err != nil {
		return w, fmt.Errorf("secret scan: load private branches: %w", err)
	}
	return w, w.run(ctx)
}

// The re-check goes first: the scan must be the last word, since it is what reopens an alert.
func (s *SecretScanService) runClaim(ctx context.Context, c store.SecretScanClaim) {
	if c.Recheck && !s.recheckClaimed(ctx, c) {
		return
	}
	if c.History {
		s.scanClaimed(ctx, c)
	}
}

func (s *SecretScanService) scanClaimed(ctx context.Context, c store.SecretScanClaim) {
	record := context.WithoutCancel(ctx)
	repo, err := s.repos.GetByID(record, c.RepoID)
	if err != nil {
		s.fail(record, c, c.Progress, err)
		return
	}
	w, err := s.scanRepo(ctx, repo, c.Progress, func(p model.SecretScanProgress) error {
		return s.scans.Save(ctx, c, p, s.lease())
	})
	if len(w.opened) > 0 && s.notifier != nil {
		s.notifier.NotifySecretAlert(record, *repo, w.opened[0], len(w.opened))
	}
	switch {
	case errors.Is(err, store.ErrSecretScanLost):
		slog.Warn("secret scan: another server took over", "repo_id", c.RepoID)
		return
	case err != nil && ctx.Err() == nil:
		s.fail(record, c, w.progress(), err)
		return
	case err != nil || w.next != nil:
		err = s.scans.Pause(record, c, w.progress())
	default:
		err = s.scans.Finish(record, c, w.incomplete)
	}
	if err != nil {
		slog.Error("secret scan: record result failed", "repo_id", c.RepoID, "error", err)
	}
}

func (s *SecretScanService) fail(ctx context.Context, c store.SecretScanClaim, p model.SecretScanProgress, err error) {
	slog.Error("secret scan failed", "repo_id", c.RepoID, "error", err)
	if err := s.scans.Fail(ctx, c, p, "The scan failed.", failedScanRetry); err != nil {
		slog.Error("secret scan: record failure failed", "repo_id", c.RepoID, "error", err)
	}
}
