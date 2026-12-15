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
