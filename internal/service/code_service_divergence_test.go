package service

import (
	"context"
	"errors"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/memory"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

// With no commit dated before its parent, the counts are git rev-list --left-right --count base...tip: what each tip
// reaches and the other doesn't.
func TestDivergence_MatchesReachability(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	for range 200 {
		commits := randomHistory(rng, false)
		repo, hashes := writeRangeHistory(t, commits)
		reaches := reachability(commits)
		for range 20 {
			base, tip := commits[rng.IntN(len(commits))].name, commits[rng.IntN(len(commits))].name
			fromBase, fromTip := reaches(base), reaches(tip)
			wantAhead, wantBehind, shared := 0, 0, false
			for c := range fromTip {
				if fromBase[c] {
					shared = true
				} else {
					wantAhead++
				}
			}
			for c := range fromBase {
				if !fromTip[c] {
					wantBehind++
				}
			}
			ahead, behind, capped, err := NewCodeService(czconfig.GitConfig{}).Divergence(context.Background(), repo, hashes[base], hashes[tip], 1000)
			if !shared {
				if !errors.Is(err, ErrNoCommonAncestor) {
					t.Fatalf("Divergence(%s, %s) error = %v, want ErrNoCommonAncestor\nhistory: %v", base, tip, err, commits)
				}
				continue
			}
			if err != nil || capped || ahead != wantAhead || behind != wantBehind {
				t.Fatalf("Divergence(%s, %s) = %d, %d, %v, %v; want %d, %d, false, nil\nhistory: %v",
					base, tip, ahead, behind, capped, err, wantAhead, wantBehind, commits)
			}
		}
	}
}

func TestDivergence_Shapes(t *testing.T) {
	line := func(prefix string, from string, n int, start time.Duration) []rangeCommit {
		var out []rangeCommit
		parent := from
		for i := 1; i <= n; i++ {
			name := prefix + string(rune('0'+i))
			var parents []string
			if parent != "" {
				parents = []string{parent}
			}
			out = append(out, rangeCommit{name, parents, start + time.Duration(i)*time.Minute})
			parent = name
		}
		return out
	}
	trunk := line("m", "", 5, 0)
	tests := []struct {
		name          string
		commits       []rangeCommit
		base, tip     string
		ahead, behind int
	}{
		{"equal", trunk, "m5", "m5", 0, 0},
		{"ahead", append(trunk, line("f", "m5", 3, time.Hour)...), "m5", "f3", 3, 0},
		{"behind", trunk, "m5", "m2", 0, 3},
		{"diverged", append(append(trunk, line("f", "m3", 4, time.Hour)...), line("n", "m5", 2, 2*time.Hour)...), "n2", "f4", 4, 4},
		{"criss-cross", append(trunk,
			rangeCommit{"a1", []string{"m5"}, time.Hour},
			rangeCommit{"b1", []string{"m5"}, time.Hour + time.Minute},
			rangeCommit{"a2", []string{"a1", "b1"}, 2 * time.Hour},
			rangeCommit{"b2", []string{"b1", "a1"}, 2*time.Hour + time.Minute},
			rangeCommit{"a3", []string{"a2"}, 3 * time.Hour},
		), "b2", "a3", 2, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, hashes := writeRangeHistory(t, tt.commits)
			ahead, behind, capped, err := NewCodeService(czconfig.GitConfig{}).Divergence(context.Background(), repo, hashes[tt.base], hashes[tt.tip], 100)
			if err != nil || capped || ahead != tt.ahead || behind != tt.behind {
				t.Errorf("Divergence = %d, %d, %v, %v; want %d, %d, false, nil", ahead, behind, capped, err, tt.ahead, tt.behind)
			}
		})
	}
}

// The history below the line is missing, so a walk that reads past the cap toward the root fails instead of answering.
func TestDivergence_Cap(t *testing.T) {
	h := newPushHistory(t, t.TempDir(), "tester@example.com", time.Minute)
	root := h.shallowLine(1)
	atCap := h.line(10, root)
	long := h.line(201, atCap)
	branch := h.line(3, atCap)
	svc := NewCodeService(czconfig.GitConfig{})
	tests := []struct {
		name          string
		base, tip     plumbing.Hash
		ahead, behind int
	}{
		{"tip far behind", long, root, 0, 10},
		{"recent branch on an old fork", long, branch, 3, 10},
		{"tip far ahead", root, long, 10, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ahead, behind, capped, err := svc.Divergence(context.Background(), h.repo, tt.base, tt.tip, 10)
			if err != nil || !capped || ahead != tt.ahead || behind != tt.behind {
				t.Errorf("Divergence = %d, %d, %v, %v; want %d, %d, true, nil", ahead, behind, capped, err, tt.ahead, tt.behind)
			}
		})
	}
}

// A walk can't settle among commits from one second, so only the cap stops it short of the missing history.
func TestDivergence_SameSecondHistoryStopsAtTheCap(t *testing.T) {
	h := newPushHistory(t, t.TempDir(), "tester@example.com", 0)
	fork := h.line(30, h.shallowLine(1))
	base := h.line(200, fork)
	tip := h.line(3, fork)
	_, _, capped, err := NewCodeService(czconfig.GitConfig{}).Divergence(context.Background(), h.repo, base, tip, 10)
	if err != nil || !capped {
		t.Errorf("Divergence capped, err = %v, %v; want true, nil", capped, err)
	}
}

// Here a commit popped as reached from one side is reached from the other only after nothing queued is one-sided, by
// way of a commit from the same second. Stopping there, as git's merge-base paint does, counts one too many ahead.
func TestDivergence_SameSecondTies(t *testing.T) {
	later := 49 * time.Second
	history := []rangeCommit{
		{"c0", nil, 0}, {"c1", []string{"c0"}, 0}, {"c2", []string{"c1"}, 0}, {"c3", []string{"c0", "c1"}, 0},
		{"c4", []string{"c2"}, 0}, {"c5", []string{"c2"}, 0}, {"c6", []string{"c4"}, 0},
		{"c7", []string{"c5", "c0", "c6"}, 0}, {"c8", []string{"c7"}, 0}, {"c9", []string{"c0", "c4"}, 0},
		{"c10", []string{"c4", "c8"}, 0}, {"c11", []string{"c10", "c1"}, 0}, {"c12", []string{"c6"}, 0},
		{"c13", []string{"c4", "c5", "c12"}, 0}, {"c14", []string{"c2", "c9", "c3"}, 0}, {"c15", []string{"c0"}, 0},
		{"c16", []string{"c0", "c13"}, later}, {"c17", []string{"c10", "c5", "c16"}, later},
		{"c23", []string{"c4", "c16"}, later},
	}
	repo, hashes := writeRangeHistory(t, history)
	ahead, behind, capped, err := NewCodeService(czconfig.GitConfig{}).Divergence(context.Background(), repo, hashes["c13"], hashes["c23"], 100)
	if err != nil || capped || ahead != 2 || behind != 0 {
		t.Errorf("Divergence = %d, %d, %v, %v; want 2, 0, false, nil", ahead, behind, capped, err)
	}
}

func TestDivergence_CapExactlyHit(t *testing.T) {
	h := newPushHistory(t, t.TempDir(), "tester@example.com", time.Minute)
	fork := h.line(3)
	base := h.line(10, fork)
	tip := h.line(10, fork)
	ahead, behind, capped, err := NewCodeService(czconfig.GitConfig{}).Divergence(context.Background(), h.repo, base, tip, 10)
	if err != nil || capped || ahead != 10 || behind != 10 {
		t.Errorf("Divergence = %d, %d, %v, %v; want 10, 10, false, nil", ahead, behind, capped, err)
	}
}

func TestDivergence_CachesByPairAcrossRepos(t *testing.T) {
	history := []rangeCommit{
		{"c0", nil, 0},
		{"c1", []string{"c0"}, time.Minute},
		{"c2", []string{"c1"}, 2 * time.Minute},
		{"d1", []string{"c1"}, 3 * time.Minute},
	}
	first, hashes := writeRangeHistory(t, history)
	second, again := writeRangeHistory(t, history)
	if again["d1"] != hashes["d1"] {
		t.Fatal("identical histories wrote different hashes")
	}
	counter := &objectReadCounter{Storer: second.Storer}
	counted, err := gogit.Open(counter, nil)
	if err != nil {
		t.Fatalf("open counted repo: %v", err)
	}
	svc := NewCodeService(czconfig.GitConfig{})
	for _, repo := range []*gogit.Repository{first, counted} {
		ahead, behind, capped, err := svc.Divergence(context.Background(), repo, hashes["c2"], hashes["d1"], 100)
		if err != nil || capped || ahead != 1 || behind != 1 {
			t.Fatalf("Divergence = %d, %d, %v, %v; want 1, 1, false, nil", ahead, behind, capped, err)
		}
	}
	if counter.reads != 0 {
		t.Errorf("second repo read %d objects, want 0 (cache hit)", counter.reads)
	}
}

func TestDivergence_NoCommonAncestorIsCached(t *testing.T) {
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	h := &pushHistory{t: t, repo: repo, email: "t@example.com", when: time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC), step: time.Minute}
	a, b := h.line(2), h.line(3)
	svc := NewCodeService(czconfig.GitConfig{})
	for range 2 {
		if _, _, _, err := svc.Divergence(context.Background(), repo, a, b, 100); !errors.Is(err, ErrNoCommonAncestor) {
			t.Fatalf("Divergence error = %v, want ErrNoCommonAncestor", err)
		}
	}
}

func TestDivergenceMany(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, "alice", "div.git")
	h := newPushHistory(t, gitDir, "tester@example.com", time.Minute)
	trunk := h.line(3)
	feature := h.line(2, trunk)
	mainTip := h.line(1, trunk)
	orphan := h.line(1)
	for name, hash := range map[string]plumbing.Hash{"main": mainTip, "feature": feature, "orphan": orphan} {
		if err := h.repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(name), hash)); err != nil {
			t.Fatal(err)
		}
	}
	svc := NewCodeService(czconfig.GitConfig{ReposRoot: root})

	got, err := svc.DivergenceMany(context.Background(), "alice", "div", "main", []string{"main", "feature", "orphan", "missing"})
	if err != nil {
		t.Fatalf("DivergenceMany: %v", err)
	}
	if len(got) != 4 {
		t.Fatalf("got %d results, want 4", len(got))
	}
	if g := got[0]; g.Err != nil || g.Ahead != 0 || g.Behind != 0 {
		t.Errorf("main = %+v, want 0, 0", g)
	}
	if g := got[1]; g.Err != nil || g.Ahead != 2 || g.Behind != 1 || g.Capped {
		t.Errorf("feature = %+v, want 2 ahead, 1 behind", g)
	}
	if g := got[2]; !errors.Is(g.Err, ErrNoCommonAncestor) {
		t.Errorf("orphan = %+v, want ErrNoCommonAncestor", g)
	}
	if g := got[3]; !errors.Is(g.Err, ErrRefNotFound) {
		t.Errorf("missing = %+v, want ErrRefNotFound", g)
	}
}

type objectReadCounter struct {
	storage.Storer
	reads int
}

func (c *objectReadCounter) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	c.reads++
	return c.Storer.EncodedObject(t, h)
}
