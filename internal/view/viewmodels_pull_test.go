package view

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestCountUnresolved_SkipsResolvedAndPendingOnlyThreads(t *testing.T) {
	now := time.Now()
	pendingID := int64(9)
	threads := []model.PullReviewThread{
		{ID: 1, Path: "a.go"},
		{ID: 2, Path: "a.go", ResolvedAt: &now},
		{ID: 3, Path: "b.go"},
		{ID: 4, Path: "b.go"},
	}
	comments := []model.PullLineComment{
		{ThreadID: 1},
		{ThreadID: 2},
		{ThreadID: 3, PendingReviewID: &pendingID},
		{ThreadID: 4, PendingReviewID: &pendingID},
		{ThreadID: 4},
	}
	byPath, total := CountUnresolved(threads, comments)
	if total != 2 || byPath["a.go"] != 1 || byPath["b.go"] != 1 {
		t.Errorf("CountUnresolved = %v, %d; want a.go 1, b.go 1 (thread 4 has a published reply), total 2", byPath, total)
	}
}

func TestThreadConversations(t *testing.T) {
	pending := int64(9)
	now := time.Now()
	threads := []model.PullReviewThread{
		{ID: 10, Path: "a.go", Line: 3, StartedByID: 7},
		{ID: 11, Path: "b.go", Line: 4, StartedByID: 7, ResolvedAt: &now},
		{ID: 12, Path: "c.go", Line: 5, StartedByID: 8},
		{ID: 13, Path: "d.go", Line: 6, StartedByID: 8},
	}
	comments := []model.PullLineComment{
		{ThreadID: 10, Body: "first"},
		{ThreadID: 10, Body: "pending reply", PendingReviewID: &pending},
		{ThreadID: 10, Body: "reply"},
		{ThreadID: 11, Body: "resolved"},
		{ThreadID: 12, Body: "only pending", PendingReviewID: &pending},
		{ThreadID: 13, Body: "another"},
	}
	list := func(who ThreadResolvers) []ThreadConversation {
		return ThreadConversations(threads, comments, plainViews, ConversationViewer{ThreadResolvers: who})
	}

	got := list(ThreadResolvers{ViewerID: 7, PullAuthorID: 99})
	if len(got) != 3 || got[0].ID != 10 || got[1].ID != 11 || got[2].ID != 13 {
		t.Fatalf("got %+v, want threads 10, 11 and 13: one with only pending comments is not listed", got)
	}
	if cs := got[0].Comments; len(cs) != 2 || cs[0].Body != "first" || cs[1].Body != "reply" {
		t.Errorf("thread 10 = %+v, want its two published comments", cs)
	}
	if c := (ConversationList{Code: got}).Counts(); c.Total != 3 || c.Unresolved != 2 || c.UnresolvedOnCode != 2 {
		t.Errorf("counts = %+v", c)
	}
	for name, tc := range map[string]struct {
		who  ThreadResolvers
		want [2]bool
	}{
		"its starter":     {ThreadResolvers{ViewerID: 7, PullAuthorID: 99}, [2]bool{true, false}},
		"the pull author": {ThreadResolvers{ViewerID: 99, PullAuthorID: 99}, [2]bool{true, true}},
		"a writer":        {ThreadResolvers{ViewerID: 5, PullAuthorID: 99, CanWrite: true}, [2]bool{true, true}},
		"signed out":      {ThreadResolvers{}, [2]bool{}},
	} {
		if l := list(tc.who); l[0].MayResolve() != tc.want[0] || l[2].MayResolve() != tc.want[1] {
			t.Errorf("%s may resolve 10, 13 = %v, %v; want %v", name, l[0].MayResolve(), l[2].MayResolve(), tc.want)
		}
	}
}

func TestOpeningWords(t *testing.T) {
	if got := OpeningWords("## Plan\n\nRun `make` **now**"); got != "Plan Run make now" {
		t.Errorf("got %q", got)
	}
	if got := []rune(OpeningWords(strings.Repeat("é", 500))); len(got) != openingRunes+1 || got[openingRunes] != '…' {
		t.Errorf("%d runes, want %d and an ellipsis", len(got), openingRunes)
	}
}

func plainViews(cs []model.PullLineComment) []RenderedLineComment {
	out := make([]RenderedLineComment, len(cs))
	for i, c := range cs {
		out[i] = RenderedLineComment{PullLineComment: c}
	}
	return out
}

func TestSetSnippet_SuggestionReplacesTheCodeItWasWrittenOn(t *testing.T) {
	now := time.Now()
	lines := []service.SnippetLine{{Num: 7, Text: "above"}, {Num: 8, Text: "then a"}, {Num: 9, Text: "then b"}}
	for name, tc := range map[string]struct {
		start    int
		outdated *time.Time
		want     string
	}{
		"covered":          {8, &now, "then a\nthen b"},
		"longer, outdated": {2, &now, ""},
		"longer, current":  {2, nil, "at the head"},
	} {
		c := ThreadConversation{PullReviewThread: model.PullReviewThread{StartLine: tc.start, Line: 9, OutdatedAt: tc.outdated}}
		c.Comments = []RenderedLineComment{{PullLineComment: model.PullLineComment{IsSuggestion: true, DiffSide: "right"}, Original: "at the head", HasOriginal: true}}
		c.SetSnippet(lines)
		if got := c.Comments[0]; got.Original != tc.want || got.HasOriginal != (tc.want != "") {
			t.Errorf("%s: original = %q, %v; want %q", name, got.Original, got.HasOriginal, tc.want)
		}
	}
}
