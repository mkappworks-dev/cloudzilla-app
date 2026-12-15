package router_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestAccountPulls_RowsShowBranchAndReview(t *testing.T) {
	e := newTransferEnv(t)
	me, reviewer := e.account(t), e.account(t)
	ctx := context.Background()
	repo, err := e.svc.Repo.Create(ctx, me.id, me.name, "rows_"+testutil.UniqueSuffix(t), "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	title := "rows-" + testutil.UniqueSuffix(t)
	var pullID int64
	if err := e.db.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		VALUES ($1, 1, $2, $3, 'open', 'feat/rows', 'main') RETURNING id`, repo.ID, me.id, title).Scan(&pullID); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state, submitted_at)
		VALUES ($1, $2, $3, $4, 'approved', now())`, pullID, repo.ID, reviewer.id, reviewer.name)

	rr := serve(e.h, browserRequest(http.MethodGet, "/pulls?q=author:@me", me.session, nil))
	body := rr.Body.String()
	if rr.Code != http.StatusOK || !strings.Contains(body, title) {
		t.Fatalf("GET /pulls = %d, want the pull request %q listed", rr.Code, title)
	}
	for _, want := range []string{"feat/rows", `aria-label="Review approved"`} {
		if !strings.Contains(body, want) {
			t.Errorf("/pulls row lacks %q", want)
		}
	}
}

func TestAccountPulls_ReadyAndChecksFilters(t *testing.T) {
	e := newTransferEnv(t)
	me := e.account(t)
	ctx := context.Background()
	repo, err := e.svc.Repo.Create(ctx, me.id, me.name, "ci_"+testutil.UniqueSuffix(t), "", false, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatal(err)
	}
	suffix := testutil.UniqueSuffix(t)
	add := func(number int, title string, draft bool, sha, state string) string {
		title += "-" + suffix
		testutil.Exec(t, e.db, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch, is_draft, head_sha)
			VALUES ($1, $2, $3, $4, 'open', 'f', 'main', $5, $6)`, repo.ID, number, me.id, title, draft, sha)
		if state != "" {
			testutil.Exec(t, e.db, `INSERT INTO commit_statuses (repo_id, sha, context, state, creator_id) VALUES ($1, $2, 'ci', $3, $4)`, repo.ID, sha, state, me.id)
		}
		return title
	}
	green := add(1, "green", false, "s1", "success")
	red := add(2, "red", false, "s2", "failure")
	wip := add(3, "wip", true, "s3", "success")

	get := func(q string) string {
		t.Helper()
		rr := serve(e.h, browserRequest(http.MethodGet, "/pulls?q="+q, me.session, nil))
		if rr.Code != http.StatusOK {
			t.Fatalf("GET /pulls?q=%s = %d", q, rr.Code)
		}
		return rr.Body.String()
	}
	has := func(body, title string) bool { return strings.Contains(body, title) }

	if b := get("author:@me+is:ready"); !has(b, green) || !has(b, red) || has(b, wip) {
		t.Errorf("is:ready should list the two non-drafts only")
	}
	if b := get("author:@me+ci:passing"); !has(b, green) || has(b, red) || !has(b, wip) {
		t.Errorf("ci:passing should list the green pull request and the passing draft")
	}
	b := get("author:@me+is:ready+ci:failing")
	if !has(b, red) || has(b, green) || !strings.Contains(b, "Remove filter ci:failing") {
		t.Errorf("ready and failing should list only the red one, with a ci:failing chip")
	}
	if b := get("author:@me+is:saved"); !has(b, green) {
		t.Errorf("is:saved is not an account pull request state and should be ignored, not empty the list")
	}
}
