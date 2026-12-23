package router_test

import (
	"database/sql"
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

func (e metaEnv) setResolved(t *testing.T, pullNumber int, id int64, token, verb string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/comments/%d/%s", pullNumber, id, verb), token: token})
}

func (e metaEnv) resolvedBy(t *testing.T, id int64) string {
	t.Helper()
	var name string
	var at sql.NullTime
	if err := e.db.QueryRow(`SELECT resolved_by_name, resolved_at FROM comments WHERE id = $1`, id).Scan(&name, &at); err != nil {
		t.Fatal(err)
	}
	if at.Valid != (name != "") {
		t.Errorf("comment %d has resolver %q but resolved_at %v", id, name, at)
	}
	return name
}

func (e metaEnv) newReader(t *testing.T) metaUser {
	t.Helper()
	sfx := testutil.UniqueSuffix(t)
	id, name := testutil.SeedUser(t, e.db, sfx), "testuser_"+sfx
	return metaUser{id: id, name: name, token: makeJWT(t, id, name)}
}

func TestResolveConversation_WhoMay(t *testing.T) {
	e := newGitMetaEnv(t)
	author, commenter := e.newReader(t), e.newReader(t)
	for _, state := range []string{"open", "merged"} {
		t.Run(state, func(t *testing.T) {
			pullID, n := e.seedPull(t, "change", state)
			testutil.Exec(t, e.db, `UPDATE pull_requests SET author_id = $2 WHERE id = $1`, pullID, author.id)
			id := e.seedPullComment(t, pullID, commenter.id, "a question")

			wantStatus(t, e.setResolved(t, n, id, e.outsider.token, "resolve"), http.StatusForbidden)
			if by := e.resolvedBy(t, id); by != "" {
				t.Fatalf("a refused resolve set the resolver to %q", by)
			}
			for role, u := range map[string]metaUser{"commenter": commenter, "pull request author": author, "writer": e.writer} {
				rr := e.setResolved(t, n, id, u.token, "resolve")
				wantStatus(t, rr, http.StatusOK)
				var c model.Comment
				if err := json.Unmarshal(rr.Body.Bytes(), &c); err != nil || c.ResolvedAt == nil || c.ResolvedByName != u.name {
					t.Errorf("%s resolve answered %s (%v)", role, rr.Body, err)
				}
				wantStatus(t, e.setResolved(t, n, id, e.outsider.token, "unresolve"), http.StatusForbidden)
				wantStatus(t, e.setResolved(t, n, id, u.token, "unresolve"), http.StatusOK)
				if by := e.resolvedBy(t, id); by != "" {
					t.Errorf("%s reopened it, but the resolver is still %q", role, by)
				}
			}
		})
	}
}

func TestResolveConversation_WhichComments(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	_, other := e.seedPull(t, "another", "open")
	first := e.seedPullComment(t, pullID, e.owner.id, "the first comment")
	reply := e.replyID(t, n, first, e.outsider.token, "a reply")

	for _, verb := range []string{"resolve", "unresolve"} {
		wantStatus(t, e.setResolved(t, n, reply, e.owner.token, verb), http.StatusUnprocessableEntity)
		wantStatus(t, e.setResolved(t, other, first, e.owner.token, verb), http.StatusNotFound)
		wantStatus(t, e.setResolved(t, n, 1<<40, e.owner.token, verb), http.StatusNotFound)
	}
	if e.resolvedBy(t, first) != "" || e.resolvedBy(t, reply) != "" {
		t.Error("a refused request resolved something")
	}

	wantStatus(t, e.do(t, metaReq{method: "DELETE", target: e.path("/pulls/%d/comments/%d", n, first), token: e.owner.token}), http.StatusNoContent)
	wantStatus(t, e.setResolved(t, n, first, e.owner.token, "resolve"), http.StatusOK)

	e.review(t, n, e.writer.token, "commented", "the summary")
	summary := e.summaryID(t, "the summary")
	wantStatus(t, e.setResolved(t, n, summary, e.owner.token, "resolve"), http.StatusOK)
	if by := e.resolvedBy(t, summary); by != e.owner.name {
		t.Errorf("summary resolved by %q, want %q", by, e.owner.name)
	}

	e.makePrivate(t)
	wantStatus(t, e.setResolved(t, n, first, e.outsider.token, "resolve"), http.StatusNotFound)
}

func TestResolveConversation_Page(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	id := e.seedPullComment(t, pullID, e.owner.id, "a question")
	target := e.path("/pulls/%d/comments/%d/", n, id)
	conversation := func(token string) string {
		return conversationHTML(t, e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), token), id)
	}

	if html := conversation(e.owner.token); !strings.Contains(html, target+`resolve"`) || !strings.Contains(html, "Reply and resolve") {
		t.Error("the owner can't resolve on the page")
	}
	if html := conversation(e.outsider.token); strings.Contains(html, target) || strings.Contains(html, "Reply and resolve") {
		t.Error("the page offers a reader an action the endpoint refuses")
	}

	rr := e.do(t, metaReq{method: "POST", target: target + "resolve", token: e.owner.token, htmx: true})
	wantStatus(t, rr, http.StatusOK)
	if html := rr.Body.String(); !strings.Contains(html, "Resolved by "+e.owner.name) || !strings.Contains(html, target+`unresolve"`) || strings.Contains(html, "Reply and resolve") {
		t.Errorf("resolved conversation = %s", html)
	}
	if !strings.Contains(conversation(e.outsider.token), "Resolved by "+e.owner.name) {
		t.Error("the page doesn't show who resolved it")
	}
}

func TestReplyAndResolve(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	first := e.seedPullComment(t, pullID, e.owner.id, "a question")
	post := func(token string, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		return e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/comments", n), token: token, htmx: true, form: form})
	}
	parent := fmt.Sprint(first)

	wantStatus(t, post(e.outsider.token, url.Values{"body": {"done"}, "parent_id": {parent}, "resolve": {"true"}}), http.StatusForbidden)
	wantStatus(t, post(e.owner.token, url.Values{"body": {"done"}, "resolve": {"true"}}), http.StatusUnprocessableEntity)
	wantStatus(t, post(e.owner.token, url.Values{"body": {" "}, "parent_id": {parent}, "resolve": {"true"}}), http.StatusBadRequest)
	if got := e.count(t, `SELECT COUNT(*) FROM comments WHERE pull_id = $1`, pullID); got != 1 || e.resolvedBy(t, first) != "" {
		t.Fatalf("refused requests left %d comments, resolver %q", got, e.resolvedBy(t, first))
	}

	reply := e.replyID(t, n, first, e.outsider.token, "a reply")
	rr := post(e.writer.token, url.Values{"body": {"all done"}, "parent_id": {fmt.Sprint(reply)}, "resolve": {"true"}})
	wantStatus(t, rr, http.StatusOK)
	if html := rr.Body.String(); !strings.Contains(html, "all done") || !strings.Contains(html, "Resolved by "+e.writer.name) {
		t.Errorf("answer = %s", html)
	}
	if by := e.resolvedBy(t, first); by != e.writer.name {
		t.Errorf("resolved by %q, want %q", by, e.writer.name)
	}
}
