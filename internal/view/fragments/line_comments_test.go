package fragments

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func threadData(comments ...view.RenderedLineComment) view.ThreadFragData {
	return view.ThreadFragData{
		Owner: "o", RepoName: "r", PullNumber: 3, PullOpen: true,
		Thread: view.RenderedThread{
			PullReviewThread: model.PullReviewThread{ID: 9, Path: "a.go", DiffSide: "right", Line: 3, StartedByName: "yumi"},
			Comments:         comments,
		},
	}
}

func TestLineThread_AuthorAvatarUsesSharedInitialsAndUploadedImage(t *testing.T) {
	const key = "avatars/user/7/" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef.png"
	data := threadData(
		view.RenderedLineComment{PullLineComment: model.PullLineComment{AuthorName: "yumi"}, BodyHTML: "<p>nit</p>"},
		view.RenderedLineComment{PullLineComment: model.PullLineComment{AuthorName: "daisy"}, BodyHTML: "<p>ok</p>"},
	)
	ctx := components.WithAvatarKeys(context.Background(), map[string]string{"daisy": key})
	var buf bytes.Buffer
	if err := LineThread(data).Render(ctx, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{">Y</span>", ">D</span>", `src="/` + key + `"`} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q in %s", want, out)
		}
	}
}

func suggestionData(c model.PullLineComment, canWrite, open bool) view.ThreadFragData {
	c.IsSuggestion, c.SuggestionBody, c.DiffSide, c.Line, c.ID, c.AuthorName = true, "if ok {", "right", 80, 5, "yumi"
	d := threadData(view.RenderedLineComment{PullLineComment: c, BodyHTML: "<p>use the helper</p>", Original: "if !ok {", HasOriginal: true})
	d.CanWrite, d.PullOpen = canWrite, open
	return d
}

func renderLineThread(t *testing.T, d view.ThreadFragData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := LineThread(d).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestLineThread_OpenThreadOffersReplyAndResolveToWhoMay(t *testing.T) {
	c := view.RenderedLineComment{PullLineComment: model.PullLineComment{ID: 1, AuthorName: "yumi"}, BodyHTML: "<p>nit</p>"}
	d := threadData(c)
	out := renderLineThread(t, d)
	for _, bad := range []string{"Reply…", "Resolve", `name="thread_id"`} {
		if strings.Contains(out, bad) {
			t.Errorf("a signed-out reader must not see %q: %s", bad, out)
		}
	}

	d.CanReply, d.CanResolve = true, true
	out = renderLineThread(t, d)
	for _, want := range []string{`name="thread_id" value="9"`, "Reply…", "/pulls/3/review_threads/9/resolve", "Resolve conversation</button>", `id="thread-9"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}

	d.PullOpen = false
	if out := renderLineThread(t, d); strings.Contains(out, "Reply…") || !strings.Contains(out, "/review_threads/9/resolve") {
		t.Errorf("a closed pull request takes no replies but can still resolve: %s", out)
	}
}

func TestLineThread_ResolvedThreadCollapsesToOneLineNamingTheResolver(t *testing.T) {
	d := threadData(
		view.RenderedLineComment{PullLineComment: model.PullLineComment{AuthorName: "yumi"}, BodyHTML: "<p>one</p>"},
		view.RenderedLineComment{PullLineComment: model.PullLineComment{AuthorName: "daisy"}, BodyHTML: "<p>two</p>"},
	)
	at := time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)
	d.Thread.ResolvedAt, d.Thread.ResolvedByName = &at, "malith"
	d.CanResolve = true

	out := renderLineThread(t, d)
	for _, want := range []string{"malith", "resolved a thread by", "yumi", "2 comments", ">Show</button>", "min-h-6 items-center", `x-data="{ open: false, replying: false, linked: false }"`, "/review_threads/9/unresolve", "Unresolve conversation</button>", `data-thread-state="resolved"`, "Resolved by malith"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}

	d.Expanded = true
	if out := renderLineThread(t, d); !strings.Contains(out, `open: true`) {
		t.Errorf("an expanded resolved thread must start open: %s", out)
	}
}

func TestLineThread_LinkedThreadRevealsItself(t *testing.T) {
	out := renderLineThread(t, threadData(view.RenderedLineComment{BodyHTML: "<p>nit</p>"}))
	if !strings.Contains(out, "location.hash === &#39;#thread-9&#39;") {
		t.Errorf("want the thread to open when #thread-9 is the hash: %s", out)
	}
}

func TestLineThread_PendingSuggestionShowsDiffAndApply(t *testing.T) {
	out := renderLineThread(t, suggestionData(model.PullLineComment{}, true, true))
	for _, want := range []string{"Suggested change", "-if !ok {", "+if ok {", "Apply suggestion", "/pulls/3/line_comments/5/apply"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

func TestLineThread_SuggestionHasNoApplyWithoutWriteAccessOrOnClosedPull(t *testing.T) {
	for name, d := range map[string]view.ThreadFragData{
		"read-only": suggestionData(model.PullLineComment{}, false, true),
		"closed":    suggestionData(model.PullLineComment{}, true, false),
	} {
		if out := renderLineThread(t, d); strings.Contains(out, "Apply suggestion") || !strings.Contains(out, "+if ok {") {
			t.Errorf("%s: want the suggestion without an Apply button: %s", name, out)
		}
	}
}

func TestLineThread_AppliedSuggestionNamesTheCommit(t *testing.T) {
	at := time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)
	out := renderLineThread(t, suggestionData(model.PullLineComment{AppliedAt: &at, AppliedSHA: "4e1c0d2aaaaaaaa", AppliedBy: "daisy"}, true, true))
	for _, want := range []string{">Applied<", "daisy", "applied this in", `href="/o/r/commit/4e1c0d2aaaaaaaa"`, ">4e1c0d2<"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	if strings.Contains(out, "Apply suggestion") {
		t.Error("an applied suggestion must not offer Apply")
	}
}

func TestLineThread_CommentMenuOffersEditToTheAuthorAndDeleteToAuthorOrWriter(t *testing.T) {
	c := view.RenderedLineComment{PullLineComment: model.PullLineComment{ID: 4, AuthorID: 7, AuthorName: "yumi", Body: "nit"}, BodyHTML: "<p>nit</p>"}
	cases := []struct {
		name               string
		viewerID           int64
		canWrite           bool
		wantEdit, wantDele bool
	}{
		{"author", 7, false, true, true},
		{"writer", 8, true, false, true},
		{"other reader", 8, false, false, false},
		{"signed out", 0, false, false, false},
	}
	for _, tc := range cases {
		d := threadData(c)
		d.ViewerID, d.CanWrite = tc.viewerID, tc.canWrite
		out := renderLineThread(t, d)
		if got := strings.Contains(out, `hx-patch=`); got != tc.wantEdit {
			t.Errorf("%s: Edit shown = %v, want %v", tc.name, got, tc.wantEdit)
		}
		if got := strings.Contains(out, "Delete comment"); got != tc.wantDele {
			t.Errorf("%s: Delete shown = %v, want %v", tc.name, got, tc.wantDele)
		}
		if !strings.Contains(out, `aria-label="Comment actions"`) || !strings.Contains(out, "Copy link") || !strings.Contains(out, "#thread-9") {
			t.Errorf("%s: every viewer gets the menu with Copy link: %s", tc.name, out)
		}
		if strings.Contains(out, "&times;") || strings.Contains(out, ">×<") {
			t.Errorf("%s: a bare x remains: %s", tc.name, out)
		}
	}
}

func TestLineThread_DeleteAsksNamingTheFileAndLine(t *testing.T) {
	c := view.RenderedLineComment{PullLineComment: model.PullLineComment{ID: 4, AuthorID: 7, AuthorName: "yumi"}}
	d := threadData(c)
	d.ViewerID = 7
	out := renderLineThread(t, d)
	for _, want := range []string{`hx-confirm="yumi’s comment on a.go:3 is removed for everyone. It is the only one, so the conversation goes with it."`, `data-confirm-title="Delete this comment?"`, `data-confirm-danger`, `hx-delete="/api/v1/repos/o/r/pulls/3/line_comments/4"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
}

func TestLineThread_QuoteReplyLeavesTheSuggestionOut(t *testing.T) {
	c := view.RenderedLineComment{PullLineComment: model.PullLineComment{ID: 4, AuthorID: 7, AuthorName: "yumi",
		Body: "Clearer name?\n\n```suggestion\nretryDelay\n```", IsSuggestion: true}}
	d := threadData(c)
	if out := renderLineThread(t, d); strings.Contains(out, "Quote reply") {
		t.Error("a viewer who can't reply is offered Quote reply")
	}
	d.CanReply = true
	if out := renderLineThread(t, d); !strings.Contains(out, `data-quote="Clearer name?"`) {
		t.Errorf("want the comment quoted without its suggestion, in %s", out)
	}
}

func TestLineThread_NamesItsFileAndLineWhenLinkedOrDetached(t *testing.T) {
	d := threadData(view.RenderedLineComment{PullLineComment: model.PullLineComment{AuthorName: "yumi"}, BodyHTML: "<p>one</p>"})
	d.Thread.Path, d.Thread.Line = "internal/view/a.go", 12
	const place = `<span>internal/</span><span>view/</span><span>a.go:12</span>`

	linked := renderLineThread(t, d)
	if !strings.Contains(linked, place) || !strings.Contains(linked, `x-show="linked"`) {
		t.Errorf("a linked thread doesn't name its place: %s", linked)
	}
	d.Thread.Detached = true
	if out := renderLineThread(t, d); strings.Contains(out, `x-show="linked"`) {
		t.Error("a detached thread names its place only when linked")
	}
}
