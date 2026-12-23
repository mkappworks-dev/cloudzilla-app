package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPagePullDetail_ActivityCostsAFixedNumberOfQueries(t *testing.T) {
	db, queries := testutil.OpenCountingTestDB(t)
	f := newBoxFixture(t, db)
	load := func() (string, int64) {
		before := queries.Count()
		rr := requestAPI(f.app, http.MethodGet, f.path+"/pulls/1", f.owner.token)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d", rr.Code)
		}
		return rr.Body.String(), queries.Count() - before
	}
	load()
	_, few := load()
	testutil.Exec(t, db, `INSERT INTO pull_events (pull_id, actor_id, actor_name, event_type)
		SELECT p.id, p.author_id, 'someone', 'described' FROM pull_requests p, generate_series(1, 200)
		WHERE p.id = (SELECT pull_id FROM pull_reviews WHERE id = $1)`, f.reviewID)
	testutil.Exec(t, db, `INSERT INTO comments (repo_id, pull_id, author_id, body)
		SELECT p.repo_id, p.id, p.author_id, 'opening ' || repeat('words ', 40) || 'THE END' FROM pull_requests p, generate_series(1, 50)
		WHERE p.id = (SELECT pull_id FROM pull_reviews WHERE id = $1)`, f.reviewID)
	page, many := load()
	if many != few {
		t.Errorf("%d queries with 200 events and 50 comments, %d without", many, few)
	}
	if got := strings.Count(page, "edited the description"); got != 200 {
		t.Errorf("%d event lines, want 200", got)
	}
	if strings.Contains(page, "THE END") || !strings.Contains(page, "opening words") {
		t.Error("want the opening words of a comment and no more")
	}
}
