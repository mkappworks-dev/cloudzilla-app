package service

import (
	"context"
	"fmt"
	"math"
	"sync"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// DivergenceLimit is how many commits a branch row's divergence walk visits on either side before it reports capped.
const DivergenceLimit = 2000

// divergenceCacheMax and tipCacheMax bound their caches by entry count.
const (
	divergenceCacheMax = 4096
	tipCacheMax        = 8192
)

// DivergenceResult is one tip's divergence from DivergenceMany. Err is ErrNoCommonAncestor for a tip with no shared
// history and ErrRefNotFound for a missing branch; neither fails the other tips.
type DivergenceResult struct {
	Ahead, Behind int
	Capped        bool
	Err           error
}

// No repository ID, unlike treeCacheKey: a commit hash fixes its whole ancestry, so a pair of tips has one answer in
// every repository that holds both.
type divergenceKey struct {
	base, tip plumbing.Hash
	limit     int
}

type divergenceEntry struct {
	ahead, behind     int
	capped, unrelated bool
}

// boundedCache is a map that drops an arbitrary entry once it holds max.
type boundedCache[K comparable, V any] struct {
	mu      sync.Mutex
	max     int
	entries map[K]V
}

func (c *boundedCache[K, V]) get(k K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[k]
	return v, ok
}

func (c *boundedCache[K, V]) put(k K, v V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[K]V{}
	}
	if len(c.entries) >= c.max {
		for old := range c.entries {
			delete(c.entries, old)
			break
		}
	}
	c.entries[k] = v
}

func (c *boundedCache[K, V]) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Divergence counts the commits tip has that baseTip lacks (ahead) and the reverse (behind), as
// `git rev-list --left-right --count baseTip...tip` does. It stops once either side has visited more than limit
// commits of its own, or the walk below their shared history has, and then reports capped: a side past the limit reads
// limit, and the other the commits it has proven so far. Two tips with no shared history are ErrNoCommonAncestor.
func (s *CodeService) Divergence(ctx context.Context, repo *gogit.Repository, baseTip, tip plumbing.Hash, limit int) (ahead, behind int, capped bool, err error) {
	if baseTip == tip {
		return 0, 0, false, nil
	}
	key := divergenceKey{base: baseTip, tip: tip, limit: limit}
	e, ok := s.divergences.get(key)
	if !ok {
		base, err := repo.CommitObject(baseTip)
		if err != nil {
			return 0, 0, false, err
		}
		head, err := repo.CommitObject(tip)
		if err != nil {
			return 0, 0, false, err
		}
		if e, err = walkDivergence(ctx, repo, base, head, limit); err != nil {
			return 0, 0, false, err
		}
		s.divergences.put(key, e)
	}
	if e.unrelated {
		return 0, 0, false, ErrNoCommonAncestor
	}
	return e.ahead, e.behind, e.capped, nil
}

// DivergenceMany is Divergence of each branch in tips against base, read from one opened repository, capped at
// DivergenceLimit. Only an unreadable repository or base fails the call.
func (s *CodeService) DivergenceMany(ctx context.Context, owner, repoName, base string, tips []string) ([]DivergenceResult, error) {
	repo, err := s.openRepo(owner, repoName)
	if err != nil {
		return nil, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return nil, err
	}
	hashes := make([]plumbing.Hash, len(tips))
	out := make([]DivergenceResult, len(tips))
	for i, name := range tips {
		ref, err := repo.Reference(plumbing.NewBranchReferenceName(name), true)
		if err != nil {
			out[i].Err = fmt.Errorf("%w: %s", ErrRefNotFound, name)
			continue
		}
		hashes[i] = ref.Hash()
	}
	return out, s.divergeEach(ctx, repo, baseCommit.Hash, hashes, out)
}

// divergeEach fills out[i] for each non-zero hashes[i].
func (s *CodeService) divergeEach(ctx context.Context, repo *gogit.Repository, base plumbing.Hash, hashes []plumbing.Hash, out []DivergenceResult) error {
	for i, h := range hashes {
		if err := ctx.Err(); err != nil {
			return err
		}
		if h.IsZero() {
			continue
		}
		r := &out[i]
		r.Ahead, r.Behind, r.Capped, r.Err = s.Divergence(ctx, repo, base, h, DivergenceLimit)
	}
	return nil
}

// walkDivergence paints from both tips at once (fromA for tip, fromB for base), newest first, and counts the commits
// left with one side's flag. Like commitRange, it stops once nothing queued is one side's alone and every queued commit
// is older than every one-sided commit it popped, plus rangeWalkSlop pops for skewed clocks. History made within one
// second never looks settled, so there only the limit ends it.
func walkDivergence(ctx context.Context, repo *gogit.Repository, base, tip *object.Commit, limit int) (divergenceEntry, error) {
	w := newPaintWalk(repo)
	w.start(tip, fromA)
	w.start(base, fromB)
	var tipPops, basePops, sharedPops int
	oldestOneSided := int64(math.MaxInt64)
	slop := rangeWalkSlop
	for w.queue.Len() > 0 && slop > 0 {
		if (tipPops+basePops+sharedPops)%256 == 0 {
			if err := ctx.Err(); err != nil {
				return divergenceEntry{}, err
			}
		}
		n, err := w.next()
		if err != nil {
			return divergenceEntry{}, err
		}
		switch n.flags &^ stale {
		case fromA:
			tipPops++
		case fromB:
			basePops++
		default:
			sharedPops++
		}
		if n.flags == fromA || n.flags == fromB {
			oldestOneSided = min(oldestOneSided, n.commit.Committer.When.Unix())
		}
		if tipPops > limit || basePops > limit || sharedPops > limit {
			e := divergenceEntry{ahead: w.oneSided(fromA), behind: w.oneSided(fromB), capped: true}
			if tipPops > limit {
				e.ahead = limit
			}
			if basePops > limit {
				e.behind = limit
			}
			return e, nil
		}
		if !w.busy() && w.queuedBefore(oldestOneSided) {
			slop--
		} else {
			slop = rangeWalkSlop
		}
	}
	if len(w.common) == 0 && w.queue.Len() == 0 {
		return divergenceEntry{unrelated: true}, nil
	}
	return divergenceEntry{ahead: w.oneSided(fromA), behind: w.oneSided(fromB)}, nil
}

// oneSided counts the popped commits that only side f reaches so far.
func (w *paintWalk) oneSided(f uint8) int {
	count := 0
	for _, n := range w.nodes {
		if n.flags == f && !n.queued {
			count++
		}
	}
	return count
}

// queuedBefore reports whether every queued commit is dated before when.
func (w *paintWalk) queuedBefore(when int64) bool {
	for _, n := range w.queue {
		if n.commit.Committer.When.Unix() >= when {
			return false
		}
	}
	return true
}
