package service

import (
	"container/heap"
	"context"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// frontierItem is a commit reached by the walk and the entries still pending at it: each one's entry at the commit
// equals its entry at the head. dirHash is the listed directory's tree hash at the commit.
type frontierItem struct {
	commit  *object.Commit
	dirHash plumbing.Hash
	pending []int
}

// frontierHeap pops the newest committer time first, so a commit is usually complete before it is processed. Clock
// skew only costs a second visit with a smaller pending set; it cannot change a result.
type frontierHeap []*frontierItem

func (h frontierHeap) Len() int { return len(h) }
func (h frontierHeap) Less(i, j int) bool {
	return h[i].commit.Committer.When.After(h[j].commit.Committer.When)
}
func (h frontierHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *frontierHeap) Push(x any)   { *h = append(*h, x.(*frontierItem)) }
func (h *frontierHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	*h = old[:n-1]
	return x
}

// lastCommitsInDir resolves every entry of directory dir (whose tree entries at head are given) in one walk, with the
// result of lastCommitTouching for each: the first commit where the entry matches none of its parents. out[i] is
// entries[i]'s commit, or nil when unresolved, which on error includes whatever the walk had not reached.
//
// The walk keeps a frontier of commits, each with the entries still pending at it. A parent whose directory hash
// equals the commit's takes every pending entry without a tree read; only a parent with a different directory is
// compared entry by entry. Entries follow the first parent they match, as in lastCommitTouching, so at a merge they
// can split across parents.
func lastCommitsInDir(ctx context.Context, repo *gogit.Repository, head *object.Commit, dir string, entries []object.TreeEntry) ([]*object.Commit, error) {
	out := make([]*object.Commit, len(entries))
	if len(entries) == 0 {
		return out, nil
	}
	var dirNames []string
	if dir != "" {
		dirNames = strings.Split(dir, "/")
	}
	headDir, ok, err := dirHashAt(repo, head, dirNames)
	if err != nil || !ok {
		return out, err
	}

	index := make(map[string]int, len(entries))
	for i, e := range entries {
		index[e.Name] = i
	}
	pending := make([]int, len(entries))
	for i := range pending {
		pending[i] = i
	}

	frontier := map[plumbing.Hash]*frontierItem{}
	var queue frontierHeap
	enqueue := func(c *object.Commit, dirHash plumbing.Hash, idx []int) {
		if it, ok := frontier[c.Hash]; ok {
			it.pending = append(it.pending, idx...)
			return
		}
		it := &frontierItem{commit: c, dirHash: dirHash, pending: idx}
		frontier[c.Hash] = it
		heap.Push(&queue, it)
	}
	enqueue(head, headDir, pending)

	// stamp[i] == round marks entry i as pending in the comparison under way.
	stamp := make([]int, len(entries))
	round := 0

	for queue.Len() > 0 {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		it := heap.Pop(&queue).(*frontierItem)
		delete(frontier, it.commit.Hash)
		c, remaining := it.commit, it.pending

		for _, ph := range c.ParentHashes {
			if len(remaining) == 0 {
				break
			}
			parent, err := repo.CommitObject(ph)
			if err != nil {
				return out, err
			}
			pDir, ok, err := dirHashAt(repo, parent, dirNames)
			if err != nil {
				return out, err
			}
			if !ok {
				continue
			}
			if pDir == it.dirHash {
				enqueue(parent, pDir, remaining)
				remaining = nil
				break
			}
			tree, err := object.GetTree(repo.Storer, pDir)
			if err != nil {
				return out, err
			}
			round++
			for _, i := range remaining {
				stamp[i] = round
			}
			var matched []int
			for _, pe := range tree.Entries {
				i, ok := index[pe.Name]
				if ok && stamp[i] == round && pe.Mode == entries[i].Mode && pe.Hash == entries[i].Hash {
					matched = append(matched, i)
					stamp[i] = 0
				}
			}
			if len(matched) == 0 {
				continue
			}
			enqueue(parent, pDir, matched)
			kept := remaining[:0:0]
			for _, i := range remaining {
				if stamp[i] == round {
					kept = append(kept, i)
				}
			}
			remaining = kept
		}
		for _, i := range remaining {
			out[i] = c
		}
	}
	return out, nil
}

// dirHashAt is the hash of the tree at names in c, and false when c has no directory there. No names is the root.
func dirHashAt(repo *gogit.Repository, c *object.Commit, names []string) (plumbing.Hash, bool, error) {
	hash := c.TreeHash
	for _, name := range names {
		tree, err := object.GetTree(repo.Storer, hash)
		if err != nil {
			return plumbing.ZeroHash, false, err
		}
		found := false
		for _, e := range tree.Entries {
			if e.Name == name {
				if e.Mode != filemode.Dir {
					return plumbing.ZeroHash, false, nil
				}
				hash, found = e.Hash, true
				break
			}
		}
		if !found {
			return plumbing.ZeroHash, false, nil
		}
	}
	return hash, true, nil
}
