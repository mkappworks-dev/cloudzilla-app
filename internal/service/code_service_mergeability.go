package service

import (
	"context"
	"errors"
	"sync"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// Captures raw git-level state only; branch protection / required checks / reviews are layered on top by the PR handler.
type Mergeability struct {
	BaseRef      string
	HeadRef      string
	Ahead        int // commits in head not in base (excludes merge base)
	Behind       int // commits in base not in head (excludes merge base)
	HasConflicts bool
	// ConflictPaths names the paths that conflict, sorted; empty for unrelated histories, which conflict wholesale.
	ConflictPaths []string
	MergeBase     string // SHA, empty if no common ancestor
}

func (s *CodeService) Mergeability(ctx context.Context, owner, repoName, base, head string) (Mergeability, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return Mergeability{}, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return Mergeability{}, err
	}
	headCommit, _, err := resolveRef(repo, head)
	if err != nil {
		return Mergeability{}, err
	}
	key := mergeabilityKey{owner, repoName, baseCommit.Hash.String(), headCommit.Hash.String()}
	if m, ok := mergeabilityCache.get(key); ok {
		m.BaseRef, m.HeadRef = base, head
		return m, nil
	}
	m, err := mergeabilityOf(repo, base, head, baseCommit, headCommit)
	if err == nil {
		mergeabilityCache.put(key, m)
	}
	return m, err
}

// HeadAddsCommits reports whether head has a commit base lacks, the condition for a pull request to have anything to
// merge. An unresolvable base counts as true: the caller has no better answer than to let the request proceed.
func (s *CodeService) HeadAddsCommits(ctx context.Context, owner, repoName, base string, head plumbing.Hash) (bool, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return false, err
	}
	baseCommit, _, err := resolveRef(repo, base)
	if err != nil {
		return true, nil
	}
	commits, err := commitRange(repo, baseCommit.Hash, head)
	return len(commits) > 0, err
}

type mergeabilityKey struct{ owner, repo, base, head string }

const mergeabilityCacheMax = 1024

// mergeabilityCache is keyed by both tip commits, so a push is a new key and an entry never goes stale: every PR tab
// asks, and the answer costs a merge-base search, two walks and a file-level merge.
var mergeabilityCache = &mergeabilityMemo{m: map[mergeabilityKey]Mergeability{}}

type mergeabilityMemo struct {
	mu sync.Mutex
	m  map[mergeabilityKey]Mergeability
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
	if len(c.m) >= mergeabilityCacheMax {
		clear(c.m)
	}
	c.m[k] = v
}

func mergeabilityOf(repo *gogit.Repository, base, head string, baseCommit, headCommit *object.Commit) (Mergeability, error) {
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
	_, conflicts, err := mergeFilesDetailed(mb, baseCommit, headCommit)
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

// Counts commits reachable from `to` but not from `from`.
func countCommitsBetween(repo *gogit.Repository, from, to *object.Commit) (int, error) {
	commits, err := commitRange(repo, from.Hash, to.Hash)
	return len(commits), err
}
