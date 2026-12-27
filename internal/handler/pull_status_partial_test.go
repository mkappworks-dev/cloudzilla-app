package handler_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestLineThreads_EveryChangeRefreshesTheBlockedHeader(t *testing.T) {
	const blocked = "1 unresolved conversation"
	for _, tab := range []string{"", "?view=conversation"} {
		t.Run("tab"+tab, func(t *testing.T) {
			db := testutil.OpenTestDB(t)
			f := newBoxFixture(t, db)
			testutil.Exec(t, db, `DELETE FROM pull_reviews WHERE id = $1`, f.reviewID)
			testutil.Exec(t, db, `INSERT INTO branch_protections (repo_id, pattern, require_resolved_threads) VALUES ($1, 'main', true)`, f.id)
			c := postComment(t, f.app, f.seededRepo, f.owner.token, `{"path":"a.txt","line":1,"body":"nit"}`, http.StatusCreated)
			api := "/api/v1/repos" + f.path + "/pulls/1"
			thread := api + "/review_threads/" + strconv.FormatInt(c.ThreadID, 10)

			header := func(rr *httptest.ResponseRecorder) string {
				t.Helper()
				_, status, ok := strings.Cut(rr.Body.String(), `<hx-partial hx-target="#pull-status"`)
				if rr.Code != http.StatusOK || !ok {
					t.Fatalf("want 200 with the header status, got %d %s", rr.Code, rr.Body.String())
				}
				status, _, _ = strings.Cut(status, "</hx-partial>")
				return status
			}
			if got := header(postHTMXForm(f.app, thread+"/resolve"+tab, f.owner.token, nil)); strings.Contains(got, "Blocked") {
				t.Errorf("resolved: header still says blocked: %s", got)
			}
			if got := header(postHTMXForm(f.app, thread+"/unresolve"+tab, f.owner.token, nil)); !strings.Contains(got, blocked) {
				t.Errorf("reopened: header lacks %q: %s", blocked, got)
			}

			added := postHTMXForm(f.app, api+"/line_comments"+tab, f.owner.token, url.Values{"path": {"a.txt"}, "diff_side": {"right"}, "line": {"1"}, "body": {"another"}})
			if got := header(added); !strings.Contains(got, "2 unresolved conversations") {
				t.Errorf("added: header lacks the second conversation: %s", got)
			}
			testutil.Exec(t, db, `DELETE FROM pull_review_threads WHERE pull_id = (SELECT pull_id FROM pull_review_threads WHERE id = $1) AND id <> $1`, c.ThreadID)

			pending := postHTMXForm(f.app, api+"/line_comments"+tab, f.owner.token, url.Values{"thread_id": {strconv.FormatInt(c.ThreadID, 10)}, "body": {"later"}, "pending": {"true"}})
			if pending.Code != http.StatusOK || strings.Contains(pending.Body.String(), `hx-target="#pull-status"`) {
				t.Errorf("pending reply: want 200 without the header status, got %d %s", pending.Code, pending.Body.String())
			}
			testutil.Exec(t, db, `DELETE FROM pull_line_comments WHERE pending_review_id IS NOT NULL AND thread_id = $1`, c.ThreadID)

			req := httptest.NewRequest(http.MethodDelete, api+"/line_comments/"+strconv.FormatInt(c.ID, 10)+tab, nil)
			req.Header.Set("HX-Request", "true")
			req.Header.Set("Authorization", "Bearer "+f.owner.token)
			rr := httptest.NewRecorder()
			f.app.ServeHTTP(rr, req)
			if got := header(rr); strings.Contains(got, "Blocked") {
				t.Errorf("deleted: header still says blocked: %s", got)
			}
			if got := rr.Header().Get("HX-Reswap"); got != "delete" {
				t.Errorf("HX-Reswap = %q; want delete, or the thread stays on the page", got)
			}
		})
	}
}
