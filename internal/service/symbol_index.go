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

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
)

const (
	symbolWaitingMax   = 20
	symbolBuildTimeout = 15 * time.Minute
	symbolRetryAfter   = 30 * time.Second
	// Most builds end within this, and then the first answer is the whole one.
	symbolBuildWait     = 400 * time.Millisecond
	symbolPutBatch      = 200
	symbolLastPut       = 5 * time.Second
	symbolTouchBatch    = 1000
	symbolSweepBatch    = 5000
	symbolForgetTimeout = 10 * time.Minute
	// Shorter than a day, so a list that says "complete" never outlives rows the daily cleanup removed.
	symbolListingTTL   = 10 * time.Minute
	symbolListedBytes  = 64 << 20
	symbolPathBytes    = 64 << 20
	symbolTreeEntries  = 2_000_000
	symbolTreeDepthMax = 200
	// About what a listed file takes besides its path.
	symbolFileBytes = 150
)

// SymbolService finds where a name is defined and used at a commit. What it stores says nothing about who may see it,
// so every answer starts from a commit the RefView opens and keeps to the files in that commit.
type SymbolService struct {
	code  *CodeService
	store *store.SymbolStore
	cfg   config.CodeNavigationConfig
	site  *SiteSettingService
	now   func() time.Time

	listings symbolListings
	touching sync.RWMutex

	mu      sync.Mutex
	wake    *sync.Cond
	builds  map[symbolCommit]*symbolBuild
	waiting []*symbolBuild
	// Repositories with a build that is running.
	running map[int64]bool
	failed  boundedCache[symbolCommit, time.Time]
}

func NewSymbolService(code *CodeService, st *store.SymbolStore, cfg config.CodeNavigationConfig) *SymbolService {
	s := &SymbolService{code: code, store: st, cfg: cfg, now: time.Now, builds: map[symbolCommit]*symbolBuild{}, running: map[int64]bool{}}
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

// Configured is the server's configuration, which the instance setting can't turn back on.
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

// symbolListing is the files of one commit, or of one folder in it, that have symbols.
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

// symbolListings is a cache bounded by the memory it holds, as one listing can be 50,000 times another.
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

// touch marks rows as used, in the background because a large repository can take 20 seconds. Cleanup waits for it, so
// call it before relying on the rows.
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

// listSymbolFiles gives up at limit files. It also counts what it reads, because a few trees that hold each other's
// folders many times over can describe more paths, and longer ones, than any server could walk.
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
	repo    *model.Repository
	listing *symbolListing
	// The folder read first.
	dir   string
	total int
	done  atomic.Int64
	ended chan struct{}
	// Set while the build runs.
	cancel context.CancelFunc
}

// start queues a build and reports whether there was room. A build that is waiting or running already is that build.
func (s *SymbolService) start(repo *model.Repository, sha plumbing.Hash, l *symbolListing, dir string, missing int) (*symbolBuild, bool) {
	key := symbolCommit{repo.ID, sha}
	s.mu.Lock()
	defer s.mu.Unlock()
	if b := s.builds[key]; b != nil {
		return b, true
	}
	if len(s.waiting) >= symbolWaitingMax {
		return nil, false
	}
	b := &symbolBuild{key: key, repo: repo, listing: l, dir: dir, total: len(l.paths), ended: make(chan struct{})}
	b.done.Store(int64(b.total - missing))
	s.builds[key] = b
	s.waiting = append(s.waiting, b)
	s.wake.Signal()
	return b, true
}

func (s *SymbolService) building(key symbolCommit) *symbolBuild {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.builds[key]
}

// Run builds and cleans up until ctx ends.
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

// next waits for a build whose repository has none running, and returns nil when ctx ends.
func (s *SymbolService) next(ctx context.Context) (context.Context, *symbolBuild) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ctx.Err() == nil {
		for i, b := range s.waiting {
			if !s.running[b.key.repoID] {
				s.waiting = append(s.waiting[:i:i], s.waiting[i+1:]...)
				s.running[b.key.repoID] = true
				ctx, b.cancel = context.WithCancel(ctx)
				return ctx, b
			}
		}
		s.wake.Wait()
	}
	return ctx, nil
}

// Stop ends the builds of one repository, or of all for 0, and returns those that were running.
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

// Forget removes the names of a repository that turned code navigation off, in the background because there can be
// 50,000 files. What it misses goes with the next Cleanup.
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
		// Last: a listing says that its names are stored, which would hide the loss if the repository is turned on again.
		s.listings.dropRepo(repoID)
	})
}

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
	// The server's own read: what it stores is shown only to a view that opens the commit.
	repo, err := s.code.openRepo(ctx, b.repo.OwnerName, b.repo.Name)
	if err != nil {
		return err
	}
	return s.read(ctx, b.key.repoID, repo, b.listing, b.dir, func(total, missing int) {
		b.done.Store(int64(total - missing))
	})
}

// read stores the names of every file in l that isn't stored yet, those in dir first.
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
	sources, parsed := make(chan source, 8), make(chan store.SymbolFile, symbolPutBatch)
	var readers, parsers sync.WaitGroup
	readers.Go(func() {
		defer close(sources)
		// A damaged pack can make go-git panic, and here that would end the process.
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
	for range max(1, runtime.GOMAXPROCS(0)/4) {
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

	batch := make([]store.SymbolFile, 0, symbolPutBatch)
	put := func(ctx context.Context) error {
		if err := s.store.Put(ctx, repoID, batch); err != nil {
			return err
		}
		left -= len(batch)
		progress(total, left)
		batch = batch[:0]
		return nil
	}
	for file := range parsed {
		if batch = append(batch, file); len(batch) == symbolPutBatch {
			if err := put(ctx); err != nil {
				return err
			}
		}
	}
	// Also when time ran out, so that asking again gets further.
	late, stop := context.WithTimeout(context.WithoutCancel(ctx), symbolLastPut)
	defer stop()
	return cmp.Or(context.Cause(ctx), put(late))
}

var errSymbolSkip = errors.New("content has no symbols")

func readSymbolBlob(repo *gogit.Repository, hash plumbing.Hash) ([]byte, error) {
	blob, err := repo.BlobObject(hash)
	if err != nil {
		return nil, err
	}
	if blob.Size > symbols.MaxBytes {
		return nil, errSymbolSkip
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

// Cleanup removes what no lookup needed for keep_days, and what Forget left.
func (s *SymbolService) Cleanup(ctx context.Context) (int64, error) {
	unused, err := sweepSymbols(func() (int64, error) {
		// Not Lock: while that waits, no lookup could start.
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
