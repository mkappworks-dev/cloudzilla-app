package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestPullDetail_EndsTheTimelineWithUnresolvedThreads(t *testing.T) {
	threads := []view.UnresolvedThreadItem{
		{ReviewThreadItem: view.ReviewThreadItem{ID: 41, Path: "auth.go", Line: 88, Excerpt: "Legacy tokens keep full access", Replies: 2}, Author: "ada", CanResolve: true, Comments: []view.RenderedLineComment{{BodyHTML: "<p>The whole comment</p>"}, {BodyHTML: "<p>And its reply</p>"}}},
		{ReviewThreadItem: view.ReviewThreadItem{ID: 42, Path: "docs/api.md", Line: 7, Excerpt: "Old scope names", Outdated: true}, Author: "bo"},
	}
	html := renderToString(t, pages.PullDetail(view.PullDetailData{
		Owner: "acme", RepoName: "widgets",
		Pull:              model.PullRequest{Number: 3, Title: "Scopes", State: model.PRStateOpen},
		UnresolvedThreads: threads,
	}))

	timeline := html[strings.Index(html, `id="pr-timeline"`):]
	timeline = timeline[:strings.Index(timeline, "</ol>")]
	entry := timeline[strings.Index(timeline, `id="unresolved-threads"`):]
	for _, want := range []string{
		"2 unresolved conversations",
		`href="/acme/widgets/pulls/3/files#thread-41"`,
		`<span>auth.go:88</span>`, "Legacy tokens keep full access", "ada · 2 replies",
		`<span>docs/</span><span>api.md:7</span>`, "Outdated", "bo · No replies",
		`aria-controls="thread-text-41"`, "The whole comment", "And its reply",
		`hx-post="/api/repos/acme/widgets/pulls/3/review_threads/41/resolve"`,
	} {
		if !strings.Contains(entry, want) {
			t.Errorf("the timeline's unresolved entry lacks %q", want)
		}
	}
	if strings.Contains(entry, "review_threads/42/resolve") {
		t.Error("Resolve is offered on a thread the viewer may not resolve")
	}

	none := renderToString(t, pages.PullDetail(view.PullDetailData{
		Owner: "acme", RepoName: "widgets", Pull: model.PullRequest{Number: 3, State: model.PRStateOpen},
	}))
	if strings.Contains(none, `id="unresolved-threads"`) {
		t.Error("the entry renders with no unresolved threads")
	}
}
