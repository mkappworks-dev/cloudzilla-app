package router_test

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// With JavaScript off the composer posts as a plain form, so the endpoint answers with the page at the new comment.
func TestCommentComposer_PlainFormPostLandsOnTheNewComment(t *testing.T) {
	e := newMetaEnv(t)
	lastComment := func() int64 {
		var id int64
		if err := e.db.QueryRow(`SELECT MAX(id) FROM comments WHERE repo_id = $1`, e.repoID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	api := "/api/repos/" + e.owner.name + "/" + e.repoName

	page := e.pagesBody(t, "/issues/1", e.writer.token)
	composer := regexp.MustCompile(`<form[^>]*action="` + regexp.QuoteMeta(api+"/issues/1/comments") + `"[^>]*>`).FindString(page)
	if !strings.Contains(composer, `method="post"`) {
		t.Errorf("the issue composer is not a plain form posting to its endpoint: %q", composer)
	}

	rr := e.do(t, metaReq{method: http.MethodPost, target: api + "/issues/1/comments", token: e.writer.token, form: url.Values{"body": {"plain **issue** comment"}}})
	wantStatus(t, rr, http.StatusSeeOther)
	id := lastComment()
	if loc := rr.Header().Get("Location"); loc != e.pagePath("/issues/1#comment-%d", id) {
		t.Errorf("issue form post redirects to %q", loc)
	}
	if page := e.pagesBody(t, "/issues/1", e.writer.token); !strings.Contains(page, fmt.Sprintf(`id="comment-%d"`, id)) {
		t.Error("the issue page has no anchor for the new comment")
	}

	rr = e.do(t, metaReq{method: http.MethodPost, target: api + "/pulls/1/comments", token: e.writer.token, form: url.Values{"body": {"plain pull comment"}}})
	wantStatus(t, rr, http.StatusSeeOther)
	if loc := rr.Header().Get("Location"); loc != e.pagePath("/pulls/1#comment-%d", lastComment()) {
		t.Errorf("pull form post redirects to %q", loc)
	}

	hx := e.do(t, metaReq{method: http.MethodPost, target: api + "/issues/1/comments", token: e.writer.token, htmx: true, form: url.Values{"body": {"htmx **comment**"}}})
	wantStatus(t, hx, http.StatusOK)
	bodyHas(t, hx, "<strong>comment</strong>")

	js := e.do(t, metaReq{method: http.MethodPost, target: api + "/issues/1/comments", token: e.writer.token, json: `{"body":"json comment"}`})
	wantStatus(t, js, http.StatusCreated)
}
