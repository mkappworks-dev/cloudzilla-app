package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/mkappworks-dev/cloudzilla-app/internal/attachment"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/storage"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrCacheOff      = errors.New("caching is off on this server (ci.max_cache_bytes_per_repo is 0)")
	ErrCacheFork     = errors.New("a fork pull request's Run has no cache")
	ErrCacheReadOnly = errors.New("a merge queue's Run saves no cache")
	ErrCacheKey      = errors.New("cache key must be 1 to 512 bytes of printable text")
	ErrCacheVersion  = errors.New("cache version must be a SHA-256 in hex")
	ErrCacheTooLarge = errors.New("cache is too large")
	ErrCacheNotFound = errors.New("cache not found")
)

var cacheVersion = regexp.MustCompile(`^[0-9a-f]{64}$`)

type CICacheService struct {
	caches  *store.CICacheStore
	runs    *store.WorkflowRunStore
	repos   *store.RepoStore
	pulls   *store.PullStore
	backend storage.Backend
	cfg     config.CIConfig
}

func NewCICacheService(caches *store.CICacheStore, runs *store.WorkflowRunStore, repos *store.RepoStore, pulls *store.PullStore, cfg config.CIConfig) *CICacheService {
	d := config.DefaultCI()
	if cfg.MaxCacheBytes <= 0 {
		cfg.MaxCacheBytes = d.MaxCacheBytes
	}
	if cfg.CacheRetention <= 0 {
		cfg.CacheRetention = d.CacheRetention
	}
	return &CICacheService{caches: caches, runs: runs, repos: repos, pulls: pulls, cfg: cfg}
}

func (s *CICacheService) WithBackend(b storage.Backend) *CICacheService {
	s.backend = b
	return s
}

func (s *CICacheService) Enabled() bool { return s.cfg.MaxCacheBytesPerRepo > 0 }

func (s *CICacheService) RepoCap() int64 { return s.cfg.MaxCacheBytesPerRepo }

func (s *CICacheService) Retention() time.Duration { return s.cfg.CacheRetention }

func (s *CICacheService) TooLarge() error {
	if s.cfg.MaxCacheBytesPerRepo < s.cfg.MaxCacheBytes {
		return &LimitError{Err: ErrCacheTooLarge,
			Msg: fmt.Sprintf("a cache can be at most %s (ci.max_cache_bytes_per_repo)", FormatBytes(s.cfg.MaxCacheBytesPerRepo))}
	}
	return &LimitError{Err: ErrCacheTooLarge, Msg: fmt.Sprintf("a cache can be at most %s (ci.max_cache_bytes)", FormatBytes(s.cfg.MaxCacheBytes))}
}

func (s *CICacheService) maxBytes() int64 {
	return min(s.cfg.MaxCacheBytes, s.cfg.MaxCacheBytesPerRepo)
}

// privateScope keeps the caches of a private branch from a visible one that takes its name later.
func privateScope(ref string, list *int64) string {
	if list == nil {
		return ref
	}
	return fmt.Sprintf("%s (invite list %d)", ref, *list)
}

// An empty save scope is a Run that only reads: nothing restores what a merge queue's Run would save.
func (s *CICacheService) scopes(ctx context.Context, tok *JobToken) (string, []string, error) {
	if !s.Enabled() {
		return "", nil, ErrCacheOff
	}
	if s.backend == nil {
		return "", nil, ErrStorageUnconfigured
	}
	run, err := s.runs.GetRun(ctx, tok.RunID)
	if err != nil {
		return "", nil, err
	}
	if run.NoSecrets || tok.NoSecrets {
		return "", nil, ErrCacheFork
	}
	repo, err := s.repos.GetByID(ctx, run.RepoID)
	if err != nil {
		return "", nil, err
	}
	def := "refs/heads/" + repo.DefaultBranch
	save := run.Ref
	if len(run.Lists) > 0 && run.PullRequestID == nil {
		save = privateScope(save, &run.Lists[0])
	}
	var also []string
	if run.PullRequestID != nil {
		pr, err := s.pulls.GetByID(ctx, *run.PullRequestID)
		if err != nil {
			return "", nil, err
		}
		save = fmt.Sprintf("refs/pull/%d/head", pr.Number)
		also = append(also, privateScope("refs/heads/"+pr.BaseBranch, pr.Lists.Base))
	}
	restore := []string{save}
	if run.Event == model.RunEventQueue {
		save, restore = "", nil
	}
	for _, sc := range append(also, def) {
		if !slices.Contains(restore, sc) {
			restore = append(restore, sc)
		}
	}
	// Otherwise a Workflow of another owner, in a Job without secrets, could save what a Job with secrets restores.
	if tok.CacheNamespace != "" {
		prefix := model.CacheNamespacePrefix + tok.CacheNamespace + ":"
		if save != "" {
			save = prefix + save
		}
		for i := range restore {
			restore[i] = prefix + restore[i]
		}
	}
	return save, restore, nil
}

func validCacheKey(k string) error {
	if k == "" || len(k) > runnerapi.MaxCacheKeyBytes || !utf8.ValidString(k) {
		return ErrCacheKey
	}
	for _, r := range k {
		if !unicode.IsPrint(r) {
			return ErrCacheKey
		}
	}
	return nil
}

func (s *CICacheService) Restore(ctx context.Context, tok *JobToken, key string, restoreKeys []string, version string) (*model.CICache, io.ReadCloser, error) {
	if !cacheVersion.MatchString(version) {
		return nil, nil, ErrCacheVersion
	}
	if len(restoreKeys) > runnerapi.MaxCacheRestoreKeys {
		return nil, nil, ErrCacheKey
	}
	for _, k := range append([]string{key}, restoreKeys...) {
		if err := validCacheKey(k); err != nil {
			return nil, nil, err
		}
	}
	_, scopes, err := s.scopes(ctx, tok)
	if err != nil {
		return nil, nil, err
	}
	for {
		c, err := s.find(ctx, tok.RepoID, scopes, key, restoreKeys, version)
		if err != nil {
			return nil, nil, err
		}
		if c == nil {
			return nil, nil, ErrCacheNotFound
		}
		body, err := s.backend.Get(ctx, c.StorageKey)
		if errors.Is(err, storage.ErrNotFound) {
			if _, err := s.caches.Delete(ctx, c.RepoID, c.ID); err != nil {
				return nil, nil, err
			}
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("open cache: %w", err)
		}
		if err := s.caches.Touch(ctx, c.ID); err != nil {
			slog.Warn("ci cache: last use not recorded", "cache", c.ID, "error", err)
		}
		return c, body, nil
	}
}

func (s *CICacheService) find(ctx context.Context, repoID int64, scopes []string, key string, restoreKeys []string, version string) (*model.CICache, error) {
	for _, sc := range scopes {
		if c, err := s.caches.Exact(ctx, repoID, sc, version, key); err != nil || c != nil {
			return c, err
		}
	}
	for _, prefix := range restoreKeys {
		for _, sc := range scopes {
			if c, err := s.caches.NewestWithPrefix(ctx, repoID, sc, version, prefix); err != nil || c != nil {
				return c, err
			}
		}
	}
	return nil, nil
}

func (s *CICacheService) Save(ctx context.Context, tok *JobToken, key, version string, size int64, r io.Reader) (*model.CICache, bool, error) {
	if !cacheVersion.MatchString(version) {
		return nil, false, ErrCacheVersion
	}
	if err := validCacheKey(key); err != nil {
		return nil, false, err
	}
	scope, _, err := s.scopes(ctx, tok)
	if err != nil {
		return nil, false, err
	}
	if scope == "" {
		return nil, false, ErrCacheReadOnly
	}
	if c, err := s.caches.Exact(ctx, tok.RepoID, scope, version, key); err != nil || c != nil {
		return c, false, err
	}
	if size > s.maxBytes() {
		return nil, false, s.TooLarge()
	}
	tmp, err := os.CreateTemp("", "cz-cache-*")
	if err != nil {
		return nil, false, fmt.Errorf("cache spool: %w", err)
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, sum), io.LimitReader(r, s.maxBytes()+1))
	if err != nil {
		return nil, false, fmt.Errorf("cache spool: %w", err)
	}
	if n > s.maxBytes() {
		return nil, false, s.TooLarge()
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, false, fmt.Errorf("cache spool: %w", err)
	}
	c := &model.CICache{RepoID: tok.RepoID, Scope: scope, Key: key, Version: version, Size: n,
		SHA256:     hex.EncodeToString(sum.Sum(nil)),
		StorageKey: fmt.Sprintf("ci/cache/repo/%d/%s.tar.gz", tok.RepoID, attachment.NewToken())}
	if err := s.backend.Put(ctx, c.StorageKey, tmp, n); err != nil {
		return nil, false, fmt.Errorf("store cache: %w", err)
	}
	evicted, err := s.caches.Insert(ctx, c, tok.RunID, s.cfg.MaxCacheBytesPerRepo)
	if err != nil {
		s.deleteObjects(ctx, []string{c.StorageKey})
		if errors.Is(err, store.ErrCacheExists) {
			return c, false, nil
		}
		return nil, false, err
	}
	s.deleteObjects(ctx, evicted)
	return c, true, nil
}

func (s *CICacheService) Listing(ctx context.Context, repoID int64, limit int) (model.CICacheUse, []model.CICache, error) {
	u, err := s.caches.Use(ctx, repoID)
	if err != nil || u.Count == 0 {
		return u, nil, err
	}
	recent, err := s.caches.ListRecent(ctx, repoID, limit)
	return u, recent, err
}

func (s *CICacheService) Delete(ctx context.Context, repoID, id int64) error {
	keys, err := s.caches.Delete(ctx, repoID, id)
	if err != nil {
		return err
	}
	if len(keys) == 0 {
		return ErrCacheNotFound
	}
	s.deleteObjects(ctx, keys)
	return nil
}

func (s *CICacheService) DeleteForRepo(ctx context.Context, repoID int64) error {
	keys, err := s.caches.DeleteForRepo(ctx, repoID)
	s.deleteObjects(ctx, keys)
	return err
}

func (s *CICacheService) Sweep(ctx context.Context, now time.Time) (int, error) {
	n, err := s.deleteBatches(ctx, func() ([]string, error) {
		return s.caches.DeleteUnused(ctx, now.Add(-s.cfg.CacheRetention), sweepBatch)
	})
	if err != nil {
		return n, err
	}
	m, err := s.SweepOrphans(ctx)
	return n + m, err
}

func (s *CICacheService) SweepOrphans(ctx context.Context) (int, error) {
	return s.deleteBatches(ctx, func() ([]string, error) { return s.caches.DeleteOrphans(ctx, sweepBatch) })
}

func (s *CICacheService) deleteBatches(ctx context.Context, del func() ([]string, error)) (int, error) {
	total := 0
	for {
		keys, err := del()
		if err != nil {
			return total, err
		}
		s.deleteObjects(ctx, keys)
		total += len(keys)
		if len(keys) < sweepBatch {
			return total, nil
		}
	}
}

func (s *CICacheService) deleteObjects(ctx context.Context, keys []string) {
	if s.backend == nil {
		return
	}
	for _, k := range keys {
		if err := s.backend.Delete(context.WithoutCancel(ctx), k); err != nil {
			slog.Warn("ci cache: delete object failed; leaving an orphan", "key", k, "error", err)
		}
	}
}
