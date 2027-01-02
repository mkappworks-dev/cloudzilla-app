package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"unsafe"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	maxTreeVisits = 2_000_000
	maxTreePath   = 4096
	// One commit can hold a tree at exponentially many paths, so without a limit across runs its scan would never end.
	maxCommitVisits = 10_000_000
	// A place that failed this often is skipped, so that it cannot keep the rest of the history from being read.
	maxScanFailures  = 3
	scanSaveInterval = 10 * time.Second
	listedPerSave    = 1000
	// What a run remembers so as not to read it twice, at under 60 bytes each.
	maxRemembered = 2_000_000
	// The directories on the way to the current entry, which are in memory all at once.
	maxOpenTreeBytes = 256 << 20
	maxBases         = 2
	maxTagDepth      = 16
)

var (
	errScanBudget    = errors.New("secret scan budget reached")
	errCommitTooBig  = errors.New("commit has too many directories to scan")
	errScanPanicking = errors.New("secret scan panicked")
	errBlobTooBig    = errors.New("blob is over the size limit")

	emptyTree = plumbing.ComputeHash(plumbing.TreeObject, nil)
)

// historyWalk is one run of a history scan. It takes the commits by committer date and then hash, an order that does not
// depend on the refs, so a later run can go on from next after they moved. A commit that gets behind next came in by a
// push or a ref move, which are scanned on their own, or by a sync or import, which queue another scan.
type historyWalk struct {
	svc   *SecretScanService
	repo  *model.Repository
	st    storage.Storer
	rules *secretscan.Ruleset
	// Reports false for a ref that an Invite list hides.
	public func(plumbing.ReferenceName) bool
	save   func(model.SecretScanProgress) error

	refs    []plumbing.ReferenceName
	commits []listedCommit

	trees map[scannedAt]struct{}
	blobs map[scannedAt]struct{}
	// Per commit, unlike trees: what a diff left out is only covered as long as the commit's parents are reachable.
	diffs map[pathKey]struct{}

	from       *model.SecretScanPosition
	at         listedCommit
	entries    []int
	treeVisits int
	atVisits   int
	advanced   bool
	openBytes  int
	reading    bool
	deadline   time.Time
	savedAt    time.Time

	opened []*model.SecretScanAlert
	// The first place not covered yet; nil at the start of a scan and at its end.
	next       *model.SecretScanPosition
	incomplete bool
}

// listedCommit is all that is kept of a commit, so that listing a long history takes little memory.
type listedCommit struct {
	when int64
	hash plumbing.Hash
	ref  int32
	// 0 for a commit that a visible ref holds. What was read in one scope does not count for another, or a secret would
	// be filed only where fewer people see it.
	scope int32
}

func (c listedCommit) compare(o listedCommit) int {
	return cmp.Or(cmp.Compare(c.when, o.when), slices.Compare(c.hash[:], o.hash[:]))
}

// pathKey stands for objects at a path, in a fixed size because a path can have thousands of bytes.
type pathKey [16]byte

func pathKeyOf(path string, objects ...plumbing.Hash) (k pathKey) {
	h := sha256.New()
	for _, o := range objects {
		h.Write(o[:])
	}
	_, _ = io.WriteString(h, path)
	copy(k[:], h.Sum(nil))
	return k
}

type scannedAt struct {
	key   pathKey
	scope int32
}

func (w *historyWalk) progress() model.SecretScanProgress {
	return model.SecretScanProgress{Next: w.next, Incomplete: w.incomplete}
}

// run leaves in next where to go on, or nil when it reached the end.
func (w *historyWalk) run(ctx context.Context) (err error) {
	walking := false
	defer func() {
		if r := recover(); r != nil {
			slog.Error("secret scan: panic", "repo_id", w.repo.ID, "panic", r, "stack", string(debug.Stack()))
			err = errScanPanicking
		}
		if err == nil || !walking {
			return
		}
		w.mark()
		if errors.Is(err, errScanBudget) {
			err = nil
		} else if ctx.Err() == nil {
			w.next.Failures++
		}
	}()
	w.savedAt = time.Now()
	w.from = w.next
	if w.from != nil && w.from.ListCrashes >= maxScanFailures {
		slog.Warn("secret scan: giving up on a history that keeps failing to list", "repo_id", w.repo.ID)
		w.next, w.incomplete = nil, true
		return nil
	}
	if err := w.saveNow(ctx); err != nil {
		return err
	}
	if err := w.list(ctx); err != nil {
		return err
	}
	// Only now: a history that takes longer to list than a run may last would otherwise never get anywhere.
	w.deadline = time.Now().Add(w.svc.cfg.BackfillTimeout)
	walking = true
	for i, c := range w.commits {
		w.at, w.entries, w.atVisits = c, w.entries[:0], 0
		clear(w.diffs)
		var resume []int
		if from := w.from; i == 0 && from != nil && from.Commit == c.hash.String() {
			resume, w.atVisits = from.Entries, from.Visits
			if from.Failures+from.Crashes >= maxScanFailures {
				slog.Warn("secret scan: skipping what keeps failing", "repo_id", w.repo.ID, "commit", from.Commit)
				w.incomplete = true
				if len(resume) == 0 {
					continue
				}
				resume = slices.Clone(resume)
				resume[len(resume)-1]++
			}
		}
		w.entries = append(w.entries, resume...)
		if err := w.step(ctx); err != nil {
			return err
		}
		err := w.walkCommit(ctx, c.hash, resume)
		if errors.Is(err, errCommitTooBig) {
			w.incomplete = true
		} else if err != nil {
			return err
		}
		w.advanced = true
	}
	w.next = nil
	return nil
}

func (w *historyWalk) mark() {
	w.next = &model.SecretScanPosition{Time: w.at.when, Commit: w.at.hash.String(), Entries: slices.Clone(w.entries), Visits: w.atVisits}
	if w.from != nil && w.next.Commit == w.from.Commit && slices.Equal(w.next.Entries, w.from.Entries) {
		w.next.Failures, w.next.Crashes = w.from.Failures, w.from.Crashes
	}
}

// list fills commits with what is still to do. A missing parent is where a shallow history ends, so it leaves the scan
// complete.
func (w *historyWalk) list(ctx context.Context) error {
	iter, err := w.st.IterReferences()
	if err != nil {
		return fmt.Errorf("secret scan: list refs: %w", err)
	}
	tips := map[plumbing.ReferenceName]plumbing.Hash{}
	err = iter.ForEach(func(r *plumbing.Reference) error {
		// A queue commit holds nothing that the heads and the base branch it was built from don't.
		if r.Type() == plumbing.HashReference && strings.HasPrefix(r.Name().String(), "refs/") && !strings.HasPrefix(r.Name().String(), queueRefs) {
			tips[r.Name()] = r.Hash()
			w.refs = append(w.refs, r.Name())
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("secret scan: list refs: %w", err)
	}
	// Visible refs first, so that a commit which a private branch holds too is filed as visible.
	slices.SortFunc(w.refs, func(a, b plumbing.ReferenceName) int {
		if pa, pb := w.public(a), w.public(b); pa != pb {
			if pa {
				return -1
			}
			return 1
		}
		return cmp.Compare(a, b)
	})
	var from listedCommit
	if w.next != nil && w.next.Commit != "" {
		from = listedCommit{when: w.next.Time, hash: plumbing.NewHash(w.next.Commit)}
	}
	seen := map[plumbing.Hash]struct{}{}
	var stack []plumbing.Hash
	for i, name := range w.refs {
		if err := w.keep(ctx); err != nil {
			return err
		}
		tip, ok, err := commitAtRef(w.st, tips[name])
		if err != nil {
			w.incomplete = true
		}
		if !ok {
			continue
		}
		item := listedCommit{ref: int32(i)}
		if !w.public(name) {
			item.scope = int32(i) + 1
		}
		stack = append(stack[:0], tip)
		for len(stack) > 0 {
			h := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if _, ok := seen[h]; ok {
				continue
			}
			c, err := object.GetCommit(w.st, h)
			if err != nil {
				if !errors.Is(err, plumbing.ErrObjectNotFound) {
					w.incomplete = true
				}
				continue
			}
			seen[h] = struct{}{}
			item.when, item.hash = c.Committer.When.Unix(), h
			if from.hash.IsZero() || item.compare(from) >= 0 {
				w.commits = append(w.commits, item)
			}
			stack = append(stack, c.ParentHashes...)
			if len(seen)%listedPerSave == 0 {
				if err := w.keep(ctx); err != nil {
					return err
				}
			}
		}
	}
	slices.SortFunc(w.commits, listedCommit.compare)
	return ctx.Err()
}

// commitAtRef follows annotated tags. A ref may also point at a tree or a blob, which carry no history.
func commitAtRef(st storage.Storer, h plumbing.Hash) (plumbing.Hash, bool, error) {
	for range maxTagDepth {
		_, err := object.GetCommit(st, h)
		if err == nil {
			return h, true, nil
		}
		if !errors.Is(err, plumbing.ErrObjectNotFound) {
			return h, false, err
		}
		tag, err := object.GetTag(st, h)
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			return h, false, st.HasEncodedObject(h)
		}
		if err != nil {
			return h, false, err
		}
		h = tag.Target
	}
	return h, false, errors.New("tags nested too deep")
}

// step runs before everything that takes time. Each run gets past at least one entry, however small its limits are.
func (w *historyWalk) step(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if w.advanced && (len(w.blobs) >= w.svc.cfg.BackfillMaxBlobs || len(w.trees)+len(w.blobs)+len(w.diffs) >= w.svc.maxRemembered || w.treeVisits >= maxTreeVisits || !time.Now().Before(w.deadline)) {
		return errScanBudget
	}
	first := !w.reading
	w.reading = true
	// After a crash each entry is saved before it is read, so that the next crash tells which one is to blame.
	if careful := w.from != nil && w.from.Crashes > 0; first || careful {
		w.mark()
		return w.saveNow(ctx)
	}
	if time.Since(w.savedAt) < w.svc.saveEvery {
		return nil
	}
	w.mark()
	return w.keep(ctx)
}

// keep saves next now and then, which also keeps the lease.
func (w *historyWalk) keep(ctx context.Context) error {
	if err := ctx.Err(); err != nil || w.save == nil || time.Since(w.savedAt) < w.svc.saveEvery {
		return err
	}
	return w.saveNow(ctx)
}

// saveNow counts the run as crashed at the place it is at. The run takes that back when it ends.
func (w *historyWalk) saveNow(ctx context.Context) error {
	if err := ctx.Err(); err != nil || w.save == nil {
		return err
	}
	w.savedAt = time.Now()
	p := w.progress()
	at := model.SecretScanPosition{}
	if p.Next != nil {
		at = *p.Next
	}
	if w.reading {
		at.Crashes++
	} else {
		at.ListCrashes++
	}
	p.Next = &at
	return w.save(p)
}

func (w *historyWalk) walkCommit(ctx context.Context, h plumbing.Hash, resume []int) error {
	c, err := object.GetCommit(w.st, h)
	if err != nil {
		w.incomplete = true
		return nil
	}
	var bases []plumbing.Hash
	for _, p := range c.ParentHashes {
		if pc, err := object.GetCommit(w.st, p); err == nil {
			bases = append(bases, pc.TreeHash)
		}
	}
	return w.walkTree(ctx, c.TreeHash, bases, "", 0, resume)
}

// walkTree scans what is not in bases, the same directory in the commit's parents: that is covered by the parents' own
// turn. Without a base it scans everything.
func (w *historyWalk) walkTree(ctx context.Context, h plumbing.Hash, bases []plumbing.Hash, prefix string, depth int, resume []int) error {
	if slices.Contains(bases, h) {
		return nil
	}
	// Leaving a base out is safe: it only means reading more.
	bases = bases[:min(len(bases), maxBases)]
	if w.walked(h, bases, prefix) {
		return nil
	}
	if w.atVisits >= maxCommitVisits {
		return errCommitTooBig
	}
	if len(prefix) > maxTreePath || w.openBytes > w.svc.maxOpenBytes {
		w.incomplete = true
		return nil
	}
	w.treeVisits++
	w.atVisits++
	w.setWalked(h, bases, prefix)
	tree, err := object.GetTree(w.st, h)
	if err != nil {
		// Git knows the empty tree without storing it.
		w.incomplete = w.incomplete || h != emptyTree
		return nil
	}
	baseTrees := w.baseTrees(bases)
	open := treeBytes(tree.Entries)
	for _, b := range baseTrees {
		open += treeBytes(b.entries)
	}
	w.openBytes += open
	defer func() { w.openBytes -= open }()
	first := 0
	if len(resume) > 0 {
		first, resume = resume[0], resume[1:]
	}
	for i := first; i < len(tree.Entries); i++ {
		e := tree.Entries[i]
		if i > first {
			resume = nil
		}
		if len(resume) == 0 {
			w.entries = append(w.entries[:depth], i)
		}
		subBases, unchanged := baseEntries(baseTrees, e)
		if unchanged {
			continue
		}
		if err := w.step(ctx); err != nil {
			return err
		}
		switch kindOf(e.Mode) {
		case dirEntry:
			err = w.walkTree(ctx, e.Hash, subBases, prefix+e.Name+"/", depth+1, resume)
		case fileEntry:
			err = w.scanBlob(ctx, e.Hash, prefix+e.Name)
		}
		if err != nil {
			return err
		}
		w.advanced = true
	}
	w.entries = w.entries[:depth]
	return nil
}

func treeBytes(entries []object.TreeEntry) int {
	n := len(entries) * int(unsafe.Sizeof(object.TreeEntry{}))
	for _, e := range entries {
		n += len(e.Name)
	}
	return n
}

func (w *historyWalk) walked(h plumbing.Hash, bases []plumbing.Hash, prefix string) bool {
	if len(bases) == 0 {
		return w.scanned(w.trees, h, w.treePath(prefix))
	}
	_, ok := w.diffs[w.diffAt(h, bases, prefix)]
	return ok
}

func (w *historyWalk) setWalked(h plumbing.Hash, bases []plumbing.Hash, prefix string) {
	if len(bases) == 0 {
		w.trees[scannedAt{pathKeyOf(w.treePath(prefix), h), w.at.scope}] = struct{}{}
		return
	}
	w.diffs[w.diffAt(h, bases, prefix)] = struct{}{}
}

func (w *historyWalk) diffAt(h plumbing.Hash, bases []plumbing.Hash, prefix string) pathKey {
	objects := [1 + maxBases]plumbing.Hash{h}
	copy(objects[1:], bases)
	return pathKeyOf(w.treePath(prefix), objects[:]...)
}

func (w *historyWalk) treePath(prefix string) string {
	if w.rules.HasPaths() {
		return prefix
	}
	return ""
}

func (w *historyWalk) scanned(in map[scannedAt]struct{}, h plumbing.Hash, path string) bool {
	key := pathKeyOf(path, h)
	_, visible := in[scannedAt{key: key}]
	_, own := in[scannedAt{key, w.at.scope}]
	return visible || own
}

// baseTree is read in step with the tree compared to it, both being sorted. One that is not sorted hides nothing: an
// entry that is not found counts as changed.
type baseTree struct {
	entries []object.TreeEntry
	at      int
}

func (w *historyWalk) baseTrees(hashes []plumbing.Hash) []baseTree {
	var out []baseTree
	for _, h := range hashes {
		if t, err := object.GetTree(w.st, h); err == nil {
			out = append(out, baseTree{entries: t.Entries})
		}
	}
	return out
}

func baseEntries(bases []baseTree, e object.TreeEntry) (dirs []plumbing.Hash, unchanged bool) {
	key, kind := treeOrder(e), kindOf(e.Mode)
	for i := range bases {
		b := &bases[i]
		for b.at < len(b.entries) && treeOrder(b.entries[b.at]) < key {
			b.at++
		}
		if b.at == len(b.entries) {
			continue
		}
		was := b.entries[b.at]
		if was.Name != e.Name || kindOf(was.Mode) != kind {
			continue
		}
		if was.Hash == e.Hash {
			return nil, true
		}
		if kind == dirEntry {
			dirs = append(dirs, was.Hash)
		}
	}
	return dirs, false
}

func treeOrder(e object.TreeEntry) string {
	if e.Mode == filemode.Dir {
		return e.Name + "/"
	}
	return e.Name
}

type entryKind int

const (
	otherEntry entryKind = iota
	dirEntry
	fileEntry
)

func kindOf(m filemode.FileMode) entryKind {
	switch m {
	case filemode.Dir:
		return dirEntry
	case filemode.Regular, filemode.Executable, filemode.Deprecated:
		return fileEntry
	}
	return otherEntry
}

func (w *historyWalk) scanBlob(ctx context.Context, h plumbing.Hash, path string) error {
	if w.scanned(w.blobs, h, path) {
		return nil
	}
	w.blobs[scannedAt{pathKeyOf(path, h), w.at.scope}] = struct{}{}
	blob, err := object.GetBlob(w.st, h)
	if errors.Is(err, errBlobTooBig) || err == nil && blob.Size > int64(w.svc.cfg.MaxBlobBytes) {
		return nil
	}
	if err != nil {
		w.incomplete = true
		return nil
	}
	rd, err := blob.Reader()
	if err != nil {
		w.incomplete = true
		return nil
	}
	content, err := io.ReadAll(rd)
	_ = rd.Close()
	if err != nil {
		w.incomplete = true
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
	loc := model.SecretSighting{CommitSHA: w.at.hash.String(), FilePath: path, Line: f.Line, Ref: w.refs[w.at.ref].String(), Detail: backfillDetail}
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
