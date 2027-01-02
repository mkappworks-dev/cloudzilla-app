package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

// A folder counts at each path it sits at. The limits are well above the largest known monorepos.
const (
	maxWalkEntries   = 3_000_000
	maxWalkPathBytes = 256 << 20
	maxKeptEntries   = 300_000

	// For a merge, which keeps every path both sides may have changed: about 230 MB at the limit.
	maxMergePaths     = 500_000
	maxMergePathBytes = 64 << 20
)

var ErrTreeTooLarge = errors.New("too many files and folders to go through")

// walkBudget is shared by the walks of one operation.
type walkBudget struct {
	ctx       context.Context
	st        storer.EncodedObjectStorer
	entries   int
	pathBytes int
	// enter, when set, gets each folder that walk goes into, before its entries.
	enter func(dir string, entries []object.TreeEntry)

	// folders holds what was read, because the trees of one operation mostly share their folders.
	folders map[plumbing.Hash][]object.TreeEntry
	room    int
}

func newWalkBudget(ctx context.Context, st storer.EncodedObjectStorer) *walkBudget {
	return &walkBudget{
		ctx: ctx, st: st, entries: maxWalkEntries, pathBytes: maxWalkPathBytes,
		folders: map[plumbing.Hash][]object.TreeEntry{}, room: maxKeptEntries,
	}
}

func (b *walkBudget) spend(pathBytes int) error {
	b.entries--
	b.pathBytes -= pathBytes
	if b.entries < 0 || b.pathBytes < 0 {
		return ErrTreeTooLarge
	}
	return b.ctx.Err()
}

func (b *walkBudget) folder(h plumbing.Hash) ([]object.TreeEntry, error) {
	if entries, ok := b.folders[h]; ok {
		return entries, nil
	}
	t, err := object.GetTree(b.st, h)
	if err != nil {
		return nil, err
	}
	if n := len(t.Entries) + 1; n <= b.room {
		b.room -= n
		b.folders[h] = t.Entries
	}
	return t.Entries, nil
}

// walk calls fn for every entry below tree, folders and submodules included, until fn returns storer.ErrStop.
func (b *walkBudget) walk(tree plumbing.Hash, fn func(path string, e object.TreeEntry) error) error {
	return b.walkFrom("", tree, fn)
}

func (b *walkBudget) walkFrom(dir string, tree plumbing.Hash, fn func(path string, e object.TreeEntry) error) error {
	type level struct {
		dir  string
		left []object.TreeEntry
	}
	root, err := b.folder(tree)
	if err != nil {
		return err
	}
	if b.enter != nil {
		b.enter(strings.TrimSuffix(dir, "/"), root)
	}
	for levels := []level{{dir, root}}; len(levels) > 0; {
		at := &levels[len(levels)-1]
		if len(at.left) == 0 {
			levels = levels[:len(levels)-1]
			continue
		}
		e := at.left[0]
		at.left = at.left[1:]
		path := at.dir + e.Name
		if err := b.spend(len(path)); err != nil {
			return err
		}
		if err := fn(path, e); errors.Is(err, storer.ErrStop) {
			return nil
		} else if err != nil {
			return err
		}
		if e.Mode != filemode.Dir {
			continue
		}
		below, err := b.folder(e.Hash)
		if err != nil {
			return fmt.Errorf("folder %s: %w", e.Hash, err)
		}
		if b.enter != nil {
			b.enter(path, below)
		}
		levels = append(levels, level{path + "/", below})
	}
	return nil
}

func (b *walkBudget) walkBlobs(tree plumbing.Hash, fn func(path string, size int64)) error {
	sizes := map[plumbing.Hash]int64{}
	return b.walk(tree, func(path string, e object.TreeEntry) error {
		if e.Mode == filemode.Dir || e.Mode == filemode.Submodule {
			return nil
		}
		size, ok := sizes[e.Hash]
		if !ok {
			var err error
			if size, err = objectSize(b.st, e.Hash); err != nil {
				return err
			}
			sizes[e.Hash] = size
		}
		fn(path, size)
		return nil
	})
}

type changedFolder struct {
	old, now  plumbing.Hash
	pathBytes int
}

// walkChanges calls fn for every entry that differs between the trees old and now, with the zero entry for a side that
// lacks it. fn tells whether to go into the folders.
func (b *walkBudget) walkChanges(old, now plumbing.Hash, fn func(old, now object.TreeEntry) (descend bool, err error)) error {
	for todo := []changedFolder{{old: old, now: now}}; len(todo) > 0; {
		at := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, c := range changedEntries(b.folderOrNone(at.old), b.folderOrNone(at.now)) {
			path := at.pathBytes + 1 + max(len(c.old.Name), len(c.now.Name))
			if err := b.spend(path); err != nil {
				return err
			}
			descend, err := fn(c.old, c.now)
			if err != nil {
				return err
			}
			if sub := (changedFolder{subtreeHash(c.old), subtreeHash(c.now), path}); descend && (!sub.old.IsZero() || !sub.now.IsZero()) {
				todo = append(todo, sub)
			}
		}
	}
	return nil
}

// folderOrNone takes a tree that can't be read for an empty one, as go-git's own diff does.
func (b *walkBudget) folderOrNone(h plumbing.Hash) []object.TreeEntry {
	if h.IsZero() {
		return nil
	}
	entries, _ := b.folder(h)
	return entries
}

func subtreeHash(e object.TreeEntry) plumbing.Hash {
	if e.Mode != filemode.Dir {
		return plumbing.ZeroHash
	}
	return e.Hash
}

type changedEntry struct{ old, now object.TreeEntry }

func changedEntries(old, now []object.TreeEntry) []changedEntry {
	was := make(map[string]object.TreeEntry, len(old))
	for _, e := range old {
		was[e.Name] = e
	}
	names := make(map[string]struct{}, len(now))
	for _, e := range now {
		names[e.Name] = struct{}{}
	}
	var out []changedEntry
	// Nothing says how others pair entries of one name, so with a name listed twice each entry counts as changed.
	if len(was) != len(old) || len(names) != len(now) {
		for _, e := range old {
			out = append(out, changedEntry{old: e})
		}
		for _, e := range now {
			out = append(out, changedEntry{now: e})
		}
		return out
	}
	for _, e := range now {
		o := was[e.Name]
		if !sameValue(o, e) {
			out = append(out, changedEntry{o, e})
		}
	}
	for _, e := range old {
		if _, ok := names[e.Name]; !ok {
			out = append(out, changedEntry{old: e})
		}
	}
	return out
}
