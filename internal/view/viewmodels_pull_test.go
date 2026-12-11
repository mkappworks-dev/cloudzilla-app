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
