package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func conversationData() view.PullDetailData {
	return view.PullDetailData{
		Owner: "acme", RepoName: "widgets",
		Pull: model.PullRequest{Number: 3, Title: "Scopes", State: model.PRStateOpen},
	}
}

func unresolvedSection(t *testing.T, data view.PullDetailData) string {
	t.Helper()
	html := renderToString(t, pages.PullConversation(data))
	_, rest, ok := strings.Cut(html, `id="unresolved-threads"`)
	if !ok {
		return ""
	}
	section, _, _ := strings.Cut(rest, `id="activity-heading"`)
	return section
}

func TestPullConversation_ListsUnresolvedThreadsAboveActivity(t *testing.T) {
	data := conversationData()
	data.UnresolvedThreads = []view.UnresolvedThreadItem{
		{
			ReviewThreadItem: view.ReviewThreadItem{ID: 41, Path: "auth.go", Lines: "88", Excerpt: "Legacy tokens keep full access", Replies: 1},
			Author:           "ada", CanResolve: true,
			Comments: []view.RenderedLineComment{{BodyHTML: "<p>The whole comment</p>"}, {BodyHTML: "<p>And its reply</p>"}},
			Snippet:  []service.SnippetLine{{Num: 87, Text: "if a < b {"}, {Num: 88, Text: "return all"}},
		},
		{ReviewThreadItem: view.ReviewThreadItem{ID: 42, Path: "docs/api.md", Lines: "7", Excerpt: "Old scope names", Outdated: true}, Author: "bo"},
	}

	section := unresolvedSection(t, data)
	for _, want := range []string{
		`href="/acme/widgets/pulls/3/files#thread-41"`, `<span>auth.go:88</span>`, "Legacy tokens keep full access",
		"1 reply", "The whole comment", "And its reply", "if a &lt; b {", "return all",
		`<span>docs/</span><span>api.md:7</span>`, "Outdated", "No replies",
		`hx-post="/api/repos/acme/widgets/pulls/3/review_threads/41/resolve"`,
	} {
		if !strings.Contains(section, want) {
			t.Errorf("the unresolved section lacks %q", want)
		}
	}
	if strings.Contains(section, "review_threads/42/resolve") {
		t.Error("Resolve is offered on a thread the viewer may not resolve")
	}
	if strings.Contains(section, `name="thread_id"`) {
		t.Error("a signed-out viewer is offered a reply")
	}

	data.CurrentUser = &middleware.Claims{UserID: 7, Username: "ada"}
	if section := unresolvedSection(t, data); !strings.Contains(section, `name="thread_id" value="41"`) {
		t.Error("a signed-in viewer can't reply")
	}

	if unresolvedSection(t, conversationData()) != "" {
		t.Error("the section renders with no unresolved threads")
	}
}

func TestPullConversation_FoldsUnresolvedThreadsWhenThereAreMany(t *testing.T) {
	for n, wantOpen := range map[int]int{3: 3, 4: 0} {
		data := conversationData()
		for i := range n {
			data.UnresolvedThreads = append(data.UnresolvedThreads, view.UnresolvedThreadItem{ReviewThreadItem: view.ReviewThreadItem{ID: int64(i + 1)}})
		}
		if got := strings.Count(unresolvedSection(t, data), "<details open"); got != wantOpen {
			t.Errorf("%d threads: %d open, want %d", n, got, wantOpen)
		}
	}
}

func TestPullConversation_NewestActivityFirst(t *testing.T) {
	data := conversationData()
	at := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	for i, body := range []string{"the older one", "the newer one"} {
		data.Comments = append(data.Comments, view.RenderedComment{
			Comment: model.Comment{ID: int64(i + 1), CreatedAt: at.AddDate(0, 0, i)}, BodyHTML: body,
		})
	}
	html := renderToString(t, pages.PullConversation(data))
	if newer, older := strings.Index(html, "the newer one"), strings.Index(html, "the older one"); newer < 0 || older < newer {
		t.Errorf("newer comment at %d, older at %d", newer, older)
	}
}

func TestPullDetail_SummarizesTheConversationAboveTheMergeBox(t *testing.T) {
	data := conversationData()
	data.CurrentUser = &middleware.Claims{UserID: 7, Username: "ada"}
	data.CanWrite = true
	data.Pull.AuthorID = 9
	data.ConvCount = 2
	data.Mergeability = components.MergeabilityBoxData{UnresolvedThreads: 1}
	data.Comments = []view.RenderedComment{{Comment: model.Comment{ID: 1, AuthorName: "bo", CreatedAt: time.Now()}, BodyHTML: "a comment body"}}

	html := renderToString(t, pages.PullDetail(data))
	summary, box := strings.Index(html, `aria-label="Reviews and comments"`), strings.Index(html, `id="merge-box"`)
	if summary < 0 || box < summary {
		t.Fatalf("summary at %d, merge box at %d", summary, box)
	}
	for _, want := range []string{"2 comments and reviews", "1 unresolved", "last from bo", `href="/acme/widgets/pulls/3/conversation"`, "Review changes"} {
		if !strings.Contains(html[summary:box], want) {
			t.Errorf("the summary lacks %q", want)
		}
	}
	for _, not := range []string{`id="pr-timeline"`, `id="pr-comment-form"`, "a comment body"} {
		if strings.Contains(html, not) {
			t.Errorf("Overview still renders %q", not)
		}
	}
}
