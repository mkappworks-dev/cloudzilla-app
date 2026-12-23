package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func conversationData() view.PullDetailData {
	return view.PullDetailData{
		Owner: "acme", RepoName: "widgets",
		Pull: model.PullRequest{Number: 3, Title: "Scopes", State: model.PRStateOpen},
	}
}

func conversationGroups(t *testing.T, data view.PullDetailData) (open, resolved string) {
	t.Helper()
	html := renderToString(t, pages.PullConversation(data))
	_, rest, ok := strings.Cut(html, `id="conv-open"`)
	if !ok {
		t.Fatal("the page has no Unresolved group")
	}
	open, rest, _ = strings.Cut(rest, `id="conv-resolved"`)
	resolved, _, _ = strings.Cut(rest, `/static/conversations.js`)
	return open, resolved
}

func general(id int64, body string, at time.Time) view.PullConversation {
	return view.PullConversation{First: view.RenderedComment{
		Comment: model.Comment{ID: id, AuthorName: "cy", Body: body, CreatedAt: at}, BodyHTML: "<p>" + body + "</p>",
	}}
}

func onCode(id int64, path string, bodies ...string) view.ThreadConversation {
	t := view.ThreadConversation{PullReviewThread: model.PullReviewThread{ID: id, Path: path, Line: 88, StartedByID: 7}}
	t.Owner, t.RepoName, t.PullNumber, t.PullOpen = "acme", "widgets", 3, true
	for _, b := range bodies {
		t.Comments = append(t.Comments, view.RenderedLineComment{
			PullLineComment: model.PullLineComment{AuthorID: 7, AuthorName: "ada", Body: b}, BodyHTML: "<p>" + b + "</p>",
		})
	}
	return t
}

func TestPullConversation_Groups(t *testing.T) {
	now := time.Now()
	data := conversationData()
	code := onCode(41, "auth.go", "Legacy tokens keep full access", "And its reply")
	code.Snippet = []service.SnippetLine{{Num: 87, Text: "if a < b {"}, {Num: 88, Text: "return all"}}
	outdated := onCode(42, "docs/api.md", "Old scope names")
	outdated.OutdatedAt = &now
	done := onCode(43, "store.go", "Filter on revoked_at")
	done.ResolvedAt, done.ResolvedByName = &now, "bo"
	summary := general(2, "Two things", now)
	summary.First.ReviewState = model.PRReviewChangesRequested
	data.Conversations = view.ConversationList{
		General: []view.PullConversation{general(1, "A question", now.Add(-time.Hour)), summary},
		Code:    []view.ThreadConversation{code, outdated, done},
	}

	open, resolved := conversationGroups(t, data)
	at := -1
	for _, id := range []string{"conversation-2", "conversation-1", "thread-42", "thread-41"} {
		i := strings.Index(open, `id="`+id+`"`)
		if i <= at {
			t.Errorf("%s at %d; want general comments first, each kind newest first", id, i)
		}
		at = i
	}
	for _, want := range []string{
		"General comment", "Review summary", "Changes requested", "Outdated", `<span>auth.go:88</span>`,
		`href="/acme/widgets/pulls/3/files#thread-41"`, "Legacy tokens keep full access", "<p>And its reply</p>",
		"if a &lt; b {", "return all", ">4</span>",
	} {
		if !strings.Contains(open, want) {
			t.Errorf("Unresolved lacks %q", want)
		}
	}
	if strings.Count(open, "data-commented") != 1 {
		t.Error("want only line 88 marked")
	}
	if strings.Contains(open, "store.go") || !strings.Contains(resolved, "Resolved by bo") || !strings.Contains(resolved, "<span>store.go:88</span>") {
		t.Errorf("want the resolved thread in Resolved alone: %s", resolved)
	}
	if strings.Contains(open+resolved, "<details open") {
		t.Error("a card starts open")
	}
	for _, not := range []string{"/resolve?", `name="thread_id"`, `name="parent_id"`} {
		if strings.Contains(open+resolved, not) {
			t.Errorf("a signed-out viewer is offered %q", not)
		}
	}
}

func TestPullConversation_CodeCardActions(t *testing.T) {
	card := func(who view.ConversationViewer, open bool) string {
		c := onCode(41, "auth.go", "first", "second")
		who.Owner, who.RepoName, who.PullNumber, who.PullOpen = "acme", "widgets", 3, open
		c.ConversationViewer = who
		data := conversationData()
		data.Conversations.Code = []view.ThreadConversation{c}
		html, _ := conversationGroups(t, data)
		return html
	}
	const base = "/api/repos/acme/widgets/pulls/3"
	starter := view.ConversationViewer{Username: "ada", ThreadResolvers: view.ThreadResolvers{ViewerID: 7}}
	got := card(starter, true)
	for _, want := range []string{
		`hx-post="` + base + `/review_threads/41/resolve?view=conversation"`, `hx-post="` + base + `/line_comments?view=conversation"`,
		`name="thread_id" value="41"`, "Reply and resolve", "hx-patch=", "hx-delete=",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the starter's card lacks %q", want)
		}
	}
	if got := card(starter, false); strings.Contains(got, `name="thread_id"`) || !strings.Contains(got, "/resolve?view=conversation") {
		t.Error("on a closed pull request a conversation on code can be resolved but takes no reply")
	}
	reader := view.ConversationViewer{Username: "eve", ThreadResolvers: view.ThreadResolvers{ViewerID: 5}}
	if got := card(reader, true); strings.Contains(got, "/resolve?") || strings.Contains(got, "hx-delete=") || !strings.Contains(got, `name="thread_id"`) {
		t.Error("want a reader to reply and nothing else")
	}
}

func TestPullConversation_Suggestion(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		set   func(*view.ThreadConversation)
		apply bool
	}{
		"open":     {func(*view.ThreadConversation) {}, true},
		"applied":  {func(c *view.ThreadConversation) { c.Comments[0].AppliedAt, c.Comments[0].AppliedBy = &now, "bo" }, false},
		"outdated": {func(c *view.ThreadConversation) { c.OutdatedAt = &now }, false},
		"closed":   {func(c *view.ThreadConversation) { c.PullOpen = false }, false},
		"reader":   {func(c *view.ThreadConversation) { c.CanWrite = false }, false},
	} {
		c := onCode(41, "auth.go", "")
		c.CanWrite, c.ViewerID = true, 9
		c.Comments[0].IsSuggestion, c.Comments[0].SuggestionBody, c.Comments[0].DiffSide = true, "return nil", "right"
		tc.set(&c)
		data := conversationData()
		data.Conversations.Code = []view.ThreadConversation{c}
		html, _ := conversationGroups(t, data)
		if got := strings.Contains(html, "Apply suggestion"); got != tc.apply {
			t.Errorf("%s: Apply suggestion shown = %v", name, got)
		}
		if got := strings.Contains(html, ">Applied<"); got != (name == "applied") {
			t.Errorf("%s: Applied shown = %v", name, got)
		}
		if strings.Contains(html, "failed sanitization") {
			t.Errorf("%s: a handler was dropped", name)
		}
	}
}

func TestPullConversation_WithNone(t *testing.T) {
	html := renderToString(t, pages.PullConversation(conversationData()))
	for _, want := range []string{`<p id="conv-none" class=`, `<section id="conv-open" hidden`, `<section id="conv-resolved" hidden`} {
		if !strings.Contains(html, want) {
			t.Errorf("lacks %q", want)
		}
	}
}

func TestPullDetail_SummarizesTheConversationAboveTheMergeBox(t *testing.T) {
	data := conversationData()
	data.CurrentUser = &middleware.Claims{UserID: 7, Username: "ada"}
	data.CanWrite = true
	data.Pull.AuthorID = 9
	data.ConversationCounts = model.ConversationCounts{Total: 2, Unresolved: 1}
	data.Comments = []view.RenderedComment{{Comment: model.Comment{ID: 1, AuthorName: "bo", CreatedAt: time.Now()}, BodyHTML: "a comment body"}}

	html := renderToString(t, pages.PullDetail(data))
	summary, box := strings.Index(html, `aria-label="Reviews and comments"`), strings.Index(html, `id="merge-box"`)
	if summary < 0 || box < summary {
		t.Fatalf("summary at %d, merge box at %d", summary, box)
	}
	for _, want := range []string{"2 conversations", "1 unresolved", "last from bo", `href="/acme/widgets/pulls/3/conversation"`, "Review changes"} {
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
