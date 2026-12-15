package service

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// TreeEntryWithLastCommit is a directory listing entry enriched with the
// most recent commit that touched it. Used by the tree page.
type TreeEntryWithLastCommit struct {
	Name       string
	Path       string
	IsDir      bool
	Size       int64
	LastCommit struct {
		SHA       string
		Message   string
		Author    string
		Timestamp time.Time
	}
}

// Keyed like LanguageService's cache: by the resolved commit, so a new commit
// or a new repo under the same name always misses, and by repo ID rather than
// owner/name, which account deletion and transfer hand to a different repo.
type treeCacheKey struct {
	repoID int64
	commit plumbing.Hash
	dir    string
}

type treeCacheEntry struct {
	entries  []TreeEntryWithLastCommit
	cachedAt time.Time
}

const (
	treeCacheTTL = 60 * time.Second
	// treeCacheMaxKeys: insert counter at which the eviction sweep fires.
	// Caps cache memory under unbounded SHA enumeration.
	treeCacheMaxKeys = 1024
)

// ListEntriesWithLastCommit returns the entries at `dir` enriched with the
// most recent commit that touched each entry. Results are cached per
// (repo ID, commit, dir) for treeCacheTTL.
func (s *CodeService) ListEntriesWithLastCommit(ctx context.Context, r *model.Repository, ref, dir string) ([]TreeEntryWithLastCommit, error) {
	// resolveRef treats "" as HEAD; the literal "HEAD" would be tried as a branch/tag/SHA and fail.
	if ref == "HEAD" {
		ref = ""
	}
	owner, repoName := r.OwnerName, r.Name

	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	commit, _, err := resolveRef(repo, ref)
	if err != nil {
		return nil, err
	}
	key := treeCacheKey{repoID: r.ID, commit: commit.Hash, dir: dir}
	if v, ok := s.treeCache.Load(key); ok {
		e := v.(treeCacheEntry)
		if time.Since(e.cachedAt) < treeCacheTTL {
			return e.entries, nil
		}
	}

	rootTree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	tree := rootTree
	if dir != "" {
		tree, err = rootTree.Tree(dir)
		if err != nil {
			return nil, err
		}
	}

	lasts, err := lastCommitsInDir(ctx, repo, commit, dir, tree.Entries)
	if err != nil {
		// Cancellation must propagate; otherwise partial entries ship with empty LastCommit.
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		slog.Warn("tree last-commit walk failed",
			"owner", owner, "repo", repoName, "ref", ref, "dir", dir, "error", err)
	}

	out := make([]TreeEntryWithLastCommit, 0, len(tree.Entries))
	for i, entry := range tree.Entries {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		e := TreeEntryWithLastCommit{
			Name:  entry.Name,
			Path:  joinPath(dir, entry.Name),
			IsDir: entry.Mode == filemode.Dir || entry.Mode == filemode.Submodule,
		}
		if last := lasts[i]; last != nil {
			e.LastCommit.SHA = last.Hash.String()
			e.LastCommit.Message = FirstLine(last.Message)
			e.LastCommit.Author = last.Author.Name
			e.LastCommit.Timestamp = last.Author.When
		}
		if !e.IsDir {
			blob, err := repo.BlobObject(entry.Hash)
			if err != nil {
				slog.Warn("tree blob size lookup failed",
					"owner", owner, "repo", repoName, "ref", ref, "path", e.Path,
					"hash", entry.Hash.String(), "error", err)
			} else {
				e.Size = blob.Size
			}
		}
		out = append(out, e)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return out[i].Name < out[j].Name
	})

	s.cacheTreeEntries(ctx, key, out)
	return out, nil
}

// cacheTreeEntries stores entries and triggers an expired-entry sweep once
// inserts cross treeCacheMaxKeys. Best-effort counter — sync.Map has no Len.
func (s *CodeService) cacheTreeEntries(ctx context.Context, key treeCacheKey, entries []TreeEntryWithLastCommit) {
	s.treeCache.Store(key, treeCacheEntry{entries: entries, cachedAt: time.Now()})
	if atomic.AddInt64(&s.treeCacheKeys, 1) > treeCacheMaxKeys {
		atomic.StoreInt64(&s.treeCacheKeys, 0)
		now := time.Now()
		s.treeCache.Range(func(k, v any) bool {
			e, ok := v.(treeCacheEntry)
			if !ok {
				slog.Warn("treeCache: unexpected value type during sweep", "key", k)
				return true
			}
			if now.Sub(e.cachedAt) >= treeCacheTTL {
				s.treeCache.Delete(k)
			}
			return true
		})
	}
}

// LastCommitForPath returns the most recent commit that touched path reachable from ref; for the root ("") that is
// ref's own commit.
func (s *CodeService) LastCommitForPath(ctx context.Context, owner, repoName, ref, path string) (*object.Commit, error) {
	if ref == "HEAD" {
		ref = ""
	}
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	commit, _, err := resolveRef(repo, ref)
	if err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if path == "" {
		return commit, nil
	}
	return s.lastCommitTouching(ctx, repo, commit, path)
}

// lastCommitTouching returns the newest commit whose entry for path differs from its parents', as `git log -1 -- path`
// does: a commit whose entry matches a parent's is skipped and the walk follows that parent alone. go-git's PathFilter
// log is no substitute, since it reports the commit after a merge for paths that commit left alone.
func (s *CodeService) lastCommitTouching(ctx context.Context, repo *gogit.Repository, headCommit *object.Commit, path string) (*object.Commit, error) {
	names := strings.Split(path, "/")
	c := headCommit
	entry, err := entryAt(repo, c, names)
	if err != nil {
		return nil, err
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var next *object.Commit
		var nextEntry object.TreeEntry
		for _, ph := range c.ParentHashes {
			parent, err := repo.CommitObject(ph)
			if err != nil {
				return nil, err
			}
			pe, err := entryAt(repo, parent, names)
			if err != nil {
				return nil, err
			}
			if pe == entry {
				next, nextEntry = parent, pe
				break
			}
		}
		if next == nil {
			if len(c.ParentHashes) == 0 && entry == (object.TreeEntry{}) {
				return nil, nil
			}
			return c, nil
		}
		c, entry = next, nextEntry
	}
}

// entryAt is path's tree entry in c, or the zero entry when c has none. Names are not part of the comparison.
func entryAt(repo *gogit.Repository, c *object.Commit, names []string) (object.TreeEntry, error) {
	tree, err := c.Tree()
	if err != nil {
		return object.TreeEntry{}, err
	}
	for i, name := range names {
		var found *object.TreeEntry
		for j := range tree.Entries {
			if tree.Entries[j].Name == name {
				found = &tree.Entries[j]
				break
			}
		}
		if found == nil {
			return object.TreeEntry{}, nil
		}
		if i == len(names)-1 {
			return object.TreeEntry{Mode: found.Mode, Hash: found.Hash}, nil
		}
		if found.Mode != filemode.Dir {
			return object.TreeEntry{}, nil
		}
		if tree, err = object.GetTree(repo.Storer, found.Hash); err != nil {
			return object.TreeEntry{}, err
		}
	}
	return object.TreeEntry{}, nil
}

func joinPath(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

// FirstLine returns the subject line (first \n-terminated segment) of s.
func FirstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
