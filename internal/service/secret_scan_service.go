package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"

	"github.com/go-git/go-billy/v5/osfs"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/objfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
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
	return &SecretScanService{scans: scans, repos: repos, alerts: alerts, notifier: notifier, git: git, cfg: cfg, wake: make(chan struct{}, 1)}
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

// The bool is whether the scan stopped at its budget.
func (s *SecretScanService) ScanState(ctx context.Context, repoID int64) (string, bool, error) {
	return s.scans.State(ctx, repoID)
}

// Leaves the scan state alone; RunBackfill sets it.
func (s *SecretScanService) ScanRepo(ctx context.Context, repo *model.Repository) (opened []*model.SecretScanAlert, incomplete bool, err error) {
	dir, err := RepoDir(s.git.ReposRoot, repo.OwnerName, repo.Name+".git")
	if err != nil {
		return nil, false, err
	}
	st, err := openForScan(dir, s.cfg.MaxBlobBytes)
	if err != nil {
		return nil, false, fmt.Errorf("secret scan: open repo: %w", err)
	}
	w, err := s.scanHistory(ctx, repo, st)
	if s.refs != nil {
		// The walk may have met a commit on a private branch before it met it on a visible one.
		s.refs.ReleaseSecrets(ctx, repo)
	}
	return w.opened, w.incomplete, err
}

// Below go-git's default of 96 MiB on purpose: a few large files that change often are then slower to read.
func openForScan(dir string, maxBlobBytes int) (storage.Storer, error) {
	fs := osfs.New(dir)
	repo, err := gogit.Open(filesystem.NewStorage(fs, cache.NewObjectLRU(scanObjectCache)), nil)
	if err != nil {
		return nil, err
	}
	return &scanStorer{Storer: repo.Storer, dir: dotgit.New(fs), maxBlobBytes: int64(maxBlobBytes)}, nil
}

type scanStorer struct {
	storage.Storer
	dir          *dotgit.DotGit
	maxBlobBytes int64
}

// go-git loads a loose file whole before its size can be checked. Its LargeObjectThreshold avoids that, but makes some
// packed files very slow to read.
func (s *scanStorer) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	if s.looseBlobTooLarge(h) {
		return nil, plumbing.ErrObjectNotFound
	}
	return s.Storer.EncodedObject(t, h)
}

func (s *scanStorer) looseBlobTooLarge(h plumbing.Hash) bool {
	f, err := s.dir.Object(h)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	r, err := objfile.NewReader(f)
	if err != nil {
		return false
	}
	defer func() { _ = r.Close() }()
	t, size, err := r.Header()
	return err == nil && t == plumbing.BlobObject && size > s.maxBlobBytes
}

func (s *SecretScanService) scanHistory(ctx context.Context, repo *model.Repository, st storage.Storer) (*historyWalk, error) {
	// Not rulesOrDefault: nothing scans again after a history scan, so it fails and is retried.
	rules := secretscan.Default()
	if s.rules != nil {
		var err error
		if rules, err = s.rules.For(ctx, repo.ID); err != nil {
			return &historyWalk{}, fmt.Errorf("secret scan: load rules: %w", err)
		}
	}
	w := &historyWalk{
		svc: s, repo: repo, st: st, rules: rules,
		commits: map[plumbing.Hash]struct{}{}, trees: map[blobAt]struct{}{}, blobs: map[blobAt]struct{}{},
	}
	err := w.run(ctx)
	if errors.Is(err, errScanBudget) {
		w.incomplete = true
		err = nil
	}
	return w, err
}

const (
	maxTreeVisits = 2_000_000
	maxTreePath   = 4096
)

var errScanBudget = errors.New("secret scan budget reached")

type historyWalk struct {
	svc        *SecretScanService
	repo       *model.Repository
	st         storage.Storer
	rules      *secretscan.Ruleset
	commits    map[plumbing.Hash]struct{}
	trees      map[blobAt]struct{}
	blobs      map[blobAt]struct{}
	opened     []*model.SecretScanAlert
	incomplete bool
	ref        string
	sha        string
}

func (w *historyWalk) run(ctx context.Context) error {
	iter, err := w.st.IterReferences()
	if err != nil {
		return fmt.Errorf("secret scan: list refs: %w", err)
	}
	tips := map[plumbing.ReferenceName]plumbing.Hash{}
	err = iter.ForEach(func(r *plumbing.Reference) error {
		if r.Type() == plumbing.HashReference && strings.HasPrefix(r.Name().String(), "refs/") {
			tips[r.Name()] = r.Hash()
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("secret scan: list refs: %w", err)
	}
	// A fixed order keeps the location chosen for a shared blob the same from run to run.
	names := make([]plumbing.ReferenceName, 0, len(tips))
	for n := range tips {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return names[i] < names[j] })
	for _, name := range names {
		if err := w.walkFrom(ctx, name.String(), tips[name]); err != nil {
			return err
		}
	}
	return nil
}

func (w *historyWalk) walkFrom(ctx context.Context, ref string, tip plumbing.Hash) error {
	commit, err := object.GetCommit(w.st, tip)
	if err != nil {
		// An annotated tag points at a tag object, and a ref may point at a tree or blob: only commits carry history.
		tag, tagErr := object.GetTag(w.st, tip)
		if tagErr != nil {
			return nil
		}
		if commit, err = tag.Commit(); err != nil {
			return nil
		}
	}
	w.ref = ref
	stack := []*object.Commit{commit}
	for len(stack) > 0 {
		if err := ctx.Err(); err != nil {
			return errScanBudget
		}
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if _, seen := w.commits[c.Hash]; seen {
			continue
		}
		w.commits[c.Hash] = struct{}{}
		w.sha = c.Hash.String()
		if err := w.walkTree(ctx, c.TreeHash, ""); err != nil {
			return err
		}
		for i := len(c.ParentHashes) - 1; i >= 0; i-- {
			p, err := object.GetCommit(w.st, c.ParentHashes[i])
			if err != nil {
				continue
			}
			stack = append(stack, p)
		}
	}
	return nil
}

func (w *historyWalk) walkTree(ctx context.Context, h plumbing.Hash, prefix string) error {
	at := blobAt{hash: h}
	if w.rules.HasPaths() {
		at.path = prefix
	}
	if _, seen := w.trees[at]; seen {
		return nil
	}
	// One tree can sit at exponentially many paths, so the visits need a bound of their own.
	if ctx.Err() != nil || len(w.trees) >= maxTreeVisits {
		return errScanBudget
	}
	if len(prefix) > maxTreePath {
		w.incomplete = true
		return nil
	}
	w.trees[at] = struct{}{}
	tree, err := object.GetTree(w.st, h)
	if err != nil {
		return nil
	}
	for _, e := range tree.Entries {
		p := prefix + e.Name
		switch e.Mode {
		case filemode.Dir:
			if err := w.walkTree(ctx, e.Hash, p+"/"); err != nil {
				return err
			}
		case filemode.Regular, filemode.Executable, filemode.Deprecated:
			if err := w.scanBlob(ctx, e.Hash, p); err != nil {
				return err
			}
		}
	}
	return nil
}

func (w *historyWalk) scanBlob(ctx context.Context, h plumbing.Hash, path string) error {
	at := blobAt{h, path}
	if _, seen := w.blobs[at]; seen {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return errScanBudget
	}
	if len(w.blobs) >= w.svc.cfg.BackfillMaxBlobs {
		return errScanBudget
	}
	w.blobs[at] = struct{}{}
	blob, err := object.GetBlob(w.st, h)
	if err != nil || blob.Size > int64(w.svc.cfg.MaxBlobBytes) {
		return nil
	}
	rd, err := blob.Reader()
	if err != nil {
		return nil
	}
	content, err := io.ReadAll(rd)
	_ = rd.Close()
	if err != nil {
		return nil
	}
	for _, f := range w.rules.Scan(path, content, w.svc.cfg.MaxBlobBytes) {
		if err := w.record(ctx, f, path); err != nil {
			return err
		}
	}
	return nil
}

func (w *historyWalk) record(ctx context.Context, f secretscan.Finding, path string) error {
	var outcome TokenOutcome
	if f.Type == model.SecretTypeCloudzillaToken {
		if w.svc.tokens == nil {
			return nil
		}
		var err error
		if outcome, err = w.svc.tokens.ResolveToken(ctx, w.repo, f.Value); err != nil {
			return fmt.Errorf("secret scan: resolve token: %w", err)
		}
		if outcome == TokenUnknown {
			return nil
		}
	}
	loc := model.SecretSighting{CommitSHA: w.sha, FilePath: path, Line: f.Line, Ref: w.ref, Detail: backfillDetail}
	known, err := w.svc.scans.HasLocation(ctx, w.repo.ID, secretscan.Hash(w.repo.ID, f.Value), loc)
	if err != nil {
		return fmt.Errorf("secret scan: check location: %w", err)
	}
	if known {
		return nil
	}
	alert, created, err := w.svc.alerts.Record(ctx, w.repo.ID, f, loc, model.SecretEventFound)
	if err != nil {
		return fmt.Errorf("secret scan: record: %w", err)
	}
	switch outcome {
	case TokenRevoked:
		err = w.svc.alerts.AutoRevoke(ctx, alert.ID)
	case TokenExpired:
		err = w.svc.alerts.Close(ctx, alert.ID, 0, model.SecretResolutionRevoked)
	}
	if err != nil && !errors.Is(err, store.ErrSecretAlertState) {
		return fmt.Errorf("secret scan: close token alert: %w", err)
	}
	if created && outcome != TokenExpired {
		w.opened = append(w.opened, alert)
	}
	return nil
}

// The re-check goes first: the scan must be the last word, since it is what reopens an alert.
func (s *SecretScanService) runClaim(ctx context.Context, c store.SecretScanClaim) {
	if c.Recheck && !s.recheckClaimed(ctx, c) {
		return
	}
	if c.History {
		s.scanClaimed(ctx, c.RepoID)
	}
}

func (s *SecretScanService) scanClaimed(parent context.Context, repoID int64) {
	record := context.WithoutCancel(parent)
	repo, err := s.repos.GetByID(record, repoID)
	if err != nil {
		s.fail(record, repoID, err)
		return
	}
	ctx, cancel := context.WithTimeout(parent, s.cfg.BackfillTimeout)
	defer cancel()
	opened, incomplete, err := s.ScanRepo(ctx, repo)
	if parent.Err() != nil {
		return // shutting down: the lease expires and another run rescans from scratch
	}
	if err != nil {
		s.fail(record, repoID, err)
		return
	}
	if len(opened) > 0 && s.notifier != nil {
		s.notifier.NotifySecretAlert(record, *repo, opened[0], len(opened))
	}
	if err := s.scans.Finish(record, repoID, incomplete); err != nil {
		slog.Error("secret scan: record result failed", "repo_id", repoID, "error", err)
	}
}

func (s *SecretScanService) fail(ctx context.Context, repoID int64, err error) {
	slog.Error("secret scan failed", "repo_id", repoID, "error", err)
	if err := s.scans.Fail(ctx, repoID, "The scan failed.", failedScanRetry); err != nil {
		slog.Error("secret scan: record failure failed", "repo_id", repoID, "error", err)
	}
}
