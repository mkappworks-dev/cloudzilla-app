package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (e metaEnv) review(t *testing.T, pullNumber int, token, state, body string) model.PullReview {
	t.Helper()
	rr := e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/reviews", pullNumber), token: token,
		json: fmt.Sprintf(`{"state":%q,"body":%q}`, state, body)})
	wantStatus(t, rr, http.StatusCreated)
	var rv model.PullReview
	if err := json.Unmarshal(rr.Body.Bytes(), &rv); err != nil {
		t.Fatal(err)
	}
	return rv
}

func (e metaEnv) summaryID(t *testing.T, body string) int64 {
	t.Helper()
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM comments WHERE repo_id = $1 AND body = $2 AND review_state <> ''`, e.repoID, body).Scan(&id); err != nil {
		t.Fatalf("summary %q: %v", body, err)
	}
	return id
}

func conversationHTML(t *testing.T, page string, id int64) string {
	t.Helper()
	start := strings.Index(page, fmt.Sprintf(`<li id="conversation-%d"`, id))
	if start < 0 {
		t.Fatalf("the page has no conversation %d", id)
	}
	rest := page[start+1:]
	card, _, _ := strings.Cut(rest, "</details>")
	return card
}

func TestReviewSummaries_ApprovingAfterRequestingChangesKeepsBoth(t *testing.T) {
	e := newGitMetaEnv(t)
	_, n := e.seedPull(t, "change", "open")
	e.review(t, n, e.writer.token, "changes_requested", "please **rename** it")
	first := e.summaryID(t, "please **rename** it")
	e.replyID(t, n, first, e.owner.token, "renamed")
	e.review(t, n, e.writer.token, "approved", "good now")
	second := e.summaryID(t, "good now")

	page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), e.owner.token)
	older, newer := conversationHTML(t, page, first), conversationHTML(t, page, second)
	for what, ok := range map[string]bool{
		"the first keeps its verdict": strings.Contains(older, "Changes requested") && !strings.Contains(older, "Approved"),
		"the first renders Markdown":  strings.Contains(older, "<strong>rename</strong>"),
		"the first keeps its replies": strings.Contains(older, "renamed"),
		"the second has its verdict":  strings.Contains(newer, "Approved"),
		"each summary is shown once":  strings.Count(page, ">Review summary<") == 2,
		"its body is there once":      strings.Count(page, "<p>good now</p>") == 1,
	} {
		if !ok {
			t.Errorf("not so: %s", what)
		}
	}
	for _, tab := range []string{"/conversation", "/commits"} {
		if got := tabCount(e.pagesBody(t, fmt.Sprintf("/pulls/%d%s", n, tab), e.owner.token), "Conversation"); got != "2" {
			t.Errorf("%s: Conversation count = %q, want 2: a reply is not a conversation", tab, got)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := concurrency.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if got := e.count(t, `SELECT COUNT(*) FROM notifications WHERE user_id = $1`, e.owner.id); got != 2 {
		t.Errorf("%d notifications for two reviews, want 2", got)
	}
}

func TestReviewSummaries_AReviewWithoutOneAddsNoComment(t *testing.T) {
	e := newGitMetaEnv(t)
	pullID, n := e.seedPull(t, "change", "open")
	e.review(t, n, e.writer.token, "approved", " \n")
	if got := e.count(t, `SELECT COUNT(*) FROM comments WHERE pull_id = $1`, pullID); got != 0 {
		t.Errorf("%d comments, want none", got)
	}
	page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), e.owner.token)
	if tabCount(page, "Conversation") != "0" || strings.Contains(page, ">Review summary<") {
		t.Errorf("count = %q; want none: a verdict alone is no conversation", tabCount(page, "Conversation"))
	}
}

func TestReviewSummaries_ACommentLeavesTheStandingVerdict(t *testing.T) {
	e := newGitMetaEnv(t)
	_, n := e.seedPull(t, "change", "open")
	approval := e.review(t, n, e.writer.token, "approved", "ship it")
	note := "one more thing, @" + e.outsider.name
	if got := e.review(t, n, e.writer.token, "commented", note); got.State != model.PRReviewApproved || got.Body != "ship it" {
		t.Errorf("review = %s %q, want the approval as it was", got.State, got.Body)
	}
	id := e.summaryID(t, note)
	if got := e.count(t, `SELECT COUNT(*) FROM comments WHERE id = $1 AND review_id = $2 AND review_state = 'commented'`, id, approval.ID); got != 1 {
		t.Error("the comment is not a commented summary of the standing review")
	}
	if got := e.count(t, `SELECT COUNT(*) FROM mentions WHERE comment_id = $1`, id); got != 1 {
		t.Errorf("%d mentions, want 1", got)
	}
	page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), e.owner.token)
	if got := tabCount(page, "Conversation"); got != "2" {
		t.Errorf("Conversation count = %q, want 2", got)
	}
}

func TestReviewSummaries_Edit(t *testing.T) {
	e := newGitMetaEnv(t)
	_, n := e.seedPull(t, "change", "open")
	review := e.review(t, n, e.writer.token, "changes_requested", "older")
	older := e.summaryID(t, "older")
	e.review(t, n, e.writer.token, "approved", "latest")
	latest := e.summaryID(t, "latest")
	edit := func(id int64, token, body string, want int) {
		t.Helper()
		wantStatus(t, e.do(t, metaReq{method: "PATCH", target: e.path("/pulls/%d/comments/%d", n, id), token: token,
			json: fmt.Sprintf(`{"body":%q}`, body)}), want)
	}
	stored := func() (body string) {
		t.Helper()
		if err := e.db.QueryRow(`SELECT body FROM pull_reviews WHERE id = $1`, review.ID).Scan(&body); err != nil {
			t.Fatal(err)
		}
		return body
	}
	edit(older, e.writer.token, "older, edited", http.StatusOK)
	if stored() != "latest" {
		t.Errorf("editing an older summary changed the review to %q", stored())
	}
	edit(latest, e.writer.token, "latest, edited", http.StatusOK)
	if stored() != "latest, edited" || e.commentBody(t, latest) != "latest, edited" || e.commentBody(t, older) != "older, edited" {
		t.Errorf("review = %q, summary = %q, older = %q", stored(), e.commentBody(t, latest), e.commentBody(t, older))
	}
	edit(latest, e.owner.token, "hijack", http.StatusForbidden)
	reply := e.replyID(t, n, latest, e.writer.token, "a reply")
	edit(reply, e.writer.token, "a reply, edited", http.StatusOK)
	if stored() != "latest, edited" {
		t.Errorf("editing a reply changed the review to %q", stored())
	}
}

func TestReviewSummaries_CannotBeDeleted(t *testing.T) {
	e := newGitMetaEnv(t)
	_, n := e.seedPull(t, "change", "open")
	e.review(t, n, e.writer.token, "commented", "a summary")
	id := e.summaryID(t, "a summary")
	del := func(id int64, token string) metaReq {
		return metaReq{method: "DELETE", target: e.path("/pulls/%d/comments/%d", n, id), token: token}
	}
	wantStatus(t, e.do(t, del(id, e.outsider.token)), http.StatusForbidden)
	wantStatus(t, e.do(t, del(id, e.writer.token)), http.StatusUnprocessableEntity)
	wantStatus(t, e.do(t, del(id, e.owner.token)), http.StatusUnprocessableEntity)
	if e.commentBody(t, id) != "a summary" {
		t.Error("the summary changed")
	}
	if page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), e.writer.token); strings.Contains(page, "Delete comment…") {
		t.Error("the page offers to delete a summary")
	}
	reply := e.replyID(t, n, id, e.outsider.token, "a reply")
	wantStatus(t, e.do(t, del(reply, e.outsider.token)), http.StatusNoContent)
}

func TestReviewSummaries_ADismissedOneSaysWhoAndWhy(t *testing.T) {
	e := newGitMetaEnv(t)
	_, n := e.seedPull(t, "change", "open")
	rv := e.review(t, n, e.writer.token, "changes_requested", "no")
	wantStatus(t, e.do(t, metaReq{method: "POST", target: e.path("/pulls/%d/reviews/%d/dismiss", n, rv.ID), token: e.owner.token, htmx: true,
		form: url.Values{"reason": {"out of date"}}}), http.StatusNoContent)
	page := e.pagesBody(t, fmt.Sprintf("/pulls/%d/conversation", n), e.owner.token)
	got := conversationHTML(t, page, e.summaryID(t, "no"))
	if !strings.Contains(got, "Changes requested") {
		t.Errorf("want the verdict as it was given in %.600s", got)
	}
	if overview := e.pagesBody(t, fmt.Sprintf("/pulls/%d", n), e.owner.token); !strings.Contains(overview, "dismissed the review by") || !strings.Contains(overview, "out of date") {
		t.Error("Activity doesn't say who dismissed it and why")
	}
	if got := tabCount(page, "Conversation"); got != "1" {
		t.Errorf("Conversation count = %q, want 1", got)
	}
}
