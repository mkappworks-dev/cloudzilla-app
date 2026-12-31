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

	// go-git compares every added file with every deleted one and reads the added one each time. Past these limits,
	// which take it about 10 s, only files moved without an edit show as renamed.
	maxRenamePairs = 500 * 500
	maxRenameBytes = 512 << 20
	// Among files with the same content.
	maxExactRenamePairs = 1_000_000
)

// diffTrees is go-git's diff with limits. Either tree may be nil.
func diffTrees(ctx context.Context, st storer.EncodedObjectStorer, old, now *object.Tree, renames bool) (object.Changes, error) {
	ctx, free := HoldDiffSlot(ctx)
	defer free()
	n, err := changedEntryCount(ctx, st, old, now)
	if err != nil {
		return nil, err
	}
	if n > smallDiffFiles {
		if err := takeDiffSlot(ctx); err != nil {
			return nil, err
		}
	}
	changes, err := object.DiffTreeWithOptions(ctx, old, now, nil)
	if err != nil || !renames {
		return changes, err
	}
	return pairRenames(ctx, st, changes)
}

func pairRenames(ctx context.Context, st storer.EncodedObjectStorer, changes object.Changes) (object.Changes, error) {
	exact := *object.DefaultDiffTreeOptions
	exact.OnlyExactRenames, exact.RenameLimit = true, maxExactRenamePairs
	changes, err := object.DetectRenames(changes, &exact)
	if err != nil {
		return nil, err
	}
	if ok, err := mayCompareContents(ctx, st, changes); err != nil || !ok {
		return changes, err
	}
	return object.DetectRenames(changes, nil)
}

// changedEntryCount fails when there are more than a diff may hold.
func changedEntryCount(ctx context.Context, st storer.EncodedObjectStorer, old, now *object.Tree) (int, error) {
	b := newWalkBudget(ctx, st)
	b.entries = maxDiffEntries
	err := b.walkChanges(treeHash(old), treeHash(now), func(_, _ object.TreeEntry) (bool, error) { return true, nil })
	return maxDiffEntries - b.entries, err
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

func commitChanges(ctx context.Context, st storer.EncodedObjectStorer, from, to *object.Commit) (object.Changes, error) {
	old, err := from.Tree()
	if err != nil {
		return nil, err
	}
	now, err := to.Tree()
	if err != nil {
		return nil, err
	}
	return diffTrees(ctx, st, old, now, true)
}
