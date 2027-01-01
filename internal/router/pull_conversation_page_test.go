package router_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e metaEnv) lineComment(t *testing.T, pullNumber int, token, body string) model.PullLineComment {
	t.Helper()
	rr := e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/line_comments", pullNumber), token: token, json: body})
	wantStatus(t, rr, http.StatusCreated)
	var c model.PullLineComment
	if err := json.Unmarshal(rr.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestConversationPage_CountsMatchOnEveryTab(t *testing.T) {
	testutil.Parallel(t)
	e := newGitMetaEnv(t)
	for _, each := range []int{0, 1, 30} {
		pullID, n := e.seedPull(t, fmt.Sprintf("with %d", each), "open")
		for i := range each {
			id := e.seedPullComment(t, pullID, e.outsider.id, "a question")
			e.replyID(t, n, id, e.owner.token, "an answer")
			c := e.lineComment(t, n, e.outsider.token, fmt.Sprintf(`{"path":"a.go","line":%d,"body":"on code"}`, i+1))
			if i%2 == 0 {
				wantStatus(t, e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/review_threads/%d/resolve", n, c.ThreadID), token: e.owner.token}), http.StatusOK)
			}
		}
		e.lineComment(t, n, e.writer.token, `{"path":"a.go","line":99,"body":"HELDBACK","pending":true}`)
		testutil.Exec(t, e.db, `UPDATE pull_requests SET state = 'merged' WHERE id = $1 AND $2`, pullID, each == 1)

		want := fmt.Sprint(2 * each)
		for _, tab := range []string{"", "/conversation", "/commits", "/checks", "/files"} {
			page := e.pagesBody(t, fmt.Sprintf("/pulls/%d%s", n, tab), e.owner.token)
			if got := tabCount(page, "Conversation"); got != want {
				t.Errorf("%d of each kind, tab %q: count = %q, want %s", each, tab, got, want)
			}
			if strings.Contains(page, "HELDBACK") {
				t.Errorf("tab %q shows another person's pending comment", tab)
			}
		}
		page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), "")
		if got := strings.Count(page, "data-conv "); got != 2*each {
			t.Errorf("a signed-out reader sees %d cards, want %d", got, 2*each)
		}
	}
}

func TestConversationPage_ThreadEndpointsAnswerWithTheCard(t *testing.T) {
	e := newGitMetaEnv(t)
	_, n := e.seedPull(t, "change", "open")
	c := e.lineComment(t, n, e.outsider.token, `{"path":"a.go","line":3,"body":"why?"}`)
	card := fmt.Sprintf(`<li id="thread-%d" data-conv data-kind="code"`, c.ThreadID)
	send := func(method, path, token string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		rr := e.do(t, metaReq{method: method, target: e.path("/pulls/%d", n) + path + "?view=conversation", token: token, htmx: true, form: form})
		wantStatus(t, rr, http.StatusOK)
		return rr
	}
	check := func(what string, rr *httptest.ResponseRecorder, toast string, parts ...string) {
		t.Helper()
		if !strings.Contains(rr.Header().Get("HX-Trigger"), toast) {
			t.Errorf("%s: HX-Trigger = %q, want %q", what, rr.Header().Get("HX-Trigger"), toast)
		}
		for _, p := range append(parts, card) {
			if !strings.Contains(rr.Body.String(), p) {
				t.Errorf("%s: the answer lacks %q", what, p)
			}
		}
	}
	thread := url.Values{"thread_id": {fmt.Sprint(c.ThreadID)}, "body": {"because"}}
	check("reply", send("POST", "/line_comments", e.owner.token, thread), "Reply posted", "<details open", "because")
	resolve := fmt.Sprintf("/review_threads/%d/", c.ThreadID)
	folded := send("POST", resolve+"resolve", e.owner.token, nil)
	check("resolve", folded, "Moved to Resolved", "data-resolved", "Resolved by "+e.owner.name)
	if strings.Contains(folded.Body.String(), "<details open") {
		t.Error("a resolved card stays open")
	}
	check("unresolve", send("POST", resolve+"unresolve", e.owner.token, nil), "Moved to Unresolved", "<details open", "Reopened")
	check("edit", send("PATCH", fmt.Sprintf("/line_comments/%d", c.ID), e.outsider.token, url.Values{"body": {"why **so**?"}}), "Comment saved", "<strong>so</strong>")
	thread.Set("resolve", "true")
	check("reply and resolve", send("POST", "/line_comments", e.owner.token, thread), "Moved to Resolved", "data-resolved")

	lone := e.lineComment(t, n, e.outsider.token, `{"path":"a.go","line":4,"body":"alone"}`)
	e.lineComment(t, n, e.writer.token, fmt.Sprintf(`{"thread_id":%d,"body":"held","pending":true}`, lone.ThreadID))
	rr := send("DELETE", fmt.Sprintf("/line_comments/%d", lone.ID), e.writer.token, nil)
	if rr.Body.Len() != 0 || !strings.Contains(rr.Header().Get("HX-Trigger"), "Comment deleted") {
		t.Errorf("deleting the last published comment answered %q", rr.Body)
	}
}
