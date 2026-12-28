package service

import (
	"context"
	"math/rand/v2"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// The default branch moves forward, sideways and back between the questions, and the clocks are wrong.
func TestHeldBy_AgreesWithAPlainSearchWhileTheDefaultBranchMoves(t *testing.T) {
	for seed := range uint64(30) {
		rng := rand.New(rand.NewPCG(seed, 1))
		repo, err := gogit.Init(memory.NewStorage(), nil)
		if err != nil {
			t.Fatal(err)
		}
		parents := map[plumbing.Hash][]plumbing.Hash{}
		var all []plumbing.Hash
		for range 60 {
			var ps []plumbing.Hash
			for range rng.IntN(3) {
				if len(all) > 0 {
					ps = append(ps, all[len(all)-1-rng.IntN(min(len(all), 8))])
				}
			}
			when := time.Unix(int64(1_000_000+rng.IntN(5000)), 0)
			h := testutil.WriteCommitBy(t, repo.Storer, object.Signature{Name: "T", Email: "t@example.com", When: when}, string(rune('a'+len(all))), ps...)
			all, parents[h] = append(all, h), ps
		}
		held := func(sha plumbing.Hash, tips []plumbing.Hash) bool {
			seen := map[plumbing.Hash]bool{}
			for todo := tips; len(todo) > 0; {
				h := todo[0]
				todo = todo[1:]
				if h == sha {
					return true
				}
				if !seen[h] {
					seen[h] = true
					todo = append(todo[:len(todo):len(todo)], parents[h]...)
				}
			}
			return false
		}
		svc := NewRefAccessService(nil, nil, nil)
		svc.nearTips = 1
		for range 200 {
			main := all[rng.IntN(len(all))]
			tips := []plumbing.Hash{main, all[rng.IntN(len(all))], all[rng.IntN(len(all))]}
			sha := all[rng.IntN(len(all))]
			got, err := svc.heldBy(context.Background(), repo, 1, sha, main, tips)
			if err != nil {
				t.Fatal(err)
			}
			if want := held(sha, tips); got != want {
				t.Fatalf("seed %d: heldBy = %v, want %v", seed, got, want)
			}
		}
	}
}

func TestTrunk_AnswersFromMemoryAfterAForwardPush(t *testing.T) {
	st := memory.NewStorage()
	repo, err := gogit.Init(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := testutil.WriteCommit(t, st, "first")
	tip := first
	for range 10 {
		tip = testutil.WriteCommit(t, st, "next", tip)
	}
	tr := &trunk{seen: map[plumbing.Hash]struct{}{}}
	if err := tr.moveTo(t.Context(), repo, tip); err != nil {
		t.Fatal(err)
	}
	if ok, err := tr.has(t.Context(), repo, plumbing.ZeroHash); ok || err != nil {
		t.Fatal(ok, err)
	}
	// Reading the old history again would now fail.
	delete(st.Commits, first)
	delete(st.Objects, first)
	if err := tr.moveTo(t.Context(), repo, testutil.WriteCommit(t, st, "pushed", tip)); err != nil {
		t.Fatal(err)
	}
	if ok, err := tr.has(t.Context(), repo, first); !ok || err != nil {
		t.Errorf("has = %v, %v", ok, err)
	}
}
