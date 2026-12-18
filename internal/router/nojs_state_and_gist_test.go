package router_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// With JavaScript off, Close and Reopen submit the composer to the state endpoint, which answers with the issue page at
// the new timeline event.
func TestIssueState_PlainFormPostLandsOnTheEvent(t *testing.T) {
	e := newMetaEnv(t)
	api := "/api/repos/" + e.owner.name + "/" + e.repoName
	state := api + "/issues/1/state"
	lastEvent := func() (id int64, reason string) {
		var r *string
		if err := e.db.QueryRow(`SELECT id, reason FROM issue_events WHERE issue_id = $1 ORDER BY id DESC LIMIT 1`, e.issueID).Scan(&id, &r); err != nil {
			t.Fatal(err)
		}
		if r != nil {
			reason = *r
		}
		return id, reason
	}

	page := e.pagesBody(t, "/issues/1", e.writer.token)
	noscript := regexp.MustCompile(`(?s)<noscript>.*?</noscript>`).FindAllString(page, -1)
	closeControls := ""
	for _, n := range noscript {
		if strings.Contains(n, `formaction="`+state+`"`) {
			closeControls = n
		}
	}
	for _, want := range []string{`name="reason"`, `value="completed"`, `value="not_planned"`, `name="state"`, `value="closed"`} {
		if !strings.Contains(closeControls, want) {
			t.Errorf("the no-JavaScript close controls lack %s: %q", want, closeControls)
		}
	}

	rr := e.do(t, metaReq{method: http.MethodPost, target: state, token: e.writer.token, form: url.Values{"state": {"closed"}, "reason": {"not_planned"}, "body": {""}}})
	wantStatus(t, rr, http.StatusSeeOther)
	id, reason := lastEvent()
	if reason != "not_planned" {
		t.Errorf("close reason = %q, want not_planned", reason)
	}
	if loc := rr.Header().Get("Location"); loc != e.pagePath("/issues/1#event-%d", id) {
		t.Errorf("close redirects to %q", loc)
	}
	page = e.pagesBody(t, "/issues/1", e.writer.token)
	if !strings.Contains(page, fmt.Sprintf(`id="event-%d"`, id)) {
		t.Error("the issue page has no anchor for the close event")
	}
	if !regexp.MustCompile(`(?s)<noscript>\s*<button[^>]*formaction="` + regexp.QuoteMeta(state) + `"[^>]*value="open"`).MatchString(page) {
		t.Error("a closed issue has no no-JavaScript Reopen")
	}

	rr = e.do(t, metaReq{method: http.MethodPost, target: state, token: e.writer.token, form: url.Values{"state": {"open"}}})
	wantStatus(t, rr, http.StatusSeeOther)
	id, _ = lastEvent()
	if loc := rr.Header().Get("Location"); loc != e.pagePath("/issues/1#event-%d", id) {
		t.Errorf("reopen redirects to %q", loc)
	}

	rr = e.do(t, metaReq{method: http.MethodPost, target: state, token: e.outsider.token, form: url.Values{"state": {"closed"}}})
	if rr.Code != http.StatusForbidden && rr.Code != http.StatusNotFound {
		t.Errorf("an outsider closed the issue: %d", rr.Code)
	}
	rr = e.do(t, metaReq{method: http.MethodPost, target: state, token: e.writer.token, form: url.Values{"state": {"closed"}, "reason": {"bogus"}}})
	wantStatus(t, rr, http.StatusBadRequest)
}

func TestGistComment_PlainFormPostLandsOnTheNewComment(t *testing.T) {
	e := newMetaEnv(t)
	rr := e.do(t, metaReq{method: http.MethodPost, target: "/api/gists", token: e.writer.token,
		json: `{"description":"nojs","public":true,"files":[{"filename":"a.txt","content":"hi\n"}]}`})
	if rr.Code != http.StatusCreated && rr.Code != http.StatusOK {
		t.Fatalf("create gist: %d %s", rr.Code, rr.Body)
	}
	var g struct{ ID string }
	if err := json.Unmarshal(rr.Body.Bytes(), &g); err != nil || g.ID == "" {
		t.Fatalf("gist id: %v %s", err, rr.Body)
	}
	endpoint := "/api/gists/" + g.ID + "/comments"

	page := e.do(t, metaReq{method: http.MethodGet, target: "/gists/" + g.ID, token: e.writer.token}).Body.String()
	composer := regexp.MustCompile(`<form[^>]*action="` + regexp.QuoteMeta(endpoint) + `"[^>]*>`).FindString(page)
	if !strings.Contains(composer, `method="post"`) {
		t.Errorf("the gist composer is not a plain form posting to its endpoint: %q", composer)
	}

	rr = e.do(t, metaReq{method: http.MethodPost, target: endpoint, token: e.writer.token, form: url.Values{"body": {"plain gist comment"}}})
	wantStatus(t, rr, http.StatusSeeOther)
	var id int64
	if err := e.db.QueryRow(`SELECT MAX(id) FROM gist_comments`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if loc := rr.Header().Get("Location"); loc != fmt.Sprintf("/gists/%s#comment-%d", g.ID, id) {
		t.Errorf("gist form post redirects to %q", loc)
	}
	if page := e.do(t, metaReq{method: http.MethodGet, target: "/gists/" + g.ID, token: e.writer.token}).Body.String(); !strings.Contains(page, fmt.Sprintf(`id="comment-%d"`, id)) {
		t.Error("the gist page has no anchor for the new comment")
	}

	hx := e.do(t, metaReq{method: http.MethodPost, target: endpoint, token: e.writer.token, htmx: true, form: url.Values{"body": {"htmx **gist**"}}})
	wantStatus(t, hx, http.StatusOK)
	bodyHas(t, hx, "<strong>gist</strong>")
}
