package service

import (
	"container/heap"
	"context"
	"errors"
	"sync"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

const (
	trunkCacheMax = 32
	// How many commits to read from the other tips before reading the whole default branch.
	nearTipsMax = 2000
)

// trunk remembers the commits of one repository's default branch, about 40 bytes each. Reading 100,000 of them takes
// seconds, and that would otherwise come back with every push.
type trunk struct {
	mu   sync.Mutex
	tip  plumbing.Hash
	seen map[plumbing.Hash]struct{}
	// The seen commits whose parents are still unread.
	queue reachQueue
}

// Holds no object.Commit, which would keep the opened repository and its pack index in memory.
type reachNode struct {
	hash    plumbing.Hash
	when    time.Time
	parents []plumbing.Hash
}

type reachQueue []reachNode

func (q reachQueue) Len() int           { return len(q) }
func (q reachQueue) Less(i, j int) bool { return q[i].when.After(q[j].when) }
func (q reachQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *reachQueue) Push(x any)        { *q = append(*q, x.(reachNode)) }
func (q *reachQueue) Pop() any {
	old := *q
	n := old[len(old)-1]
	*q = old[:len(old)-1]
	return n
}

func (q *reachQueue) add(c *object.Commit) {
	heap.Push(q, reachNode{hash: c.Hash, when: c.Committer.When, parents: c.ParentHashes})
}

// moveTo keeps what is known when tip only adds commits, and starts over when it dropped some.
func (t *trunk) moveTo(ctx context.Context, repo *gogit.Repository, tip plumbing.Hash) error {
	if t.tip == tip {
		return nil
	}
	added := reachWalk{repo: repo, seen: map[plumbing.Hash]struct{}{}, skip: t.seen}
	if err := added.start(tip); err != nil {
		return err
	}
	kept := false
	if !t.tip.IsZero() {
		var err error
		if kept, err = added.find(ctx, t.tip, 0); err != nil {
			return err
		}
	}
	if !kept {
		fresh := reachWalk{repo: repo, seen: map[plumbing.Hash]struct{}{}}
		if err := fresh.start(tip); err != nil {
			return err
		}
		t.tip, t.seen, t.queue = tip, fresh.seen, fresh.queue
		return nil
	}
	// find stops at the old tip, and what it left unread may lead to more new commits.
	for h := range added.seen {
		t.seen[h] = struct{}{}
	}
	for _, n := range added.queue {
		heap.Push(&t.queue, n)
	}
	t.tip = tip
	return nil
}

// has reads on from where the last call stopped, so false means that the whole branch was read.
func (t *trunk) has(ctx context.Context, repo *gogit.Repository, sha plumbing.Hash) (bool, error) {
	w := reachWalk{repo: repo, seen: t.seen, queue: t.queue}
	found, err := w.find(ctx, sha, 0)
	t.queue = w.queue
	return found, err
}

type reachWalk struct {
	repo  *gogit.Repository
	seen  map[plumbing.Hash]struct{}
	queue reachQueue
	// Commits known not to lead to the one looked for.
	skip map[plumbing.Hash]struct{}
}

func (w *reachWalk) start(h plumbing.Hash) error {
	if _, ok := w.seen[h]; ok {
		return nil
	}
	c, err := w.repo.CommitObject(h)
	if err != nil {
		return err
	}
	w.seen[h] = struct{}{}
	if _, ok := w.skip[h]; !ok {
		w.queue.add(c)
	}
	return nil
}

// find reads at most limit commits, newest first; 0 is no limit.
func (w *reachWalk) find(ctx context.Context, sha plumbing.Hash, limit int) (bool, error) {
	for read := 0; ; read++ {
		if _, ok := w.seen[sha]; ok {
			return true, nil
		}
		if len(w.queue) == 0 || limit > 0 && read == limit {
			return false, nil
		}
		if err := ctx.Err(); err != nil {
			return false, err
		}
		n := heap.Pop(&w.queue).(reachNode)
		for i, h := range n.parents {
			if err := w.start(h); err != nil {
				// A later call has to read the parents this one didn't get to.
				n.parents = n.parents[i:]
				heap.Push(&w.queue, n)
				return false, err
			}
		}
	}
}

// startAll skips a tip that isn't a stored commit: a tag can point to a tree or a blob, and a recorded commit can be
// gone after gc.
func (w *reachWalk) startAll(tips []plumbing.Hash) error {
	for _, h := range tips {
		if err := w.start(h); err != nil && !errors.Is(err, plumbing.ErrObjectNotFound) {
			return err
		}
	}
	return nil
}

func (s *RefAccessService) trunkOf(repoID int64) *trunk {
	if t, ok := s.trunks.get(repoID); ok {
		return t
	}
	t := &trunk{seen: map[plumbing.Hash]struct{}{}}
	s.trunks.put(repoID, t)
	return t
}

// heldBy reports whether a commit is one of tips or an ancestor of one. main is the default branch's tip, which has to
// be visible to the viewer, or zero.
func (s *RefAccessService) heldBy(ctx context.Context, repo *gogit.Repository, repoID int64, sha, main plumbing.Hash, tips []plumbing.Hash) (bool, error) {
	if main.IsZero() {
		w := reachWalk{repo: repo, seen: map[plumbing.Hash]struct{}{}}
		if err := w.startAll(tips); err != nil {
			return false, err
		}
		return w.find(ctx, sha, 0)
	}
	t := s.trunkOf(repoID)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tip.IsZero() || len(t.queue) > 0 {
		near := reachWalk{repo: repo, seen: map[plumbing.Hash]struct{}{}}
		if err := near.startAll(tips); err != nil {
			return false, err
		}
		if found, err := near.find(ctx, sha, s.nearTips); found || err != nil {
			return found, err
		}
	}
	if err := t.moveTo(ctx, repo, main); err != nil {
		return false, err
	}
	if found, err := t.has(ctx, repo, sha); found || err != nil {
		return found, err
	}
	rest := reachWalk{repo: repo, seen: map[plumbing.Hash]struct{}{}, skip: t.seen}
	if err := rest.startAll(tips); err != nil {
		return false, err
	}
	return rest.find(ctx, sha, 0)
}
