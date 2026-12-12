package router_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e metaEnv) listPath(segment string) string {
	return "/" + e.owner.name + "/" + e.repoName + "/" + segment
}

func (e metaEnv) bulkPost(t *testing.T, segment, token string, form url.Values, htmx bool) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, metaReq{method: "POST", target: e.listPath(segment + "/bulk"), token: token, form: form, htmx: htmx})
}

func (e metaEnv) otherRepoIssue(t *testing.T) int64 {
	t.Helper()
	repoID := testutil.SeedRepo(t, e.db, e.owner.id, e.owner.name, "bulk"+testutil.UniqueSuffix(t))
	var id int64
	if err := e.db.QueryRow(`INSERT INTO issues (repo_id, number, author_id, title) VALUES ($1, 1, $2, 'elsewhere') RETURNING id`, repoID, e.owner.id).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (e metaEnv) stateOf(t *testing.T, table string, id int64) string {
	t.Helper()
	var s string
	if err := e.db.QueryRow(`SELECT state FROM `+table+` WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestBulkIssues_AuthCSRFAndReaders(t *testing.T) {
	e := newMetaEnv(t)
	form := url.Values{"action": {"close"}, "ids": {strconv.FormatInt(e.issueID, 10)}}

	if rr := e.bulkPost(t, "issues", "", form, true); rr.Code == http.StatusOK || rr.Code >= 500 {
		t.Errorf("signed out: got %d, want a refusal", rr.Code)
	}
	noCSRF := httptest.NewRequest(http.MethodPost, e.listPath("issues/bulk"), strings.NewReader(form.Encode()))
	noCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	noCSRF.AddCookie(&http.Cookie{Name: "cz_token", Value: e.writer.token})
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, noCSRF)
	if rr.Code != http.StatusForbidden {
		t.Errorf("missing CSRF token: got %d, want 403", rr.Code)
	}

	testutil.Exec(t, e.db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'reader')`, e.repoID, e.outsider.id)
	wantStatus(t, e.bulkPost(t, "issues", e.outsider.token, form, true), http.StatusForbidden)
	if got := e.stateOf(t, "issues", e.issueID); got != "open" {
		t.Fatalf("a refused request changed the issue: %s", got)
	}
}

func TestBulkIssues_WriterClosesAndSkipsForeignIDs(t *testing.T) {
	e := newMetaEnv(t)
	foreign := e.otherRepoIssue(t)
	form := url.Values{"action": {"close"}, "return": {e.listPath("issues") + "?q=is%3Aopen"}, "ids": {strconv.FormatInt(e.issueID, 10), strconv.FormatInt(foreign, 10)}}

	rr := e.bulkPost(t, "issues", e.writer.token, form, true)
	wantStatus(t, rr, http.StatusOK)
	if !strings.Contains(rr.Header().Get("HX-Trigger"), "1 updated, 1 skipped") {
		t.Errorf("HX-Trigger = %q, want the result toast", rr.Header().Get("HX-Trigger"))
	}
	bodyHas(t, rr, `id="bulk-view"`)
	if got := e.stateOf(t, "issues", e.issueID); got != "closed" {
		t.Errorf("issue state = %s, want closed", got)
	}
	if got := e.stateOf(t, "issues", foreign); got != "open" {
		t.Errorf("an issue of another repository changed: %s", got)
	}

	form.Set("return", "https://evil.example/issues")
	form.Set("action", "reopen")
	rr = e.bulkPost(t, "issues", e.writer.token, form, false)
	wantStatus(t, rr, http.StatusSeeOther)
	if loc := rr.Header().Get("Location"); loc != e.listPath("issues") {
		t.Errorf("redirect = %q, want the bare list", loc)
	}
	if got := e.stateOf(t, "issues", e.issueID); got != "open" {
		t.Errorf("reopen: state = %s", got)
	}

	wantStatus(t, e.bulkPost(t, "issues", e.writer.token, url.Values{"action": {"close"}}, true), http.StatusBadRequest)
	wantStatus(t, e.bulkPost(t, "issues", e.writer.token, url.Values{"action": {"explode"}, "ids": {"1"}}, true), http.StatusBadRequest)
}

func TestBulkPulls_ClosesButNeverMerges(t *testing.T) {
	e := newMetaEnv(t)
	form := url.Values{"action": {"close"}, "ids": {strconv.FormatInt(e.pullID, 10)}}
	wantStatus(t, e.bulkPost(t, "pulls", e.outsider.token, form, true), http.StatusForbidden)

	rr := e.bulkPost(t, "pulls", e.writer.token, form, true)
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, `id="bulk-view"`)
	if got := e.stateOf(t, "pull_requests", e.pullID); got != "closed" {
		t.Errorf("pull state = %s, want closed", got)
	}
	wantStatus(t, e.bulkPost(t, "pulls", e.writer.token, url.Values{"action": {"merge"}, "ids": {strconv.FormatInt(e.pullID, 10)}}, true), http.StatusBadRequest)
}

func TestIssueAndPullLists_CheckboxesOnlyForTriagers(t *testing.T) {
	e := newMetaEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'reader')`, e.repoID, e.outsider.id)
	for _, segment := range []string{"issues", "pulls"} {
		for who, token := range map[string]string{"anonymous": "", "reader": e.outsider.token} {
			rr := e.do(t, metaReq{method: "GET", target: e.listPath(segment), token: token})
			wantStatus(t, rr, http.StatusOK)
			if strings.Contains(rr.Body.String(), `name="ids"`) || strings.Contains(rr.Body.String(), " data-bulk-select>") {
				t.Errorf("%s list shows bulk selection to a %s", segment, who)
			}
		}
		for _, token := range []string{e.writer.token, e.owner.token} {
			rr := e.do(t, metaReq{method: "GET", target: e.listPath(segment), token: token})
			wantStatus(t, rr, http.StatusOK)
			bodyHas(t, rr, `name="ids"`)
			bodyHas(t, rr, `value="`+e.listPath(segment)+`"`)
		}
	}
}
