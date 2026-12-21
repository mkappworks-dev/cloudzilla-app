package pages_test

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func renderReplyFragment(t *testing.T, reply view.RenderedDiscussionReply, count int, canWrite bool) string {
	t.Helper()
	var sb strings.Builder
	if err := pages.DiscussionReplyCreated("acme", "widgets", 2, view.DiscussionThread{Root: reply}, count, canWrite, true, true, false).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	return sb.String()
}

// A posted reply must come back as an appendable card plus out-of-band swaps
// that refresh both reply-count spots — that is what makes a new comment land
// in the timeline and the header without a full page reload.
func TestDiscussionReplyCreated_RendersReplyAndOOBCounts(t *testing.T) {
	reply := view.RenderedDiscussionReply{
		DiscussionReply: model.DiscussionReply{ID: 7, AuthorName: "daisy", Body: "looks good", CreatedAt: time.Now()},
		BodyHTML:        "<p>looks good</p>",
	}
	out := renderReplyFragment(t, reply, 5, true)

	for _, want := range []string{
		`id="reply-7"`,
		`id="discussion-reply-count-meta"`,
		`id="discussion-reply-count-heading"`,
		`hx-swap-oob="true"`,
		"5 replies",
		"Mark as answer",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("fragment missing %q\n--- output ---\n%s", want, out)
		}
	}
}

// A reader without write access sees neither the answer controls nor a Delete
// button (the mockup drops reply deletion entirely).
func TestDiscussionReplyCreated_NoWriteAccessHidesControls(t *testing.T) {
	reply := view.RenderedDiscussionReply{
		DiscussionReply: model.DiscussionReply{ID: 9, AuthorName: "yumi", Body: "hi", CreatedAt: time.Now()},
		BodyHTML:        "<p>hi</p>",
	}
	out := renderReplyFragment(t, reply, 1, false)

	if strings.Contains(out, "Mark as answer") {
		t.Error("non-writer must not see the Mark as answer control")
	}
	if strings.Contains(out, "Delete") {
		t.Error("reply card must not render a Delete button")
	}
	if !strings.Contains(out, "1 reply") {
		t.Errorf("singular count expected\n%s", out)
	}
}

func TestDiscussionReplyCreated_AnswerControlsOnlyInQACategories(t *testing.T) {
	reply := view.RenderedDiscussionReply{
		DiscussionReply: model.DiscussionReply{ID: 9, AuthorName: "yumi", Body: "hi", CreatedAt: time.Now()},
		BodyHTML:        "<p>hi</p>",
	}
	var sb strings.Builder
	if err := pages.DiscussionReplyCreated("acme", "widgets", 2, view.DiscussionThread{Root: reply}, 1, true, true, false, false).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sb.String(), "Mark as answer") {
		t.Error("a reply outside a Q&A category offers Mark as answer")
	}
	if !(model.DiscussionCategory{Name: "Q&A"}).AcceptsAnswers() || (model.DiscussionCategory{Name: "Ideas"}).AcceptsAnswers() {
		t.Error("only Q&A should accept answers")
	}
}

func TestDiscussionReplyCreated_ThreadNestsRepliesUnderTheRoot(t *testing.T) {
	root := view.RenderedDiscussionReply{DiscussionReply: model.DiscussionReply{ID: 1, AuthorName: "daisy", CreatedAt: time.Now()}}
	nested := view.RenderedDiscussionReply{
		DiscussionReply: model.DiscussionReply{ID: 2, ParentID: sql.NullInt64{Int64: 1, Valid: true}, AuthorName: "yumi", CreatedAt: time.Now()},
		ReplyToName:     "daisy",
		ReplyToReplyID:  1,
	}
	var sb strings.Builder
	if err := pages.DiscussionReplyCreated("acme", "widgets", 2, view.DiscussionThread{Root: root, Replies: []view.RenderedDiscussionReply{nested}}, 2, true, true, true, false).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	for _, want := range []string{
		`id="thread-1"`, `<details open`, "Hide 1 reply", "Show 1 reply",
		`replied to <a href="#reply-1" class="text-foreground hover:underline">daisy</a>`,
		`name="parent_id" value="1"`, `hx-target="#thread-1"`, `action="/api/repos/acme/widgets/discussions/2/replies"`,
		`data-who="yumi"`, `data-who="daisy"`, "2 replies",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("thread missing %q\n%s", want, out)
		}
	}
	if n := strings.Count(out, "Mark as answer"); n != 1 {
		t.Errorf("Mark as answer appears %d times, want once, on the root only", n)
	}
}

func TestDiscussionDetail_ReplyToRendersTheThreadFormOpen(t *testing.T) {
	root := view.RenderedDiscussionReply{DiscussionReply: model.DiscussionReply{ID: 1, AuthorName: "daisy", CreatedAt: time.Now()}}
	nested := view.RenderedDiscussionReply{DiscussionReply: model.DiscussionReply{ID: 2, ParentID: sql.NullInt64{Int64: 1, Valid: true}, AuthorName: "yumi", CreatedAt: time.Now()}, ReplyToName: "daisy", ReplyToReplyID: 1}
	thread := view.DiscussionThread{Root: root, Replies: []view.RenderedDiscussionReply{nested}}
	data := view.DiscussionDetailData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "acme"}},
		Owner:    "acme", RepoName: "widgets", Discussion: model.Discussion{ID: 5, Number: 2},
		Replies: []view.RenderedDiscussionReply{root, nested}, Threads: []view.DiscussionThread{thread},
	}
	render := func(d view.DiscussionDetailData) string {
		var sb strings.Builder
		if err := pages.DiscussionDetail(d).Render(context.Background(), &sb); err != nil {
			t.Fatal(err)
		}
		return sb.String()
	}
	closed := render(data)
	for _, want := range []string{`href="?reply_to=2#reply-box-1"`, `id="reply-box-1"`, `method="post"`, `x-data="{ replying: false, shown: true, parentName: &#34;daisy&#34;, parentID: 1 }"`, `href="#reply-1" x-bind:href=`} {
		if !strings.Contains(closed, want) {
			t.Errorf("closed page lacks %q", want)
		}
	}
	data.ReplyTo = 2
	open := render(data)
	form := open[strings.LastIndex(open[:strings.Index(open, `id="reply-box-1"`)], "<form"):]
	form = form[:strings.Index(form, "</form>")]
	if strings.Contains(form, "x-cloak") || !strings.Contains(form, `name="reply_to" value="2"`) || !strings.Contains(form, ">@yumi </textarea>") {
		t.Errorf("?reply_to=2 does not open the form for yumi's reply:\n%s", form)
	}
	if !strings.Contains(open, `x-data="{ replying: true, shown: true, parentName: &#34;yumi&#34;, parentID: 2 }"`) {
		t.Error("the thread does not start with replying on, naming yumi")
	}
	if !strings.Contains(form, `x-text="parentName" class="font-medium text-foreground hover:underline">yumi</a>`) {
		t.Errorf("the inline form should name the reply it answers:\n%s", form)
	}
}

func TestDiscussionDetail_AnswerIsStatedOnceAndLinked(t *testing.T) {
	answer := view.RenderedDiscussionReply{DiscussionReply: model.DiscussionReply{ID: 7, AuthorName: "daisy", CreatedAt: time.Now(), IsAnswer: true}}
	data := view.DiscussionDetailData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "acme"}},
		Owner:    "acme", RepoName: "widgets", CanWrite: true,
		Discussion: model.Discussion{ID: 5, Number: 2, IsAnswered: true},
		Replies:    []view.RenderedDiscussionReply{answer}, Threads: []view.DiscussionThread{{Root: answer}},
	}
	var sb strings.Builder
	if err := pages.DiscussionDetail(data).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	if strings.Contains(out, "Marked as answer") {
		t.Error("the answer state should not be repeated beside Unmark answer")
	}
	if n := strings.Count(out, ">Answer\n") + strings.Count(out, "</svg> Answer</span>") + strings.Count(out, "</svg>Answer</span>"); n != 1 {
		t.Errorf("want the Answer marker once, got %d", n)
	}
	for _, want := range []string{`href="#reply-7"`, "Jump to answer", "Unmark answer"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestDiscussionDetail_OtherRepliesOfferToReplaceTheAnswer(t *testing.T) {
	answer := view.RenderedDiscussionReply{DiscussionReply: model.DiscussionReply{ID: 7, AuthorName: "daisy", CreatedAt: time.Now(), IsAnswer: true}}
	other := view.RenderedDiscussionReply{DiscussionReply: model.DiscussionReply{ID: 8, AuthorName: "yumi", CreatedAt: time.Now()}}
	page := func(answered bool) string {
		answer.IsAnswer = answered
		return render(t, pages.DiscussionDetail(view.DiscussionDetailData{
			BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "acme"}},
			Owner:    "acme", RepoName: "widgets", CanWrite: true,
			Category:   model.DiscussionCategory{Name: "Q&A"},
			Discussion: model.Discussion{ID: 5, Number: 2, IsAnswered: answered},
			Threads:    []view.DiscussionThread{{Root: answer}, {Root: other}},
		}))
	}
	if out := page(true); strings.Count(out, "Replace answer") != 1 || strings.Contains(out, "Mark as answer") {
		t.Error("with an answer marked, the other reply should offer to replace it")
	}
	if out := page(false); strings.Count(out, "Mark as answer") != 2 || strings.Contains(out, "Replace answer") {
		t.Error("with no answer marked, both replies should offer Mark as answer")
	}
}
