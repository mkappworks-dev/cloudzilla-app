package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"golang.org/x/sync/semaphore"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

const (
	symbolWaitingMax    = 20
	symbolBuildTimeout  = 15 * time.Minute
	symbolRetryAfter    = 30 * time.Second
	symbolBuildWait     = 400 * time.Millisecond
	symbolPutBatch      = 200
	symbolPutBytes      = 1 << 20 // the driver needs about 20 times this while it writes
	symbolObjectCache   = 8 << 20
	symbolLastPut       = 5 * time.Second
	symbolTouchBatch    = 1000
	symbolSweepBatch    = 5000
	symbolForgetTimeout = 10 * time.Minute
	symbolListingTTL    = 10 * time.Minute
	symbolListedBytes   = 64 << 20
	symbolPathBytes     = 64 << 20
	symbolTreeEntries   = 2_000_000
	symbolTreeDepthMax  = 200
	symbolFileBytes     = 150
)

type SymbolService struct {
	code  *CodeService
	store *store.SymbolStore
	cfg   config.CodeNavigationConfig
	site  *SiteSettingService
	now   func() time.Time

	listings symbolListings
	touching sync.RWMutex
	searches chan struct{}
	outlines outlineTurns
	shares   symbolShares

	mu      sync.Mutex
	wake    *sync.Cond
	builds  map[symbolCommit]*symbolBuild
	waiting []*symbolBuild
	running map[int64]bool
	failed  boundedCache[symbolCommit, time.Time]
}

func NewSymbolService(code *CodeService, st *store.SymbolStore, cfg config.CodeNavigationConfig) *SymbolService {
	s := &SymbolService{code: code, store: st, cfg: cfg, now: time.Now, builds: map[symbolCommit]*symbolBuild{}, running: map[int64]bool{}, searches: make(chan struct{}, symbolSearches), outlines: outlineTurns{turn: semaphore.NewWeighted(1)}, shares: newSymbolShares()}
	s.wake = sync.NewCond(&s.mu)
	s.failed.max = 1000
	return s
}

func (s *SymbolService) WithClock(now func() time.Time) *SymbolService {
	s.now = now
	return s
}

func (s *SymbolService) WithSiteSettings(site *SiteSettingService) *SymbolService {
	s.site = site
	return s
}

func (s *SymbolService) Configured() bool { return s.cfg.Enabled }

func (s *SymbolService) Enabled(ctx context.Context) bool {
	return s.cfg.Enabled && (s.site == nil || s.site.CodeNavigation(ctx))
}

func (s *SymbolService) EnabledFor(ctx context.Context, repo *model.Repository) bool {
	return repo.AllowCodeNavigation && s.Enabled(ctx)
}

type symbolCommit struct {
	repoID int64
	sha    plumbing.Hash
}

type symbolPath struct {
	path string
	store.SymbolBlob
}

type symbolListing struct {
	files    []symbolPath
	bytes    int
	paths    map[store.SymbolBlob][]string
	tooLarge bool
	loadedAt time.Time
	complete atomic.Bool
}

func newSymbolListing(files []symbolPath) *symbolListing {
	l := &symbolListing{files: files, paths: make(map[store.SymbolBlob][]string, len(files)), bytes: symbolFileBytes}
	for _, f := range files {
		l.bytes += len(f.path) + symbolFileBytes
		l.paths[f.SymbolBlob] = append(l.paths[f.SymbolBlob], f.path)
	}
	return l
}

func (l *symbolListing) blobs() []store.SymbolBlob {
	out := make([]store.SymbolBlob, 0, len(l.paths))
	for b := range l.paths {
		out = append(out, b)
	}
	return out
}

type symbolListings struct {
	mu      sync.Mutex
	entries map[symbolCommit]*symbolListing
	bytes   int
}

func (c *symbolListings) get(k symbolCommit, now time.Time) *symbolListing {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.entries[k]
	if l != nil && now.Sub(l.loadedAt) > symbolListingTTL {
		c.drop(k)
		return nil
	}
	return l
}

func (c *symbolListings) drop(k symbolCommit) {
	if l := c.entries[k]; l != nil {
		c.bytes -= l.bytes
		delete(c.entries, k)
	}
}

func (c *symbolListings) dropRepo(repoID int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.entries {
		if k.repoID == repoID {
			c.drop(k)
		}
	}
}

func (c *symbolListings) put(k symbolCommit, l *symbolListing) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[symbolCommit]*symbolListing{}
	}
	c.drop(k)
	for old := range c.entries {
		if c.bytes+l.bytes < symbolListedBytes {
			break
		}
		c.drop(old)
	}
	c.entries[k] = l
	c.bytes += l.bytes
}

func (s *SymbolService) listing(ctx context.Context, repoID int64, repo *gogit.Repository, commit *object.Commit) (*symbolListing, error) {
	key := symbolCommit{repoID, commit.Hash}
	if l := s.listings.get(key, s.now()); l != nil {
		return l, nil
	}
	files, tooLarge, err := listSymbolFiles(ctx, repo, commit, s.cfg.MaxFiles)
	if err != nil {
		return nil, err
	}
	l := newSymbolListing(files)
	l.tooLarge, l.loadedAt = tooLarge, s.now()
	s.listings.put(key, l)
	if !tooLarge {
		s.touch(ctx, repoID, l.blobs())
	}
	return l, nil
}

func (s *SymbolService) touch(ctx context.Context, repoID int64, blobs []store.SymbolBlob) {
	s.touching.RLock()
	concurrency.Go("symbols.touch", func() {
		defer s.touching.RUnlock()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		s.markUsed(ctx, repoID, blobs)
	})
}

func (s *SymbolService) markUsed(ctx context.Context, repoID int64, blobs []store.SymbolBlob) {
	for len(blobs) > 0 {
		n := min(len(blobs), symbolTouchBatch)
		if err := s.store.Touch(ctx, repoID, blobs[:n], s.cfg.KeepDays/4); err != nil {
			slog.Warn("symbol index: touch failed", "repo_id", repoID, "error", err)
			return
		}
		blobs = blobs[n:]
	}
}

func symbolEntry(e *object.TreeEntry) (store.SymbolBlob, bool) {
	language := symbols.Language(e.Name)
	if language == "" || e.Mode != filemode.Regular && e.Mode != filemode.Executable && e.Mode != filemode.Deprecated {
		return store.SymbolBlob{}, false
	}
	return store.SymbolBlob{Blob: e.Hash, Language: language}, true
}

func listSymbolFiles(ctx context.Context, repo *gogit.Repository, commit *object.Commit, limit int) (files []symbolPath, tooLarge bool, err error) {
	type folder struct {
		path  string
		hash  plumbing.Hash
		depth int
	}
	entries, pathBytes := 0, 0
	join := func(dir, name string) (string, bool) {
		if len(dir)+1+len(name) > maxTreePath {
			return "", false
		}
		p := path.Join(dir, name)
		pathBytes += len(p)
		return p, pathBytes <= symbolPathBytes
	}
	for todo := []folder{{hash: commit.TreeHash}}; len(todo) > 0; {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		dir := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		tree, err := repo.TreeObject(dir.hash)
		if err != nil {
			return nil, false, fmt.Errorf("tree %s: %w", dir.hash, err)
		}
		if entries += len(tree.Entries) + 1; entries > symbolTreeEntries {
			return nil, true, nil
		}
		for i := range tree.Entries {
			e := &tree.Entries[i]
			if e.Mode == filemode.Dir {
				if excludedDirs[e.Name] {
					continue
				}
				p, ok := join(dir.path, e.Name)
				if !ok || dir.depth == symbolTreeDepthMax {
					return nil, true, nil
				}
				todo = append(todo, folder{p, e.Hash, dir.depth + 1})
				continue
			}
			if b, ok := symbolEntry(e); ok {
				p, ok := join(dir.path, e.Name)
				if !ok || len(files) == limit {
					return nil, true, nil
				}
				files = append(files, symbolPath{p, b})
			}
		}
	}
	return files, false, nil
}

type symbolBuild struct {
	key     symbolCommit
	person  string
	repo    *model.Repository
	listing *symbolListing
	dir     string
	total   int
	done    atomic.Int64
	ended   chan struct{}
	cancel  context.CancelFunc
}

func (s *SymbolService) start(repo *model.Repository, sha plumbing.Hash, l *symbolListing, dir string, missing int, person string) (*symbolBuild, SymbolReason) {
	key := symbolCommit{repo.ID, sha}
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.builds[key]; b != nil {
		return b, 0
	}
	own := 0
	for _, b := range s.builds {
		if b.person == person {
			own++
		}
	}
	if own >= symbolOwnBuilds {
		return nil, SymbolOwnBusy
	}
	if len(s.waiting) >= symbolWaitingMax {
		return nil, SymbolBusy
	}
	b := &symbolBuild{key: key, person: person, repo: repo, listing: l, dir: dir, total: len(l.paths), ended: make(chan struct{})}
	b.done.Store(int64(b.total - missing))
	s.builds[key] = b
	s.waiting = append(s.waiting, b)
	s.wake.Signal()
	return b, 0
}

func (s *SymbolService) building(key symbolCommit) *symbolBuild {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.builds[key]
}

func (s *SymbolService) Run(ctx context.Context) {
	stop := context.AfterFunc(ctx, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.wake.Broadcast()
	})
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for range s.cfg.ConcurrentBuilds {
		wg.Go(func() {
			for {
				buildCtx, b := s.next(ctx)
				if b == nil {
					return
				}
				s.finish(buildCtx, b, s.build(buildCtx, b))
			}
		})
	}
	concurrency.Every(ctx, 10*time.Minute, 24*time.Hour, func(ctx context.Context) {
		if n, err := s.Cleanup(ctx); err != nil {
			slog.Error("symbol index: cleanup failed", "error", err)
		} else if n > 0 {
			slog.Info("symbol index: removed unused files", "files", n)
		}
	})
}

func (s *SymbolService) next(ctx context.Context) (context.Context, *symbolBuild) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ctx.Err() == nil {
		if i := s.nextWaiting(); i >= 0 {
			b := s.waiting[i]
			s.waiting = append(s.waiting[:i:i], s.waiting[i+1:]...)
			s.running[b.key.repoID] = true
			ctx, b.cancel = context.WithCancel(ctx)
			return ctx, b
		}
		s.wake.Wait()
	}
	return ctx, nil
}

func (s *SymbolService) nextWaiting() int {
	busy := map[string]bool{}
	for _, b := range s.builds {
		if b.cancel != nil {
			busy[b.person] = true
		}
	}
	first := -1
	for i, b := range s.waiting {
		if s.running[b.key.repoID] {
			continue
		}
		if !busy[b.person] {
			return i
		}
		if first < 0 {
			first = i
		}
	}
	return first
}

func (s *SymbolService) Stop(repoID int64) []*symbolBuild {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waiting = slices.DeleteFunc(s.waiting, func(b *symbolBuild) bool {
		if repoID != 0 && b.key.repoID != repoID {
			return false
		}
		delete(s.builds, b.key)
		close(b.ended)
		return true
	})
	var running []*symbolBuild
	for _, b := range s.builds {
		if repoID == 0 || b.key.repoID == repoID {
			b.cancel()
			running = append(running, b)
		}
	}
	return running
}

func (s *SymbolService) Forget(repoID int64) {
	running := s.Stop(repoID)
	concurrency.Go("symbols.forget", func() {
		for _, b := range running {
			<-b.ended
		}
		ctx, cancel := context.WithTimeout(context.Background(), symbolForgetTimeout)
		defer cancel()
		_, err := sweepSymbols(func() (int64, error) { return s.store.DeleteTurnedOff(ctx, repoID, symbolSweepBatch) })
		if err != nil {
			slog.Error("symbol index: forget failed", "repo_id", repoID, "error", err)
		}
		s.listings.dropRepo(repoID)
	})
}

// Call after stored names were removed, or lookups go on counting them as stored.
func (s *SymbolService) Reread(repoID int64) { s.listings.dropRepo(repoID) }

func sweepSymbols(batch func() (int64, error)) (total int64, err error) {
	for {
		n, err := batch()
		total += n
		if err != nil || n < symbolSweepBatch {
			return total, err
		}
	}
}

func (s *SymbolService) finish(ctx context.Context, b *symbolBuild, err error) {
	if err == nil {
		b.listing.complete.Store(true)
	} else if ctx.Err() == nil {
		s.failed.put(b.key, s.now())
		slog.Warn("symbol index: build failed", "repo_id", b.key.repoID, "commit", b.key.sha, "error", err)
	}
	b.cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	close(b.ended)
	delete(s.builds, b.key)
	delete(s.running, b.key.repoID)
	s.wake.Broadcast()
}

func (s *SymbolService) justFailed(key symbolCommit) bool {
	at, ok := s.failed.get(key)
	return ok && s.now().Sub(at) < symbolRetryAfter
}

func (s *SymbolService) build(ctx context.Context, b *symbolBuild) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, symbolBuildTimeout)
	defer cancel()
	repo, err := s.openForReading(ctx, b.repo)
	if err != nil {
		return err
	}
	return s.read(ctx, b.key.repoID, repo, b.listing, b.dir, func(total, missing int) {
		b.done.Store(int64(total - missing))
	})
}

// Each file is read once, so go-git's default cache of 96 MiB would only hold what is done with.
func (s *SymbolService) openForReading(ctx context.Context, repo *model.Repository) (*gogit.Repository, error) {
	dir, err := s.code.repoPath(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		return nil, gogit.ErrRepositoryNotExists
	}
	return gogit.Open(filesystem.NewStorage(osfs.New(dir), cache.NewObjectLRU(symbolObjectCache)), nil)
}

func (s *SymbolService) read(ctx context.Context, repoID int64, repo *gogit.Repository, l *symbolListing, dir string, progress func(total, missing int)) error {
	missing, err := s.store.Missing(ctx, repoID, l.blobs())
	if err != nil {
		return err
	}
	total, left := len(l.paths), len(missing)
	progress(total, left)
	var near, far []symbolPath
	for _, f := range l.files {
		if !missing[f.SymbolBlob] {
			continue
		}
		delete(missing, f.SymbolBlob)
		if path.Dir(f.path) == dir {
			near = append(near, f)
		} else {
			far = append(far, f)
		}
	}

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	type source struct {
		symbolPath
		content []byte
		skip    bool
	}
	sources, parsed := make(chan source, symbols.MaxParses), make(chan store.SymbolFile, symbols.MaxParses)
	var readers, parsers sync.WaitGroup
	readers.Go(func() {
		defer close(sources)
		defer func() {
			if r := recover(); r != nil {
				cancel(fmt.Errorf("read panic: %v", r))
			}
		}()
		for _, f := range append(near, far...) {
			src := source{symbolPath: f}
			content, err := readSymbolBlob(repo, f.Blob)
			if errors.Is(err, errSymbolSkip) {
				src.skip = true
			} else if err != nil {
				cancel(fmt.Errorf("read %s: %w", plumbing.Hash(f.Blob), err))
				return
			}
			src.content = content
			select {
			case sources <- src:
			case <-ctx.Done():
				return
			}
		}
	})
	for range min(symbols.MaxParses, max(1, runtime.GOMAXPROCS(0)/4)) {
		parsers.Go(func() {
			for src := range sources {
				file := store.SymbolFile{SymbolBlob: src.SymbolBlob, Skipped: src.skip}
				if !src.skip {
					found, err := symbols.Parse(ctx, src.path, src.content)
					switch {
					case err == nil:
						file.Packed = symbols.Pack(repoID, symbols.Family(src.path), found)
					case symbols.Skipped(err):
						file.Skipped = true
					default:
						cancel(err)
						return
					}
				}
				select {
				case parsed <- file:
				case <-ctx.Done():
					return
				}
			}
		})
	}
	go func() {
		parsers.Wait()
		close(parsed)
	}()
	defer readers.Wait()
	defer cancel(nil)

	batch, batchBytes := make([]store.SymbolFile, 0, symbolPutBatch), 0
	put := func(ctx context.Context) error {
		if err := s.store.Put(ctx, repoID, batch); err != nil {
			return err
		}
		left -= len(batch)
		progress(total, left)
		clear(batch)
		batch, batchBytes = batch[:0], 0
		return nil
	}
	for file := range parsed {
		batch, batchBytes = append(batch, file), batchBytes+file.Size()
		if len(batch) == symbolPutBatch || batchBytes >= symbolPutBytes {
			if err := put(ctx); err != nil {
				return err
			}
		}
	}
	late, stop := context.WithTimeout(context.WithoutCancel(ctx), symbolLastPut)
	defer stop()
	return cmp.Or(context.Cause(ctx), put(late))
}

var errSymbolSkip = errors.New("content has no symbols")

func readSymbolBlob(repo *gogit.Repository, hash plumbing.Hash) ([]byte, error) {
	size, err := objectSize(repo.Storer, hash)
	if err != nil {
		return nil, err
	}
	if size > symbols.MaxBytes {
		return nil, errSymbolSkip
	}
	blob, err := repo.BlobObject(hash)
	if err != nil {
		return nil, err
	}
	r, err := blob.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	content, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	if _, ok := ParseLFSPointer(content); ok {
		return nil, errSymbolSkip
	}
	return content, nil
}

func (s *SymbolService) Cleanup(ctx context.Context) (int64, error) {
	unused, err := sweepSymbols(func() (int64, error) {
		for !s.touching.TryLock() {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
		defer s.touching.Unlock()
		return s.store.DeleteUnused(ctx, s.cfg.KeepDays, symbolSweepBatch)
	})
	if err != nil {
		return unused, err
	}
	off, err := sweepSymbols(func() (int64, error) { return s.store.DeleteTurnedOff(ctx, 0, symbolSweepBatch) })
	return unused + off, err
}
