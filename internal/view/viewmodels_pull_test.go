package view

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestReviewThreadsByReview(t *testing.T) {
	r1, r2, pending := int64(1), int64(2), int64(9)
	now := time.Now()
	threads := []model.PullReviewThread{
		{ID: 10, Path: "a.go", Line: 3},
		{ID: 11, Path: "b.go", Line: 4, ResolvedAt: &now},
		{ID: 12, Path: "c.go", Line: 5, OutdatedAt: &now},
	}
	comments := []model.PullLineComment{
		{ID: 1, ThreadID: 10, Body: "first\n\nline", ReviewID: &r1},
		{ID: 2, ThreadID: 10, Body: "reply", ReviewID: &r2},
		{ID: 3, ThreadID: 10, Body: "own pending reply", PendingReviewID: &pending},
		{ID: 4, ThreadID: 11, Body: "```suggestion\nx\n```", ReviewID: &r1},
		{ID: 5, ThreadID: 12, Body: strings.Repeat("é", 200), PendingReviewID: &pending},
	}
	got := ReviewThreadsByReview(threads, comments)

	if len(got[r1]) != 2 || len(got[r2]) != 1 {
		t.Fatalf("grouping = %+v", got)
	}
	a := got[r1][0]
	if a.ID != 10 || a.Replies != 1 || a.Excerpt != "first line" || a.Resolved || a.Outdated {
		t.Errorf("thread 10 = %+v; pending replies must not count", a)
	}
	if b := got[r1][1]; !b.Resolved || b.Excerpt != "Suggested change" || b.Replies != 0 {
		t.Errorf("thread 11 = %+v", b)
	}
	for id, items := range got {
		for _, it := range items {
			if it.ID == 12 {
				t.Errorf("review %d lists a thread holding only pending comments", id)
			}
		}
	}
}

func TestReviewExcerptTruncatesByRune(t *testing.T) {
	got := reviewExcerpt(strings.Repeat("é", 200))
	if want := strings.Repeat("é", reviewExcerptRunes) + "…"; got != want {
		t.Errorf("excerpt = %q", got)
	}
}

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

func TestUnresolvedThreads(t *testing.T) {
	r1, pending := int64(1), int64(9)
	now := time.Now()
	threads := []model.PullReviewThread{
		{ID: 10, Path: "a.go", Line: 3, StartedByID: 7},
		{ID: 11, Path: "b.go", Line: 4, StartedByID: 7, ResolvedAt: &now},
		{ID: 12, Path: "c.go", Line: 5, StartedByID: 8},
		{ID: 13, Path: "d.go", Line: 6, StartedByID: 8, OutdatedAt: &now},
	}
	comments := []model.PullLineComment{
		{ThreadID: 10, AuthorName: "ada", Body: "first", ReviewID: &r1},
		{ThreadID: 10, AuthorName: "bo", Body: "reply"},
		{ThreadID: 10, AuthorName: "cy", Body: "pending reply", PendingReviewID: &pending},
		{ThreadID: 11, AuthorName: "ada", Body: "resolved"},
		{ThreadID: 12, AuthorName: "cy", Body: "only pending", PendingReviewID: &pending},
		{ThreadID: 13, AuthorName: "dee", Body: "outdated"},
	}

	got := UnresolvedThreads(threads, comments, plainViews, ThreadResolvers{ViewerID: 7, PullAuthorID: 99})
	if len(got) != 2 || got[0].ID != 10 || got[1].ID != 13 {
		t.Fatalf("got %+v, want threads 10 and 13: resolved and pending-only threads are not listed", got)
	}
	if a := got[0]; a.Author != "ada" || a.Replies != 1 || a.Excerpt != "first" || a.Path != "a.go" || a.Lines != "3" || !a.CanResolve {
		t.Errorf("thread 10 = %+v; its starter may resolve it and pending replies don't count", a)
	}
	if b := got[1]; !b.Outdated || b.CanResolve {
		t.Errorf("thread 13 = %+v; outdated, and the viewer is neither its starter, the author nor a writer", b)
	}

	for name, r := range map[string]ThreadResolvers{
		"pull author": {ViewerID: 99, PullAuthorID: 99},
		"writer":      {ViewerID: 5, PullAuthorID: 99, CanWrite: true},
	} {
		if got := UnresolvedThreads(threads, comments, plainViews, r); !got[1].CanResolve {
			t.Errorf("%s can't resolve thread 13", name)
		}
	}
	if got := UnresolvedThreads(threads, comments, plainViews, ThreadResolvers{}); got[0].CanResolve || got[1].CanResolve {
		t.Error("an anonymous viewer can resolve a thread")
	}
}

func plainViews(cs []model.PullLineComment) []RenderedLineComment {
	out := make([]RenderedLineComment, len(cs))
	for i, c := range cs {
		out[i] = RenderedLineComment{PullLineComment: c}
	}
	return out
}
