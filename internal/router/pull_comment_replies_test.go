package router_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e metaEnv) replyTo(t *testing.T, pullNumber int, parentID int64, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/comments", pullNumber), token: token,
		json: fmt.Sprintf(`{"body":%q,"parent_id":%d}`, body, parentID)})
}

func (e metaEnv) replyID(t *testing.T, pullNumber int, parentID int64, token, body string) int64 {
	t.Helper()
	rr := e.replyTo(t, pullNumber, parentID, token, body)
	wantStatus(t, rr, http.StatusCreated)
	var c model.Comment
	if err := json.Unmarshal(rr.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	return c.ID
}

func (e metaEnv) parentOf(t *testing.T, id int64) int64 {
	t.Helper()
	var parent sql.NullInt64
	if err := e.db.QueryRow(`SELECT parent_id FROM comments WHERE id = $1`, id).Scan(&parent); err != nil {
		t.Fatal(err)
	}
	return parent.Int64
}

func TestPullCommentReplies_JoinOneConversation(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	first := e.seedPullComment(t, pullID, e.owner.id, "the first comment")
	later := e.seedPullComment(t, pullID, e.owner.id, "a later comment")

	reply := e.replyID(t, n, first, e.outsider.token, "a reply")
	nested := e.replyID(t, n, reply, e.writer.token, "a reply to the reply")
	if e.parentOf(t, reply) != first || e.parentOf(t, nested) != first {
		t.Errorf("parents = %d, %d; want both %d", e.parentOf(t, reply), e.parentOf(t, nested), first)
	}

	page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), e.owner.token)
	order := []int64{later, first, reply, nested}
	at := -1
	for _, id := range order {
		i := strings.Index(page, fmt.Sprintf(`<li id="comment-%d"`, id))
		if i <= at {
			t.Fatalf("comment %d is at %d, after one at %d; want the order %v", id, i, at, order)
		}
		at = i
	}
	if strings.Contains(page, fmt.Sprintf(`id="conversation-%d"`, reply)) {
		t.Error("a reply opened its own conversation")
	}
}

func TestPullCommentReplies_HTMXReturnsTheConversation(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	first := e.seedPullComment(t, pullID, e.owner.id, "the first comment")

	rr := e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/comments", n), token: e.writer.token, htmx: true,
		form: url.Values{"body": {"a **reply**"}, "parent_id": {fmt.Sprint(first)}}})
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, fmt.Sprintf(`<li id="conversation-%d"`, first))
	bodyHas(t, rr, "the first comment")
	bodyHas(t, rr, "<strong>reply</strong>")
	if !strings.Contains(rr.Header().Get("HX-Trigger"), "Reply posted") {
		t.Errorf("HX-Trigger = %q", rr.Header().Get("HX-Trigger"))
	}

	mine := e.count(t, `SELECT MAX(id) FROM comments WHERE pull_id = $1`, pullID)
	rr = e.do(t, metaReq{method: "PATCH", target: e.path("/pulls/%d/comments/%d", n, mine), token: e.writer.token, htmx: true,
		form: url.Values{"body": {"an _edited_ reply"}}})
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, fmt.Sprintf(`<li id="conversation-%d"`, first))
	bodyHas(t, rr, "<em>edited</em>")

	rr = e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/comments", n), token: e.writer.token,
		form: url.Values{"body": {"from a plain form"}, "parent_id": {fmt.Sprint(first)}}})
	wantStatus(t, rr, http.StatusSeeOther)
	want := e.pagePath("/pulls/%d/conversation#comment-%d", n, e.count(t, `SELECT MAX(id) FROM comments WHERE pull_id = $1`, pullID))
	if loc := rr.Header().Get("Location"); loc != want {
		t.Errorf("Location = %q, want %q", loc, want)
	}
}

func TestPullComment_LinksToTheConversationFromAnotherTab(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	for _, tc := range []struct {
		target string
		linked bool
	}{{"form#pr-comment-form", true}, {"ul#conv-open-list", false}} {
		rr := e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/comments", n), token: e.writer.token, htmx: true,
			hxTarget: tc.target, form: url.Values{"body": {"a comment"}}})
		wantStatus(t, rr, http.StatusOK)
		href := e.pagePath("/pulls/%d/conversation#comment-%d", n, e.count(t, `SELECT MAX(id) FROM comments WHERE pull_id = $1`, pullID))
		if got := strings.Contains(rr.Header().Get("HX-Trigger"), href); got != tc.linked {
			t.Errorf("target %s: HX-Trigger = %q, linked = %v", tc.target, rr.Header().Get("HX-Trigger"), got)
		}
	}
}

func TestPullCommentReplies_TellPeopleLikeAComment(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	first := e.seedPullComment(t, pullID, e.owner.id, "the first comment")
	reply := e.replyID(t, n, first, e.writer.token, "what does @"+e.outsider.name+" think?")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := concurrency.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	for what, got := range map[string]int{
		"the author's notification": e.count(t, `SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND type = $2`, e.owner.id, model.NotifPRComment),
		"the mention":               e.count(t, `SELECT COUNT(*) FROM mentions WHERE comment_id = $1 AND user_id = $2`, reply, e.outsider.id),
		"the activity event":        e.count(t, `SELECT COUNT(*) FROM events WHERE repo_id = $1 AND actor_id = $2 AND event_type = $3`, e.repoID, e.writer.id, model.EventComment),
	} {
		if got != 1 {
			t.Errorf("%s: %d, want 1", what, got)
		}
	}
}

func TestPullCommentReplies_OnAClosedPull(t *testing.T) {
	e := newGitMetaEnv(t)
	for _, state := range []string{"closed", "merged"} {
		pullID, n := e.seedPull(t, state, state)
		first := e.seedPullComment(t, pullID, e.owner.id, "the first comment")
		wantStatus(t, e.replyTo(t, n, first, e.outsider.token, "afterthought"), http.StatusCreated)
	}
}

func TestPullCommentReplies_Refused(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	otherPullID, _ := e.seedPull(t, "another change", "open")
	issueID, _ := e.seedIssue(t, "talk", "open")
	first := e.seedPullComment(t, pullID, e.owner.id, "the first comment")
	elsewhere := map[string]int64{
		"another pull request": e.seedPullComment(t, otherPullID, e.owner.id, "elsewhere"),
		"an issue":             e.seedIssueComment(t, issueID, e.owner.id, "on an issue"),
		"no comment":           999999999,
	}
	for name, id := range elsewhere {
		t.Run(name, func(t *testing.T) {
			wantStatus(t, e.replyTo(t, n, id, e.writer.token, "x"), http.StatusNotFound)
		})
	}
	wantStatus(t, e.replyTo(t, n, first, "", "x"), http.StatusUnauthorized)
	wantStatus(t, e.replyTo(t, n, first, e.writer.token, " "), http.StatusBadRequest)
	wantStatus(t, e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/comments", n), token: e.writer.token, htmx: true,
		form: url.Values{"body": {"x"}, "parent_id": {"nope"}}}), http.StatusBadRequest)

	e.makePrivate(t)
	wantStatus(t, e.replyTo(t, n, first, e.outsider.token, "x"), http.StatusNotFound)
	if got := e.count(t, `SELECT COUNT(*) FROM comments WHERE parent_id IS NOT NULL AND repo_id = $1`, e.repoID); got != 0 {
		t.Errorf("refused requests added %d replies", got)
	}
}

func TestPullCommentReplies_DeleteTheFirstKeepsItsReplies(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	first := e.seedPullComment(t, pullID, e.outsider.id, "a secret @someone wrote")
	reply := e.replyID(t, n, first, e.writer.token, "the reply")
	testutil.Exec(t, e.db, `INSERT INTO mentions (comment_id, user_id) VALUES ($1, $2)`, first, e.owner.id)
	target := e.path("/pulls/%d/comments/%d", n, first)

	wantStatus(t, e.do(t, metaReq{method: "DELETE", target: e.path("/pulls/%d/comments/%d", n, reply), token: e.outsider.token}), http.StatusForbidden)
	rr := e.do(t, metaReq{method: "DELETE", target: target, token: e.outsider.token, htmx: true})
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, "This comment was deleted.")
	bodyHas(t, rr, "the reply")
	if rr.Header().Get("HX-Retarget") != "" {
		t.Error("the conversation left the page with replies in it")
	}
	if e.commentBody(t, first) != "" {
		t.Error("the deleted comment kept its text")
	}
	if got := e.count(t, `SELECT COUNT(*) FROM mentions WHERE comment_id = $1`, first); got != 0 {
		t.Error("the deleted comment still mentions someone")
	}

	page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), e.writer.token)
	if !strings.Contains(page, "This comment was deleted.") || !strings.Contains(page, "the reply") {
		t.Error("the page does not show the reply under the deleted comment")
	}
	if !strings.Contains(page, "2 participants") {
		t.Error("want the pull request's author and the replier as participants, without the deleted comment's author")
	}

	wantStatus(t, e.do(t, metaReq{method: "DELETE", target: target, token: e.outsider.token}), http.StatusNotFound)
	wantStatus(t, e.do(t, metaReq{method: "PATCH", target: target, token: e.outsider.token, json: `{"body":"back"}`}), http.StatusNotFound)
	wantStatus(t, e.replyTo(t, n, first, e.owner.token, "still talking"), http.StatusCreated)
}

func TestPullCommentReplies_DeletingTheLastCommentRemovesTheConversation(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	del := func(id int64) *httptest.ResponseRecorder {
		rr := e.do(t, metaReq{method: "DELETE", target: e.path("/pulls/%d/comments/%d", n, id), token: e.owner.token, htmx: true})
		wantStatus(t, rr, http.StatusOK)
		return rr
	}
	gone := func(rr *httptest.ResponseRecorder, first int64) {
		t.Helper()
		if got := rr.Header().Get("HX-Retarget"); got != fmt.Sprintf("#conversation-%d", first) || rr.Header().Get("HX-Reswap") != "delete" {
			t.Errorf("retarget = %q, reswap = %q", got, rr.Header().Get("HX-Reswap"))
		}
		if e.commentExists(t, first) {
			t.Error("the row is still there")
		}
	}

	alone := e.seedPullComment(t, pullID, e.owner.id, "alone")
	page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), e.owner.token)
	if !strings.Contains(page, "It is the only one, so the conversation goes with it.") {
		t.Error("the dialog does not say the conversation goes too")
	}
	gone(del(alone), alone)

	first := e.seedPullComment(t, pullID, e.owner.id, "first")
	reply := e.replyID(t, n, first, e.writer.token, "reply")
	if rr := del(first); rr.Header().Get("HX-Retarget") != "" {
		t.Error("the conversation went while it had a reply")
	}
	gone(del(reply), first)
}

func tabCount(page, tab string) string {
	m := regexp.MustCompile(tab + `\s*<span class="[^"]*font-mono[^>]*>(\d+)</span>`).FindStringSubmatch(page)
	if m == nil {
		return ""
	}
	return m[1]
}

func TestPullCommentReplies_DeletedCommentsAreNotCounted(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	first := e.seedPullComment(t, pullID, e.outsider.id, "first")
	e.replyID(t, n, first, e.writer.token, "reply")
	count := func() int {
		counts, err := e.svc.Comment.CountByPullIDs(t.Context(), []int64{pullID})
		if err != nil {
			t.Fatal(err)
		}
		return counts[pullID]
	}
	if count() != 2 {
		t.Fatalf("count = %d, want 2", count())
	}
	wantStatus(t, e.do(t, metaReq{method: "DELETE", target: e.path("/pulls/%d/comments/%d", n, first), token: e.outsider.token}), http.StatusNoContent)
	if count() != 1 {
		t.Errorf("count = %d after a delete, want 1", count())
	}
	for _, tab := range []string{"", "/conversation", "/commits"} {
		page := e.pagesBody(t, fmt.Sprintf("/pulls/%d%s", n, tab), e.writer.token)
		if got := tabCount(page, "Conversation"); got != "1" {
			t.Errorf("tab %q: Conversation count = %q, want 1", tab, got)
		}
	}
}
