package service

import (
	"context"
	"errors"
	"sync"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

type Mergeability struct {
	BaseRef      string
	HeadRef      string
	Ahead        int // commits in head not in base (excludes merge base)
	Behind       int // commits in base not in head (excludes merge base)
	HasConflicts bool
	// ConflictPaths names the paths that conflict, sorted; empty for unrelated histories, which conflict wholesale.
	ConflictPaths []string
	MergeBase     string
	// tooLarge is only for the cache; a caller gets ErrTreeTooLarge.
	tooLarge bool
}

func (m Mergeability) answer(base, head string) (Mergeability, error) {
	if m.tooLarge {
		return Mergeability{}, ErrTreeTooLarge
	}
	m.BaseRef, m.HeadRef = base, head
	return m, nil
}

func (s *CodeService) Mergeability(ctx context.Context, v RefView, base, head string) (Mergeability, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return Mergeability{}, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return Mergeability{}, err
	}
	headCommit, _, err := v.resolve(ctx, repo, head)
	if err != nil {
		return Mergeability{}, err
	}
	key := mergeabilityKey{v.owner(), v.name(), baseCommit.Hash.String(), headCommit.Hash.String()}
	if m, ok := mergeabilityCache.get(key); ok {
		return m.answer(base, head)
	}
	select {
	case mergeChecks <- struct{}{}:
		defer func() { <-mergeChecks }()
	case <-ctx.Done():
		return Mergeability{}, ctx.Err()
	}
	if m, ok := mergeabilityCache.get(key); ok {
		return m.answer(base, head)
	}
	m, err := mergeabilityOf(ctx, repo, base, head, baseCommit, headCommit)
	switch {
	case err == nil:
		mergeabilityCache.put(key, m)
	case errors.Is(err, ErrTreeTooLarge):
		mergeabilityCache.put(key, Mergeability{tooLarge: true})
	}
	return m, err
}

// An unresolvable base counts as true: the caller has no better answer than to let the request proceed.
func (s *CodeService) HeadAddsCommits(ctx context.Context, v RefView, base string, head plumbing.Hash) (bool, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return false, err
	}
	baseCommit, _, err := v.resolve(ctx, repo, base)
	if err != nil {
		return true, nil
	}
	commits, err := commitRange(repo, baseCommit.Hash, head)
	return len(commits) > 0, err
}

type mergeabilityKey struct{ owner, repo, base, head string }

const (
	mergeabilityCacheMax = 1024
	// The paths of all cached conflicts together.
	mergeabilityCacheBytes = 64 << 20
)

// Each check may hold some 200 MB, and every reader of a pull request can start one.
var mergeChecks = make(chan struct{}, 2)

// mergeabilityCache is keyed by both tip commits, so a push is a new key and an entry never goes stale: every PR tab
// asks, and the answer costs a merge-base search, a walk and a file-level merge.
var mergeabilityCache = &mergeabilityMemo{m: map[mergeabilityKey]Mergeability{}}

type mergeabilityMemo struct {
	mu    sync.Mutex
	m     map[mergeabilityKey]Mergeability
	bytes int
}

func (c *mergeabilityMemo) get(k mergeabilityKey) (Mergeability, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok
}

func (c *mergeabilityMemo) put(k mergeabilityKey, v Mergeability) {
	c.mu.Lock()
	defer c.mu.Unlock()
	size := 0
	for _, p := range v.ConflictPaths {
		size += len(p)
	}
	if len(c.m) >= mergeabilityCacheMax || c.bytes+size > mergeabilityCacheBytes {
		clear(c.m)
		c.bytes = 0
	}
	c.bytes += size
	c.m[k] = v
}

func mergeabilityOf(ctx context.Context, repo *gogit.Repository, base, head string, baseCommit, headCommit *object.Commit) (Mergeability, error) {
	mb, err := findMergeBase(repo, baseCommit, headCommit)
	if err != nil {
		if errors.Is(err, ErrNoCommonAncestor) {
			return Mergeability{BaseRef: base, HeadRef: head, HasConflicts: true}, nil
		}
		return Mergeability{}, err
	}
	ahead, err := countCommitsBetween(repo, mb, headCommit)
	if err != nil {
		return Mergeability{}, err
	}
	behind, err := countCommitsBetween(repo, mb, baseCommit)
	if err != nil {
		return Mergeability{}, err
	}
	// Not mergeTreesNoConflict: checking mergeability must not write the merged tree into the repo.
	_, conflicts, err := mergeFilesDetailed(ctx, repo, mb, baseCommit, headCommit)
	if err != nil {
		return Mergeability{}, err
	}
	return Mergeability{
		BaseRef:       base,
		HeadRef:       head,
		Ahead:         ahead,
		Behind:        behind,
		HasConflicts:  len(conflicts) > 0,
		ConflictPaths: conflicts,
		MergeBase:     mb.Hash.String(),
	}, nil
}

func countCommitsBetween(repo *gogit.Repository, from, to *object.Commit) (int, error) {
	commits, err := commitRange(repo, from.Hash, to.Hash)
	return len(commits), err
}
