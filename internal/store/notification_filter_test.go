package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestNotificationStore_RepoAndTextFilters(t *testing.T) {
	ns, userID, actorID, repoID, owner, repo := seedNotifDeps(t)
	secondSuffix := "second_" + testutil.UniqueSuffix(t)
	secondRepo := testutil.SeedRepo(t, testutil.OpenTestDB(t), userID, owner, secondSuffix)
	secondName := "testrepo_" + secondSuffix
	ctx := context.Background()

	mk := func(repoID int64, repoName, title, actor string, number int64) int64 {
		n := makeNotif(userID, actorID, repoID, owner, repoName)
		n.SubjectKind, n.SubjectID, n.SubjectTitle, n.ActorName = model.ThreadKindIssue, number, title, actor
		if err := ns.Create(ctx, n); err != nil {
			t.Fatalf("Create: %v", err)
		}
		return n.ID
	}
	crash := mk(repoID, repo, "Fix 100% crash on push", "daisy", 1)
	login := mk(repoID, repo, "Login page", "yumi", 2)
	other := mk(secondRepo, secondName, "Fix crash elsewhere", "daisy", 3)

	ids := func(f store.NotifFilter) []int64 {
		t.Helper()
		got, err := ns.ThreadHeadIDs(ctx, userID, f)
		if err != nil {
			t.Fatal(err)
		}
		slices.Sort(got)
		return got
	}
	both := func(a ...int64) []int64 { slices.Sort(a); return a }

	if got := ids(store.NotifFilter{Repo: owner + "/" + repo}); !slices.Equal(got, both(crash, login)) {
		t.Errorf("repo filter = %v, want the two in %s/%s", got, owner, repo)
	}
	if got := ids(store.NotifFilter{Repo: "NOPE/none"}); len(got) != 0 {
		t.Errorf("a repository with nothing = %v", got)
	}
	if got := ids(store.NotifFilter{Text: "CRASH"}); !slices.Equal(got, both(crash, other)) {
		t.Errorf("text is a case-insensitive substring of the subject: got %v", got)
	}
	if got := ids(store.NotifFilter{Text: "100%"}); !slices.Equal(got, both(crash)) {
		t.Errorf("a percent sign is literal: got %v", got)
	}
	if got := ids(store.NotifFilter{Text: "yumi"}); !slices.Equal(got, both(login)) {
		t.Errorf("text also matches the actor: got %v", got)
	}
	if got := ids(store.NotifFilter{Text: "crash", Repo: owner + "/" + repo}); !slices.Equal(got, both(crash)) {
		t.Errorf("text and repo together: got %v", got)
	}
	if n, _ := ns.CountThreads(ctx, userID, store.NotifFilter{Text: "crash"}); n != 2 {
		t.Errorf("CountThreads follows the filter: %d", n)
	}
	repos, err := ns.Repos(ctx, userID, 10)
	if err != nil || !slices.Contains(repos, owner+"/"+repo) || !slices.Contains(repos, owner+"/"+secondName) {
		t.Errorf("Repos = %v, %v; want the repositories the user has notifications from", repos, err)
	}
}
