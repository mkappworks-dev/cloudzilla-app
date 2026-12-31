package service

import (
	"context"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/utils/merkletrie"
)

const (
	// go-git keeps over 1 KB per change.
	maxDiffEntries = 300_000
	// A patch holds the content of a file once for every path it changed at. Files that differ are not counted: the
	// repository really holds those.
	maxDiffRepeatedBytes = 256 << 20

	// go-git compares every added file with every deleted one and reads the added one each time. Past these limits,
	// which take it about 10 s, only files moved without an edit show as renamed.
	maxRenamePairs = 500 * 500
	maxRenameBytes = 512 << 20
	// Among files with the same content.
	maxExactRenamePairs = 1_000_000
)

// diffTrees is go-git's diff with limits. Either tree may be nil.
func diffTrees(ctx context.Context, st storer.EncodedObjectStorer, old, now *object.Tree, renames bool) (object.Changes, error) {
	if err := checkDiffSize(ctx, st, old, now); err != nil {
		return nil, err
	}
	changes, err := object.DiffTreeWithOptions(ctx, old, now, nil)
	if err != nil || !renames {
		return changes, err
	}
	exact := *object.DefaultDiffTreeOptions
	exact.OnlyExactRenames, exact.RenameLimit = true, maxExactRenamePairs
	if changes, err = object.DetectRenames(changes, &exact); err != nil {
		return nil, err
	}
	if ok, err := mayCompareContents(ctx, st, changes); err != nil || !ok {
		return changes, err
	}
	return object.DetectRenames(changes, nil)
}

func checkDiffSize(ctx context.Context, st storer.EncodedObjectStorer, old, now *object.Tree) error {
	b := newWalkBudget(ctx, st)
	b.entries = maxDiffEntries
	left := int64(maxDiffRepeatedBytes)
	repeats := func(seen repeatedSizes, e object.TreeEntry) error {
		if !e.Mode.IsFile() {
			return nil
		}
		// A file that can't be read is for whoever reads it to report.
		size, _ := seen.next(st, e.Hash)
		if left -= size; left < 0 {
			return ErrTreeTooLarge
		}
		return nil
	}
	gone, came := repeatedSizes{}, repeatedSizes{}
	return b.walkChanges(treeHash(old), treeHash(now), func(o, n object.TreeEntry) (bool, error) {
		if err := repeats(gone, o); err != nil {
			return false, err
		}
		return true, repeats(came, n)
	})
}

// repeatedSizes reads the size of a file only once it comes up a second time.
type repeatedSizes map[plumbing.Hash]int64

// next returns 0 the first time it gets h, and the size of the file after that.
func (r repeatedSizes) next(st storer.EncodedObjectStorer, h plumbing.Hash) (int64, error) {
	const unread = -1
	size, again := r[h]
	if !again {
		r[h] = unread
		return 0, nil
	}
	if size != unread {
		return size, nil
	}
	size, err := objectSize(st, h)
	if err != nil {
		return 0, err
	}
	r[h] = size
	return size, nil
}

func treeHash(t *object.Tree) plumbing.Hash {
	if t == nil {
		return plumbing.ZeroHash
	}
	return t.Hash
}

func mayCompareContents(ctx context.Context, st storer.EncodedObjectStorer, changes object.Changes) (bool, error) {
	deleted := int64(0)
	var added []object.TreeEntry
	for _, c := range changes {
		action, err := c.Action()
		if err != nil {
			return false, err
		}
		switch action {
		case merkletrie.Delete:
			deleted++
		case merkletrie.Insert:
			added = append(added, c.To.TreeEntry)
		}
	}
	if deleted == 0 || deleted*int64(len(added)) > maxRenamePairs {
		return false, nil
	}
	left := maxRenameBytes / deleted
	for _, e := range added {
		if e.Mode != filemode.Regular {
			continue
		}
		size, _ := objectSize(st, e.Hash)
		if left -= size; left < 0 {
			return false, nil
		}
	}
	return true, ctx.Err()
}

func diffCommitTrees(ctx context.Context, st storer.EncodedObjectStorer, from, to *object.Commit) (*object.Patch, object.Changes, error) {
	old, err := from.Tree()
	if err != nil {
		return nil, nil, err
	}
	now, err := to.Tree()
	if err != nil {
		return nil, nil, err
	}
	changes, err := diffTrees(ctx, st, old, now, true)
	if err != nil {
		return nil, nil, err
	}
	patch, err := changes.PatchContext(ctx)
	return patch, changes, err
}
