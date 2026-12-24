package service_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type stackEnv struct {
	*forkPullEnv
	stacks *service.StackService
	repo   *model.Repository
	repoID int64
	actor  service.CloseActor
	shas   map[string]string
}

// newStackEnv gives the upstream repository branches a, b and c, each one commit on top of the last, and b2 beside b.
func newStackEnv(t *testing.T) *stackEnv {
	t.Helper()
	e := &stackEnv{forkPullEnv: newForkPullEnv(t), shas: map[string]string{}}
	pullStore := store.NewPullStore(e.db)
	e.stacks = service.NewStackService(store.NewStackStore(e.db), pullStore)
	e.pulls.WithStacks(e.stacks)
	repo, err := e.repos.Get(context.Background(), e.upOwner, e.upRepo)
	if err != nil {
		t.Fatal(err)
	}
	e.repo, e.repoID = repo, repo.ID
	e.actor = service.CloseActor{UserID: e.upOwnerID, Username: e.upOwner}
	git, err := gogit.PlainOpen(filepath.Join(e.root, e.upOwner, e.upRepo+".git"))
	if err != nil {
		t.Fatal(err)
	}
	tips := map[string]plumbing.Hash{"main": e.mainHash}
	for _, b := range []struct{ name, parent string }{{"a", "main"}, {"b", "a"}, {"c", "b"}, {"b2", "a"}} {
		tips[b.name] = testutil.WriteCommit(t, git.Storer, b.name, tips[b.parent])
		ref := plumbing.NewHashReference(plumbing.NewBranchReferenceName(b.name), tips[b.name])
		if err := git.Storer.SetReference(ref); err != nil {
			t.Fatal(err)
		}
		e.shas[b.name] = tips[b.name].String()
	}
	return e
}

func (e *stackEnv) open(t *testing.T, head, base string) *model.PullRequest {
	t.Helper()
	return e.openAs(t, e.upOwnerID, "", head, base)
}

// openAs also checks that StackBelow foretold where the pull request ends up.
func (e *stackEnv) openAs(t *testing.T, authorID int64, headRepo, head, base string) *model.PullRequest {
	t.Helper()
	ctx := context.Background()
	repo, err := e.repos.Get(ctx, e.upOwner, e.upRepo)
	if err != nil {
		t.Fatal(err)
	}
	below, err := e.pulls.StackBelow(ctx, repo, authorID, headRepo, head, base)
	if err != nil {
		t.Fatalf("stack below %s on %s: %v", head, base, err)
	}
	pr, err := e.pulls.CreateFromHead(ctx, e.upOwner, e.upRepo, headRepo, authorID, head, "", head, base, false, nil)
	if err != nil {
		t.Fatalf("open %s on %s: %v", head, base, err)
	}
	var want, got []int
	for _, m := range below {
		want = append(want, m.Number)
	}
	st, err := e.stacks.ForPull(ctx, e.repoID, pr.Number)
	if err == nil {
		for _, m := range st.Members[:len(st.Members)-1] {
			got = append(got, m.Number)
		}
	} else if !errors.Is(err, service.ErrNotStacked) {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s on %s went on top of %v, StackBelow said %v", head, base, got, want)
	}
	return pr
}

// openUnstacked opens a pull request the way one opened before stacks existed was: linked to nothing.
func (e *stackEnv) openUnstacked(t *testing.T, head, base string) *model.PullRequest {
	t.Helper()
	e.pulls.WithStacks(nil)
	defer e.pulls.WithStacks(e.stacks)
	return e.open(t, head, base)
}

func (e *stackEnv) assertStack(t *testing.T, number int, want ...int) *model.Stack {
	t.Helper()
	st, err := e.stacks.ForPull(context.Background(), e.repoID, number)
	if err != nil {
		t.Fatalf("stack of #%d: %v", number, err)
	}
	var got []int
	for i, m := range st.Members {
		got = append(got, m.Number)
		if m.StackPosition != i+1 {
			t.Errorf("#%d has position %d, want %d", m.Number, m.StackPosition, i+1)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stack of #%d = %v, want %v", number, got, want)
	}
	return st
}

func (e *stackEnv) assertUnstacked(t *testing.T, number int) {
	t.Helper()
	if _, err := e.stacks.ForPull(context.Background(), e.repoID, number); !errors.Is(err, service.ErrNotStacked) {
		t.Errorf("stack of #%d: err = %v, want ErrNotStacked", number, err)
	}
}

func TestPullCreate_JoinsTheStackOfItsBase(t *testing.T) {
	e := newStackEnv(t)
	a := e.open(t, "a", "main")
	e.assertUnstacked(t, a.Number)

	b := e.open(t, "b", "a")
	first := e.assertStack(t, a.Number, a.Number, b.Number)

	c := e.open(t, "c", "b")
	st := e.assertStack(t, b.Number, a.Number, b.Number, c.Number)
	if st.ID != first.ID {
		t.Errorf("the third pull request made stack %d instead of extending %d", st.ID, first.ID)
	}
	for i, want := range []string{"", e.shas["a"], e.shas["b"]} {
		if got := st.Members[i].StackBaseSHA; got != want {
			t.Errorf("member %d: stack_base_sha = %q, want %q", i+1, got, want)
		}
	}
}

func TestPullCreate_StaysOutOfAStack(t *testing.T) {
	t.Run("second child", func(t *testing.T) {
		e := newStackEnv(t)
		a, b := e.open(t, "a", "main"), e.open(t, "b", "a")
		second := e.open(t, "b2", "a")
		e.assertUnstacked(t, second.Number)
		e.assertStack(t, a.Number, a.Number, b.Number)
	})
	t.Run("closed parent", func(t *testing.T) {
		e := newStackEnv(t)
		a := e.open(t, "a", "main")
		if err := store.NewPullStore(e.db).UpdateState(context.Background(), a.ID, model.PRStateClosed); err != nil {
			t.Fatal(err)
		}
		e.assertUnstacked(t, e.open(t, "b", "a").Number)
	})
	t.Run("fork", func(t *testing.T) {
		e := newStackEnv(t)
		a := e.open(t, "a", "main")
		pr := e.openAs(t, e.forkerID, e.forkOwner+"/"+e.forkRepo, "fix-x", "a")
		e.assertUnstacked(t, pr.Number)
		e.assertUnstacked(t, a.Number)
	})
	t.Run("author without write access", func(t *testing.T) {
		e := newStackEnv(t)
		a := e.open(t, "a", "main")
		pr := e.openAs(t, e.forkerID, "", "b", "a")
		e.assertUnstacked(t, pr.Number)
		e.assertUnstacked(t, a.Number)
	})
	t.Run("parent from the default branch", func(t *testing.T) {
		e := newStackEnv(t)
		testutil.Exec(t, e.db, `UPDATE repositories SET default_branch = 'a' WHERE id = $1`, e.repoID)
		e.open(t, "a", "main")
		e.assertUnstacked(t, e.open(t, "b", "a").Number)
	})
	t.Run("parent from a protected branch", func(t *testing.T) {
		e := newStackEnv(t)
		rules := service.NewBranchProtectionService(store.NewBranchProtectionStore(e.db), store.NewPullReviewStore(e.db), store.NewCommitStatusStore(e.db))
		e.stacks.WithRestack(nil, rules, nil, nil)
		if err := rules.Create(context.Background(), &model.BranchProtection{RepoID: e.repoID, Pattern: "a"}); err != nil {
			t.Fatal(err)
		}
		e.open(t, "a", "main")
		e.assertUnstacked(t, e.open(t, "b", "a").Number)
	})
	t.Run("two pull requests from the base branch", func(t *testing.T) {
		e := newStackEnv(t)
		e.open(t, "b", "main")
		e.open(t, "b", "a")
		e.assertUnstacked(t, e.open(t, "c", "b").Number)
	})
	t.Run("loop", func(t *testing.T) {
		e := newStackEnv(t)
		a := e.open(t, "a", "main")
		if _, err := e.db.Exec(`UPDATE pull_requests SET base_branch = 'b' WHERE id = $1`, a.ID); err != nil {
			t.Fatal(err)
		}
		e.assertUnstacked(t, e.open(t, "b", "a").Number)
	})
}

func TestStackSubmit_CreatesAndExtends(t *testing.T) {
	e := newStackEnv(t)
	ctx := context.Background()
	a, b, c := e.openUnstacked(t, "a", "main"), e.openUnstacked(t, "b", "a"), e.openUnstacked(t, "c", "b")

	st, created, err := e.stacks.Submit(ctx, e.repo, e.actor, []int{a.Number, b.Number})
	if err != nil || !created {
		t.Fatalf("create: created = %v, err = %v", created, err)
	}
	extended, created, err := e.stacks.Submit(ctx, e.repo, e.actor, []int{a.Number, b.Number, c.Number})
	if err != nil || created || extended.ID != st.ID {
		t.Fatalf("extend: stack = %+v, created = %v, err = %v", extended, created, err)
	}
	got := e.assertStack(t, c.Number, a.Number, b.Number, c.Number)
	if got.Members[2].StackBaseSHA != e.shas["b"] {
		t.Errorf("c's stack_base_sha = %q, want b's head", got.Members[2].StackBaseSHA)
	}
	if _, created, err := e.stacks.Submit(ctx, e.repo, e.actor, []int{a.Number, b.Number, c.Number}); err != nil || created {
		t.Errorf("the same list again: created = %v, err = %v", created, err)
	}
}

func TestStackSubmit_NamesTheMemberThatBreaksTheChain(t *testing.T) {
	e := newStackEnv(t)
	a, b, c := e.open(t, "a", "main"), e.open(t, "b", "a"), e.open(t, "c", "b")
	b2 := e.open(t, "b2", "a")

	for name, tc := range map[string]struct {
		numbers []int
		want    int
	}{
		"wrong base":           {[]int{a.Number, c.Number}, c.Number},
		"listed twice":         {[]int{a.Number, a.Number}, a.Number},
		"missing":              {[]int{a.Number, 999}, 999},
		"drops a member":       {[]int{a.Number, b.Number}, c.Number},
		"starts in the middle": {[]int{b.Number, c.Number}, b.Number},
		"replaces a member":    {[]int{a.Number, b2.Number}, b2.Number},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := e.stacks.Submit(context.Background(), e.repo, e.actor, tc.numbers)
			var broken *service.StackChainError
			if !errors.As(err, &broken) || broken.Number != tc.want {
				t.Errorf("err = %v, want a StackChainError naming #%d", err, tc.want)
			}
		})
	}
	e.assertStack(t, a.Number, a.Number, b.Number, c.Number)
	if _, _, err := e.stacks.Submit(context.Background(), e.repo, e.actor, []int{a.Number}); !errors.Is(err, service.ErrStackTooFew) {
		t.Errorf("one pull request: err = %v, want ErrStackTooFew", err)
	}
}

func TestStackStoreAppend_RefusesAStaleTop(t *testing.T) {
	e := newStackEnv(t)
	a, b := e.open(t, "a", "main"), e.open(t, "b", "a")
	c := e.openUnstacked(t, "c", "b")
	st := e.assertStack(t, a.Number, a.Number, b.Number)

	err := store.NewStackStore(e.db).Append(context.Background(), st.ID, a.ID, []store.StackAppend{{PullID: c.ID}})
	if !errors.Is(err, store.ErrStackChanged) {
		t.Errorf("err = %v, want ErrStackChanged", err)
	}
	e.assertUnstacked(t, c.Number)
}

func TestStackForPull_MissingPull(t *testing.T) {
	e := newStackEnv(t)
	if _, err := e.stacks.ForPull(context.Background(), e.repoID, 999); !errors.Is(err, sql.ErrNoRows) {
		t.Errorf("err = %v, want sql.ErrNoRows", err)
	}
}

func TestStacking_RefusesTheDefaultBranchAboveTheBottom(t *testing.T) {
	e := newStackEnv(t)
	testutil.Exec(t, e.db, `UPDATE repositories SET default_branch = 'b' WHERE id = $1`, e.repoID)
	e.repo.DefaultBranch = "b"
	a, b := e.open(t, "a", "main"), e.open(t, "b", "a")
	e.assertUnstacked(t, b.Number)

	_, _, err := e.stacks.Submit(context.Background(), e.repo, e.actor, []int{a.Number, b.Number})
	var broken *service.StackChainError
	if !errors.As(err, &broken) || broken.Number != b.Number {
		t.Errorf("err = %v, want a StackChainError naming #%d", err, b.Number)
	}
}
