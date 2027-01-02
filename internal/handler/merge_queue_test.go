package handler_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// queueFixture has a stack of pull requests 1 to 3 and a main with a queue that requires the check ci.
type queueFixture struct {
	*stackFixture
	store *store.MergeQueueStore
}

func newQueueFixture(t *testing.T) *queueFixture {
	t.Helper()
	f := &queueFixture{stackFixture: newStackFixture(t)}
	f.store = store.NewMergeQueueStore(f.db)
	f.protect(t, "main", `require_status_checks = '{ci}', merge_queue = TRUE`)
	return f
}

// single opens a pull request that adds one file, whose check has passed.
func (f *queueFixture) single(t *testing.T, name string) int {
	t.Helper()
	if err := f.code.CreateBranch(t.Context(), service.FullViewOf(f.owner.name, f.name), name, "main"); err != nil {
		t.Fatal(err)
	}
	f.commit(t, name, name+".txt", name+"\n")
	f.open(t, name, "main")
	f.status(t, name)
	var number int
	if err := f.db.QueryRow(`SELECT MAX(number) FROM pull_requests WHERE repo_id = $1`, f.id).Scan(&number); err != nil {
		t.Fatal(err)
	}
	return number
}

func (f *queueFixture) repo(t *testing.T) *model.Repository {
	t.Helper()
	repo, err := f.svc.Repo.GetByID(t.Context(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func (f *queueFixture) tryAdd(t *testing.T, by signedInUser, number int, strategy string) error {
	t.Helper()
	_, err := f.svc.MergeQueue.Add(t.Context(), f.repo(t), f.pull(t, number), service.QueueAsk{
		Strategy: strategy, Actor: service.CloseActor{UserID: by.id, Username: by.name}, Publish: service.PublishAnswer(false),
	})
	testutil.WaitForBackground(t)
	return err
}

func (f *queueFixture) add(t *testing.T, number int, strategy string) {
	t.Helper()
	if err := f.tryAdd(t, f.owner, number, strategy); err != nil {
		t.Fatalf("add #%d: %v", number, err)
	}
}

func (f *queueFixture) look(t *testing.T) {
	t.Helper()
	testutil.WaitForBackground(t)
	f.svc.MergeQueue.Wake(f.id)
	testutil.WaitForBackground(t)
}

func (f *queueFixture) entry(t *testing.T, number int) *model.MergeQueueEntry {
	t.Helper()
	e, _, err := f.store.EntryOf(t.Context(), f.pull(t, number).ID)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (f *queueFixture) line(t *testing.T) []int {
	t.Helper()
	entries, err := f.store.EntriesOf(t.Context(), f.id, "main")
	if err != nil {
		t.Fatal(err)
	}
	out := []int{}
	for _, e := range entries {
		out = append(out, e.Top().Number)
	}
	return out
}

func (f *queueFixture) report(t *testing.T, sha, state string) {
	t.Helper()
	rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/statuses/"+sha, f.owner.token, `{"state":"`+state+`","context":"ci"}`)
	if rr.Code != http.StatusCreated {
		t.Fatalf("status on %s: %d %s", sha, rr.Code, rr.Body)
	}
	f.look(t)
}

func (f *queueFixture) main(t *testing.T) string {
	t.Helper()
	return branchHash(t, f.git, "main").String()
}

func (f *queueFixture) left(t *testing.T, number int) string {
	t.Helper()
	evs, err := f.svc.PullEvent.ListByPull(t.Context(), f.pull(t, number).ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range slices.Backward(evs) {
		if e.Type == model.PullEventUnqueued {
			return e.Detail
		}
	}
	return "(still there)"
}

func (f *queueFixture) hasQueueRef(number int) bool {
	_, err := f.git.Reference(service.QueueRef(number), true)
	return err == nil
}

func (f *queueFixture) wantMerged(t *testing.T, commit string, numbers ...int) {
	t.Helper()
	if got := f.main(t); got != commit {
		t.Errorf("main = %s, want the tested commit %s", got, commit)
	}
	for _, n := range numbers {
		if pr := f.pull(t, n); pr.State != model.PRStateMerged {
			t.Errorf("#%d is %s", n, pr.State)
		}
		merges := 0
		for _, typ := range f.events(t, n) {
			if typ == model.PullEventMerged {
				merges++
			}
		}
		if merges != 1 {
			t.Errorf("#%d has %d merged events, want 1", n, merges)
		}
		if f.hasQueueRef(n) {
			t.Errorf("#%d still has its ref", n)
		}
	}
}

func TestMergeQueue_LandsTheCommitThatPassed(t *testing.T) {
	for _, strategy := range []string{"merge", "squash", "rebase"} {
		t.Run(strategy, func(t *testing.T) {
			f := newQueueFixture(t)
			one := f.single(t, "one")
			f.commit(t, "main", "later.txt", "later\n")
			before := f.main(t)
			f.add(t, one, strategy)

			e := f.entry(t, one)
			if e.State != model.MergeQueueTesting || e.BaseSHA != before || e.CommitSHA == "" || e.TestedSHA != e.CommitSHA {
				t.Fatalf("entry = %+v", e)
			}
			if ref, err := f.git.Reference(service.QueueRef(one), true); err != nil || ref.Hash().String() != e.CommitSHA {
				t.Fatalf("queue ref = %v, %v", ref, err)
			}
			if f.main(t) != before {
				t.Fatal("main moved before the check passed")
			}
			f.report(t, e.CommitSHA, "success")
			f.wantMerged(t, e.CommitSHA, one)
			assertStrings(t, "merged files", f.files(t, before, "main"), "one.txt")
			if got := f.line(t); len(got) != 0 {
				t.Errorf("still queued: %v", got)
			}
		})
	}
}

func TestMergeQueue_LandsAStackWhole(t *testing.T) {
	for _, strategy := range []string{"merge", "squash", "rebase"} {
		t.Run(strategy, func(t *testing.T) {
			f := newQueueFixture(t)
			f.commit(t, "main", "later.txt", "later\n")
			for _, b := range []string{"a", "b", "c"} {
				f.status(t, b)
			}
			f.add(t, 2, strategy)
			e := f.entry(t, 1)
			if e == nil || len(e.Pulls) != 2 || e.Top().Number != 2 {
				t.Fatalf("entry = %+v", e)
			}
			f.report(t, e.CommitSHA, "success")
			f.wantMerged(t, e.CommitSHA, 1, 2)
			third := f.pull(t, 3)
			if third.State != model.PRStateOpen || third.BaseBranch != "main" {
				t.Errorf("#3 = %s on %s", third.State, third.BaseBranch)
			}
			assertStrings(t, "files of #3", f.files(t, "main", "c"), "c.txt")
		})
	}
}

func TestMergeQueue_TestsTheSameFilesOnce(t *testing.T) {
	for _, strategy := range []string{"merge", "squash", "rebase"} {
		t.Run(strategy, func(t *testing.T) {
			f := newQueueFixture(t)
			one := f.single(t, "one")
			before := f.main(t)
			f.add(t, one, strategy)
			if pr := f.pull(t, one); pr.State != model.PRStateMerged {
				t.Fatalf("#%d is %s", one, pr.State)
			}
			assertStrings(t, "main", f.files(t, before, "main"), "one.txt")
		})
	}
}

func TestMergeQueue_LandsInOrderWithoutBuildingAgain(t *testing.T) {
	f := newQueueFixture(t)
	one, two, three, four := f.single(t, "one"), f.single(t, "two"), f.single(t, "three"), f.single(t, "four")
	f.commit(t, "main", "later.txt", "later\n")
	for _, n := range []int{one, two, three, four} {
		f.add(t, n, "squash")
	}
	first, second, third := f.entry(t, one), f.entry(t, two), f.entry(t, three)
	if second.BaseSHA != first.CommitSHA || third.BaseSHA != second.CommitSHA {
		t.Fatal("the entries aren't built on each other")
	}
	if e := f.entry(t, four); e.State != model.MergeQueueWaiting || f.hasQueueRef(four) {
		t.Fatalf("a fourth entry was built: %+v", e)
	}

	f.report(t, second.CommitSHA, "success")
	if got := f.line(t); !slices.Equal(got, []int{one, two, three, four}) {
		t.Fatalf("queue = %v, want all: the first hasn't passed", got)
	}
	f.report(t, first.CommitSHA, "success")
	f.wantMerged(t, second.CommitSHA, one, two)
	if e := f.entry(t, three); e.CommitSHA != third.CommitSHA {
		t.Error("the third was built again")
	}
	if e := f.entry(t, four); e.State != model.MergeQueueTesting || e.BaseSHA != third.CommitSHA {
		t.Errorf("the fourth = %+v", e)
	}
}

func TestMergeQueue_AFailureWaitsForThoseAhead(t *testing.T) {
	f := newQueueFixture(t)
	one, two, three := f.single(t, "one"), f.single(t, "two"), f.single(t, "three")
	f.commit(t, "main", "later.txt", "later\n")
	for _, n := range []int{one, two, three} {
		f.add(t, n, "squash")
	}
	first, second, third := f.entry(t, one), f.entry(t, two), f.entry(t, three)

	f.report(t, second.CommitSHA, "failure")
	if got := f.line(t); !slices.Equal(got, []int{one, two, three}) {
		t.Fatalf("queue = %v", got)
	}
	f.report(t, first.CommitSHA, "success")
	f.wantMerged(t, first.CommitSHA, one)
	if got := f.left(t, two); got != "ci failed" {
		t.Errorf("#%d left: %q", two, got)
	}
	if got := f.entry(t, three); got.BaseSHA != first.CommitSHA || got.CommitSHA == third.CommitSHA {
		t.Errorf("the third wasn't built again without the second: %+v", got)
	}

	var told int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND type = 'merge_queue_left' AND subject_id = $2`, f.owner.id, two).Scan(&told); err != nil || told != 1 {
		t.Errorf("notifications = %d, %v", told, err)
	}
}

func TestMergeQueue_AFailureAheadHasTheRestTestedAgain(t *testing.T) {
	f := newQueueFixture(t)
	one, two := f.single(t, "one"), f.single(t, "two")
	f.commit(t, "main", "later.txt", "later\n")
	f.add(t, one, "squash")
	f.add(t, two, "squash")
	second := f.entry(t, two)
	f.report(t, second.CommitSHA, "failure")
	f.report(t, f.entry(t, one).CommitSHA, "error")

	if got := f.left(t, one); got != "ci failed" {
		t.Errorf("#%d left: %q", one, got)
	}
	again := f.entry(t, two)
	if again == nil || again.BaseSHA != f.main(t) || again.CommitSHA == second.CommitSHA {
		t.Fatalf("the second = %+v", again)
	}
	f.report(t, again.CommitSHA, "success")
	f.wantMerged(t, again.CommitSHA, two)
}

func TestMergeQueue_TheTimeLimitNamesTheCheck(t *testing.T) {
	f := newQueueFixture(t)
	one, two := f.single(t, "one"), f.single(t, "two")
	f.commit(t, "main", "later.txt", "later\n")
	f.add(t, one, "squash")
	f.add(t, two, "squash")
	testutil.Exec(t, f.db, `UPDATE merge_queue_entries SET built_at = NOW() - INTERVAL '61 minutes' WHERE id = $1`, f.entry(t, one).ID)
	f.look(t)
	if got := f.left(t, one); got != "ci didn't report a result in 60 minutes" {
		t.Errorf("reason = %q", got)
	}
	if got := f.line(t); !slices.Equal(got, []int{two}) {
		t.Errorf("queue = %v", got)
	}
}

func TestMergeQueue_AConflictAheadWaits(t *testing.T) {
	f := newQueueFixture(t)
	one, two := f.single(t, "one"), f.single(t, "two")
	f.commit(t, "one", "both.txt", "one\n")
	f.commit(t, "two", "both.txt", "two\n")
	f.status(t, "one")
	f.status(t, "two")
	f.commit(t, "main", "later.txt", "later\n")
	f.add(t, one, "squash")
	f.add(t, two, "squash")
	if e := f.entry(t, two); e.State != model.MergeQueueWaiting || e.Note != model.MergeQueueNoteConflict || f.hasQueueRef(two) {
		t.Fatalf("the second = %+v", e)
	}
	f.report(t, f.entry(t, one).CommitSHA, "success")
	if got := f.left(t, two); !strings.Contains(got, "conflict") {
		t.Errorf("#%d left: %q", two, got)
	}
}

func TestMergeQueue_WhatMakesAnEntryLeave(t *testing.T) {
	setRule := func(set string) func(*testing.T, *queueFixture, signedInUser) {
		return func(t *testing.T, f *queueFixture, _ signedInUser) {
			testutil.Exec(t, f.db, `UPDATE branch_protections SET `+set+` WHERE repo_id = $1`, f.id)
		}
	}
	exec := func(q string) func(*testing.T, *queueFixture, signedInUser) {
		return func(t *testing.T, f *queueFixture, w signedInUser) {
			q := strings.ReplaceAll(strings.ReplaceAll(q, "$REPO", fmt.Sprint(f.id)), "$USER", fmt.Sprint(w.id))
			testutil.Exec(t, f.db, q)
		}
	}
	for name, c := range map[string]struct {
		do   func(*testing.T, *queueFixture, signedInUser)
		want string
	}{
		"a push": {func(t *testing.T, f *queueFixture, _ signedInUser) { f.commit(t, "one", "more.txt", "more\n") }, "it has new commits"},
		"a close": {func(t *testing.T, f *queueFixture, _ signedInUser) {
			if code, body := f.patch(4, `{"state":"closed"}`); code != http.StatusOK {
				t.Fatal(code, body)
			}
		}, "it was closed"},
		"a draft": {func(t *testing.T, f *queueFixture, _ signedInUser) {
			if code, body := f.patch(4, `{"is_draft":true}`); code != http.StatusOK {
				t.Fatal(code, body)
			}
		}, "it became a draft"},
		"another base":            {exec(`UPDATE pull_requests SET base_branch = 'c' WHERE repo_id = $REPO AND number = 4`), "its base branch changed"},
		"changes requested":       {exec(`INSERT INTO pull_reviews (repo_id, pull_id, author_id, state, body) SELECT repo_id, id, $USER, 'changes_requested', '' FROM pull_requests WHERE repo_id = $REPO AND number = 4`), "changes requested"},
		"a stricter rule":         {setRule(`require_review_count = 1`), "insufficient reviews"},
		"a merge list without it": {setRule(`restrict_merges = TRUE`), "merge allowlist"},
		"lost write access":       {exec(`DELETE FROM permissions WHERE repo_id = $REPO AND user_id = $USER`), "can't write"},
		"a suspended account":     {exec(`UPDATE users SET suspended_at = NOW() WHERE id = $USER`), "can't write"},
		"the method off":          {exec(`UPDATE repositories SET allow_squash_merge = FALSE WHERE id = $REPO`), "does not allow squash"},
		"the queue off":           {setRule(`merge_queue = FALSE`), "turned off"},
		"a read-only repository":  {exec(`UPDATE repositories SET is_archived = TRUE WHERE id = $REPO`), "read-only"},
		"a deleted base": {func(t *testing.T, f *queueFixture, _ signedInUser) {
			if err := f.git.Storer.RemoveReference(plumbing.NewBranchReferenceName("main")); err != nil {
				t.Fatal(err)
			}
		}, "the base branch was deleted"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newQueueFixture(t)
			writer := seedSignedInUser(t, f.db)
			testutil.Exec(t, f.db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'writer')`, f.id, writer.id)
			if n := f.single(t, "one"); n != 4 {
				t.Fatalf("number = %d", n)
			}
			f.commit(t, "main", "later.txt", "later\n")
			if err := f.tryAdd(t, writer, 4, "squash"); err != nil {
				t.Fatal(err)
			}
			c.do(t, f, writer)
			f.look(t)
			if got := f.left(t, 4); !strings.Contains(got, c.want) {
				t.Errorf("reason = %q, want %q", got, c.want)
			}
			if f.entry(t, 4) != nil || f.hasQueueRef(4) {
				t.Error("something of the entry is left")
			}
		})
	}
}

func TestMergeQueue_AMergePastItLeavesQuietly(t *testing.T) {
	f := newQueueFixture(t)
	testutil.Exec(t, f.db, `UPDATE branch_protections SET allow_admin_bypass = TRUE WHERE repo_id = $1`, f.id)
	one, two := f.single(t, "one"), f.single(t, "two")
	f.commit(t, "main", "later.txt", "later\n")
	f.add(t, one, "squash")
	f.add(t, two, "squash")
	if code, body := f.patch(one, `{"state":"merged","merge_strategy":"squash"}`); code != http.StatusOK {
		t.Fatal(code, body)
	}
	f.look(t)
	if got := f.left(t, one); got != "(still there)" {
		t.Errorf("told of leaving: %q", got)
	}
	if e := f.entry(t, two); e == nil || e.BaseSHA != f.main(t) {
		t.Errorf("the second = %+v, want it on the new main", e)
	}
}

func TestMergeQueue_RefusesToAdd(t *testing.T) {
	f := newQueueFixture(t)
	one := f.single(t, "one")
	f.commit(t, "main", "later.txt", "later\n")
	reader := seedSignedInUser(t, f.db)
	for name, c := range map[string]struct {
		by       signedInUser
		number   int
		strategy string
		want     string
	}{
		"a reader":                {reader, one, "squash", "forbidden"},
		"a fast-forward":          {f.owner, one, "ff", "can't fast-forward"},
		"a check that didn't run": {f.owner, 1, "squash", "status checks"},
	} {
		if err := f.tryAdd(t, c.by, c.number, c.strategy); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	testutil.Exec(t, f.db, `UPDATE branch_protections SET allow_admin_bypass = TRUE, require_review_count = 1 WHERE repo_id = $1`, f.id)
	if err := f.tryAdd(t, f.owner, one, "squash"); err == nil || !strings.Contains(err.Error(), "insufficient reviews") {
		t.Errorf("an administrator went past the rule: %v", err)
	}
	testutil.Exec(t, f.db, `UPDATE branch_protections SET require_review_count = 0 WHERE repo_id = $1`, f.id)

	f.add(t, one, "squash")
	if err := f.tryAdd(t, f.owner, one, "squash"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("twice: %v", err)
	}
	f.status(t, "a")
	f.status(t, "b")
	f.add(t, 1, "squash")
	if err := f.tryAdd(t, f.owner, 2, "squash"); err == nil || !strings.Contains(err.Error(), "#1, below this one") {
		t.Errorf("a member on a queued one: %v", err)
	}
}

func TestMergeQueue_ARecoveredStopLandsOnce(t *testing.T) {
	for _, moved := range []bool{false, true} {
		t.Run(fmt.Sprintf("moved=%t", moved), func(t *testing.T) {
			f := newQueueFixture(t)
			for _, b := range []string{"a", "b"} {
				f.status(t, b)
			}
			f.commit(t, "main", "later.txt", "later\n")
			f.add(t, 2, "squash")
			e := f.entry(t, 2)
			testutil.Exec(t, f.db, `UPDATE merge_queue_entries SET state = 'landing' WHERE id = $1`, e.ID)
			if moved {
				ref := plumbing.NewHashReference(plumbing.NewBranchReferenceName("main"), plumbing.NewHash(e.CommitSHA))
				if err := f.git.Storer.SetReference(ref); err != nil {
					t.Fatal(err)
				}
				// The stop came after the first member was done.
				testutil.Exec(t, f.db, `UPDATE pull_requests SET state = 'merged', merged_at = NOW() WHERE repo_id = $1 AND number = 1`, f.id)
			}
			f.look(t)
			if moved {
				f.wantMerged(t, e.CommitSHA, 2)
				return
			}
			if f.pull(t, 2).State != model.PRStateOpen {
				t.Fatal("merged before the check passed")
			}
			f.report(t, e.CommitSHA, "success")
			f.wantMerged(t, e.CommitSHA, 1, 2)
		})
	}
}

func TestMergeQueue_TwoWorkersLandEachEntryOnce(t *testing.T) {
	f := newQueueFixture(t)
	other := service.New(store.New(f.db), &config.Config{Git: config.GitConfig{ReposRoot: f.root}})
	var numbers []int
	for i := range 4 {
		numbers = append(numbers, f.single(t, fmt.Sprintf("s%d", i)))
	}
	f.commit(t, "main", "later.txt", "later\n")
	before := f.main(t)
	for _, n := range numbers {
		f.add(t, n, "squash")
	}
	for range 4 {
		for _, n := range f.line(t) {
			if e := f.entry(t, n); e.CommitSHA != "" {
				testutil.Exec(t, f.db, `INSERT INTO commit_statuses (repo_id, sha, context, state, creator_id) VALUES ($1, $2, 'ci', 'success', $3) ON CONFLICT DO NOTHING`, f.id, e.CommitSHA, f.owner.id)
			}
		}
		var wg sync.WaitGroup
		for _, svc := range []*service.Services{f.svc, other, f.svc, other} {
			wg.Go(func() { svc.MergeQueue.Wake(f.id) })
		}
		wg.Wait()
		testutil.WaitForBackground(t)
	}
	f.wantMerged(t, f.main(t), numbers...)
	if got := len(f.log(t, before, "main")); got != len(numbers) {
		t.Errorf("main has %d new commits, want %d", got, len(numbers))
	}
}

func TestMergeQueue_RemoveAndDelete(t *testing.T) {
	f := newQueueFixture(t)
	f.status(t, "a")
	f.status(t, "b")
	one := f.single(t, "one")
	f.commit(t, "main", "later.txt", "later\n")
	f.add(t, one, "squash")
	actor := service.CloseActor{UserID: f.owner.id, Username: f.owner.name}
	reader := seedSignedInUser(t, f.db)
	if err := f.svc.MergeQueue.Remove(t.Context(), f.repo(t), f.pull(t, one), service.CloseActor{UserID: reader.id}); !errors.Is(err, service.ErrForbidden) {
		t.Errorf("a reader removes: %v", err)
	}
	if err := f.svc.MergeQueue.Remove(t.Context(), f.repo(t), f.pull(t, one), actor); err != nil {
		t.Fatal(err)
	}
	if f.entry(t, one) != nil || f.hasQueueRef(one) || f.left(t, one) != "" {
		t.Errorf("after the removal: %v, %q", f.entry(t, one), f.left(t, one))
	}
	var told int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND type = 'merge_queue_left'`, f.owner.id).Scan(&told); err != nil || told != 0 {
		t.Errorf("notifications = %d, %v", told, err)
	}

	f.add(t, 2, "squash")
	if _, err := f.svc.Deletion.Delete(context.Background(), f.repo(t), actor, model.ThreadKindPull, 1); err != nil {
		t.Fatal(err)
	}
	testutil.WaitForBackground(t)
	if f.entry(t, 2) != nil || f.hasQueueRef(2) || f.left(t, 2) != "#1 was deleted" {
		t.Errorf("after the deletion: %v, %q", f.entry(t, 2), f.left(t, 2))
	}
}

func TestMergeQueue_AutoMergeJoinsOnce(t *testing.T) {
	f := newQueueFixture(t)
	one := f.single(t, "one")
	f.commit(t, "one", "more.txt", "more\n")
	f.commit(t, "main", "later.txt", "later\n")
	if code, body := f.patch(one, `{"auto_merge":"enable","auto_merge_strategy":"ff"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("arming a fast-forward = %d %s", code, body)
	}
	if code, body := f.patch(one, `{"auto_merge":"enable","auto_merge_strategy":"squash"}`); code != http.StatusOK {
		t.Fatal(code, body)
	}
	f.status(t, "one")
	f.look(t)
	e := f.entry(t, one)
	if e == nil || !e.Auto || f.pull(t, one).AutoMergeEnabled {
		t.Fatalf("entry = %+v, armed = %t", e, f.pull(t, one).AutoMergeEnabled)
	}
	f.report(t, e.CommitSHA, "failure")
	if f.entry(t, one) != nil {
		t.Fatal("still queued")
	}
	f.status(t, "one")
	f.look(t)
	if f.entry(t, one) != nil || f.pull(t, one).State != model.PRStateOpen {
		t.Error("it joined again by itself")
	}
}

func TestMergeQueue_AutoMergeAddsOnlyAHeadThatIsABranch(t *testing.T) {
	f := newQueueFixture(t)
	one := f.single(t, "one")
	testutil.Exec(t, f.db, `UPDATE pull_requests SET head_branch = $4, auto_merge_enabled = TRUE, auto_merge_strategy = 'squash', auto_merge_by = $1 WHERE repo_id = $2 AND number = $3`,
		f.owner.id, f.id, one, branchHash(t, f.git, "one").String())
	f.status(t, "one")
	testutil.WaitForBackground(t)
	f.look(t)
	if pr := f.pull(t, one); pr.AutoMergeEnabled || pr.State != model.PRStateOpen || f.entry(t, one) != nil {
		t.Errorf("pull request = %+v, entry = %+v", pr, f.entry(t, one))
	}
}

func TestMergeQueue_AnArmedFastForwardIsDisarmed(t *testing.T) {
	f := newQueueFixture(t)
	one := f.single(t, "one")
	testutil.Exec(t, f.db, `UPDATE pull_requests SET auto_merge_enabled = TRUE, auto_merge_strategy = 'ff', auto_merge_by = $1 WHERE repo_id = $2 AND number = $3`, f.owner.id, f.id, one)
	f.status(t, "one")
	f.look(t)
	if pr := f.pull(t, one); pr.AutoMergeEnabled || pr.State != model.PRStateOpen || f.entry(t, one) != nil {
		t.Fatalf("pull request = %+v", pr)
	}
	if !slices.Contains(f.events(t, one), model.PullEventAutoMergeDisabled) {
		t.Error("nothing in its Activity says so")
	}
	var told int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND type = $2`, f.owner.id, model.NotifAutoMergeDisabled).Scan(&told); err != nil || told != 1 {
		t.Errorf("notifications = %d, %v; want 1", told, err)
	}
}
