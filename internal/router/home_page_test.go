package router_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e transferEnv) home(t *testing.T, session string) string {
	t.Helper()
	rr := serve(e.h, browserRequest(http.MethodGet, "/", session, nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET / = %d", rr.Code)
	}
	if strings.Contains(rr.Body.String(), "Refresh to try again") {
		t.Error("part of the page failed to load")
	}
	return rr.Body.String()
}

func (e transferEnv) newRepo(t *testing.T, owner transferAccount, private bool) *model.Repository {
	t.Helper()
	repo, err := e.svc.Repo.Create(context.Background(), owner.id, owner.name, "home_"+testutil.UniqueSuffix(t), "", private, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func (e transferEnv) push(t *testing.T, repo *model.Repository, by transferAccount, branch string) {
	t.Helper()
	ctx := context.Background()
	if branch != repo.DefaultBranch {
		if _, err := e.svc.Code.CommitFileOnNewBranch(ctx, service.FullViewOf(repo.OwnerName, repo.Name), repo.DefaultBranch, branch, "f.txt", []byte("x"), service.GitAuthor{Name: "a", Email: "a@example.test"}, "add f"); err != nil {
			t.Fatal(err)
		}
	}
	e.svc.Event.RecordPush(ctx, by.id, by.name, &repo.ID, repo.Name, repo.OwnerName, model.PushSummary{Branch: branch, CommitTotal: 1})
}

func TestPageHome_ListsOnlyPushedBranchesThatStillNeedAPullRequest(t *testing.T) {
	e := newTransferEnv(t)
	me, other := e.account(t), e.account(t)
	repo := e.newRepo(t, me, false)
	add := func(repo *model.Repository, branch string) string {
		e.push(t, repo, me, branch)
		return "/pulls/new?base=main&amp;head=" + strings.ReplaceAll(branch, "/", "%2F")
	}

	open := add(repo, "feat/open")
	proposed := add(repo, "proposed")
	testutil.Exec(t, e.db, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		VALUES ($1, 1, $2, 'p', 'closed', 'proposed', 'main')`, repo.ID, me.id)
	deleted := add(repo, "deleted")
	if _, err := e.svc.Code.DeleteBranch(context.Background(), service.FullViewOf(repo.OwnerName, repo.Name), "deleted"); err != nil {
		t.Fatal(err)
	}
	onDefault := add(repo, repo.DefaultBranch)
	hidden := e.newRepo(t, other, true)
	add(hidden, "secret")
	archived := e.newRepo(t, me, false)
	add(archived, "archived")
	testutil.Exec(t, e.db, `UPDATE repositories SET is_archived = true WHERE id = $1`, archived.ID)
	e.push(t, repo, other, "theirs")

	body := e.home(t, me.session)
	if !strings.Contains(body, "/"+repo.OwnerName+"/"+repo.Name+open) || !strings.Contains(body, "1 commit ahead of main") {
		t.Error("the pushed branch is not offered")
	}
	for name, link := range map[string]string{
		"has a pull request": proposed, "was deleted": deleted, "is the default": onDefault,
		"is in an unreadable repository": "head=secret", "is in an archived repository": "head=archived", "someone else pushed": "head=theirs",
	} {
		if strings.Contains(body, link) {
			t.Errorf("offers a branch that %s", name)
		}
	}
}

func TestPageHome_OffersNoPullRequestToSomeoneWhoMayNotOpenOne(t *testing.T) {
	e := newTransferEnv(t)
	me, owner := e.account(t), e.account(t)
	banned, writersOnly, open := e.newRepo(t, owner, false), e.newRepo(t, owner, false), e.newRepo(t, owner, false)
	for _, repo := range []*model.Repository{banned, writersOnly, open} {
		e.push(t, repo, me, "feat")
	}
	// Without a repository of their own the page shows the first steps instead.
	e.newRepo(t, me, false)
	offers := func(repo *model.Repository) bool {
		return strings.Contains(e.home(t, me.session), "/"+repo.OwnerName+"/"+repo.Name+"/pulls/new?base=main&amp;head=feat")
	}
	if !offers(banned) || !offers(writersOnly) || !offers(open) {
		t.Fatal("a pushed branch is not offered before anything is refused")
	}
	testutil.Exec(t, e.db, `INSERT INTO repo_bans (repo_id, user_id) VALUES ($1, $2)`, banned.ID, me.id)
	testutil.Exec(t, e.db, `INSERT INTO repo_contribution_levels (repo_id, pull_requests) VALUES ($1, 'writers')`, writersOnly.ID)
	if offers(banned) || offers(writersOnly) {
		t.Error("offers a pull request that would be refused")
	}
	if !offers(open) {
		t.Error("the open repository's branch is no longer offered")
	}
}

func TestPageHome_WorkTabsCountWhatIsYours(t *testing.T) {
	e := newTransferEnv(t)
	me, other := e.account(t), e.account(t)
	repo := e.newRepo(t, other, false)
	var pullID, issueID int64
	if err := e.db.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		VALUES ($1, 1, $2, 'mine to land', 'open', 'f', 'main') RETURNING id`, repo.ID, me.id).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state, submitted_at)
		VALUES ($1, $2, $3, $4, 'changes_requested', now())`, pullID, repo.ID, other.id, other.name)
	if err := e.db.QueryRow(`WITH m AS (INSERT INTO milestones (repo_id, number, title, due_date) VALUES ($1, 1, 'v1', now()) RETURNING id)
		INSERT INTO issues (repo_id, number, author_id, title, milestone_id) SELECT $1, 2, $2, 'due now', id FROM m RETURNING id`, repo.ID, other.id).Scan(&issueID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `INSERT INTO issue_assignees (issue_id, user_id) VALUES ($1, $2)`, issueID, me.id)

	body := e.home(t, me.session)
	for _, want := range []string{"mine to land", "1 needs changes", ">Changes requested</span>", "due now", "1 due this week", ">Due today</span>", "all clear"} {
		if !strings.Contains(body, want) {
			t.Errorf("Overview lacks %q", want)
		}
	}
	if strings.Contains(body, "Get started") {
		t.Error("someone with open work is not a new account")
	}
	if fresh := e.home(t, e.account(t).session); !strings.Contains(fresh, "Get started") || strings.Contains(fresh, `role="tablist"`) {
		t.Error("a new account should get the first steps in place of empty tabs")
	}
}

func TestPageHome_SignedOutListsPublicRepositoriesOnly(t *testing.T) {
	e := newTransferEnv(t)
	owner := e.account(t)
	public, private := e.newRepo(t, owner, false), e.newRepo(t, owner, true)
	body := e.home(t, "")
	if !strings.Contains(body, "/"+owner.name+"/"+public.Name) || strings.Contains(body, private.Name) {
		t.Error("the signed-out home should list the public repository and not the private one")
	}
}
