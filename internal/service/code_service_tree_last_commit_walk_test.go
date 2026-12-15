package service

import (
	"context"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// oracleLastCommit is the per-entry walk the shared walk replaced, kept as the reference for
// TestLastCommitsInDir_MatchesPerEntryWalk.
func oracleLastCommit(repo *gogit.Repository, head *object.Commit, path string) (*object.Commit, error) {
	names := strings.Split(path, "/")
	c := head
	entry, err := entryAt(repo, c, names)
	if err != nil {
		return nil, err
	}
	for {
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

// randomTreeHistory builds a DAG of commits whose trees mutate at random: edits, deletions, re-additions of an earlier
// value, renames (delete plus add of the same content) and merges that take each path from either parent. Contents
// come from a tiny pool, so unrelated commits often produce identical blobs, and committer times are shuffled so
// the walk cannot lean on time order.
func randomTreeHistory(t *testing.T, rng *rand.Rand, n int) (*gogit.Repository, []plumbing.Hash) {
	t.Helper()
	repo, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{"a", "b", "c", "d", "e", "f", "d/x", "d/y", "d/sub/p", "d/sub/q", "d/sub/r", "g/h", "g/i"}
	// "d" is a directory in the paths above, so keep a plain file out of its way.
	fileOK := func(state map[string]string, p string) bool {
		for q := range state {
			if strings.HasPrefix(q, p+"/") || strings.HasPrefix(p, q+"/") {
				return false
			}
		}
		return true
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	states := make([]map[string]string, 0, n)
	hashes := make([]plumbing.Hash, 0, n)
	for i := 0; i < n; i++ {
		var parents []int
		state := map[string]string{}
		if i > 0 {
			parents = append(parents, i-1-rng.Intn(min(i, 3)))
			if i > 1 && rng.Intn(4) == 0 {
				if other := rng.Intn(i); other != parents[0] {
					parents = append(parents, other)
				}
			}
			for p, v := range states[parents[0]] {
				state[p] = v
			}
			if len(parents) == 2 {
				for p, v := range states[parents[1]] {
					if _, ok := state[p]; !ok && rng.Intn(2) == 0 && fileOK(state, p) {
						state[p] = v
					}
				}
				for p := range state {
					if v, ok := states[parents[1]][p]; ok && rng.Intn(3) == 0 {
						state[p] = v
					}
				}
			}
		}
		for k := rng.Intn(3); k >= 0; k-- {
			p := paths[rng.Intn(len(paths))]
			switch rng.Intn(4) {
			case 0:
				delete(state, p)
			default:
				if _, exists := state[p]; exists || fileOK(state, p) {
					state[p] = fmt.Sprintf("v%d", rng.Intn(3))
				}
			}
		}
		if len(state) == 0 {
			state["a"] = "v0"
		}
		sig := object.Signature{Name: "T", Email: "t@example.com", When: base.Add(time.Duration(rng.Intn(1000)) * time.Minute)}
		c := &object.Commit{Author: sig, Committer: sig, Message: fmt.Sprintf("c%d", i), TreeHash: putFiles(t, repo.Storer, state)}
		for _, p := range parents {
			c.ParentHashes = append(c.ParentHashes, hashes[p])
		}
		obj := repo.Storer.NewEncodedObject()
		if err := c.Encode(obj); err != nil {
			t.Fatal(err)
		}
		h, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		states = append(states, state)
		hashes = append(hashes, h)
	}
	return repo, hashes
}

func TestLastCommitsInDir_MatchesPerEntryWalk(t *testing.T) {
	ctx := context.Background()
	for seed := int64(1); seed <= 150; seed++ {
		rng := rand.New(rand.NewSource(seed))
		repo, hashes := randomTreeHistory(t, rng, 12+rng.Intn(40))
		for _, headIdx := range []int{len(hashes) - 1, rng.Intn(len(hashes))} {
			head, err := repo.CommitObject(hashes[headIdx])
			if err != nil {
				t.Fatal(err)
			}
			for _, dir := range []string{"", "d", "d/sub", "g"} {
				tree, err := head.Tree()
				if err != nil {
					t.Fatal(err)
				}
				if dir != "" {
					if tree, err = tree.Tree(dir); err != nil {
						continue // the directory does not exist at this head
					}
				}
				got, err := lastCommitsInDir(ctx, repo, head, dir, tree.Entries)
				if err != nil {
					t.Fatalf("seed %d head %d dir %q: %v", seed, headIdx, dir, err)
				}
				for i, e := range tree.Entries {
					want, err := oracleLastCommit(repo, head, joinPath(dir, e.Name))
					if err != nil {
						t.Fatal(err)
					}
					var wantHash, gotHash plumbing.Hash
					if want != nil {
						wantHash = want.Hash
					}
					if got[i] != nil {
						gotHash = got[i].Hash
					}
					if gotHash != wantHash {
						names := make([]string, 0, len(tree.Entries))
						for _, e := range tree.Entries {
							names = append(names, e.Name)
						}
						sort.Strings(names)
						t.Fatalf("seed %d head %d dir %q entry %q: shared walk %s, per-entry walk %s (entries %v)",
							seed, headIdx, dir, e.Name, gotHash, wantHash, names)
					}
				}
			}
		}
	}
}

func TestLastCommitsInDir_Canceled(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	repo, hashes := randomTreeHistory(t, rng, 20)
	head, err := repo.CommitObject(hashes[len(hashes)-1])
	if err != nil {
		t.Fatal(err)
	}
	tree, err := head.Tree()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := lastCommitsInDir(ctx, repo, head, "", tree.Entries); err != context.Canceled {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
