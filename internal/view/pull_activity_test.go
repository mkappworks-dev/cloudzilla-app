package view

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestPullActivity(t *testing.T) {
	start := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC)
	at := func(minutes int) time.Time { return start.Add(time.Duration(minutes) * time.Minute) }
	ptr := func(minutes int) *time.Time { v := at(minutes); return &v }
	review, pending := int64(7), int64(9)
	src := ActivitySource{
		Pull:   model.PullRequest{CreatedAt: start},
		Author: "ada",
		Events: []model.PullEvent{{Type: model.PullEventLabeled, ActorName: "ada", CreatedAt: at(1)}},
		Reviews: []model.PullReview{
			{ID: review, AuthorName: "bo", State: model.PRReviewDismissed, SubmittedAt: ptr(20), DismissedAt: ptr(25), DismissedBy: "ada", DismissedReason: "reworked"},
			{ID: 8, AuthorName: "cy", State: model.PRReviewRequested, CreatedAt: at(2)},
		},
		Comments: []model.Comment{
			{ID: 1, AuthorName: "cy", Body: "a **bold** question", CreatedAt: at(3), ResolvedAt: ptr(30), ResolvedByName: "ada"},
			{ID: 2, AuthorName: "cy", DeletedAt: ptr(5), CreatedAt: at(4)},
			{ID: 3, AuthorName: "bo", Body: "first pass", ReviewID: &review, ReviewState: model.PRReviewApproved, CreatedAt: at(10)},
		},
		Threads: []model.PullReviewThread{
			{ID: 40, Path: "a.go", Line: 3, ResolvedAt: ptr(31), ResolvedByName: "bo"},
			{ID: 41, Path: "b.go", Line: 4},
		},
		LineComments: []model.PullLineComment{
			{ID: 50, ThreadID: 40, AuthorName: "bo", ReviewID: &review, CreatedAt: at(20)},
			{ID: 51, ThreadID: 40, AuthorName: "ada", Body: "done", CreatedAt: at(28)},
			{ID: 52, ThreadID: 41, AuthorName: "bo", ReviewID: &review, CreatedAt: at(20)},
			{ID: 53, ThreadID: 41, AuthorName: "ada", Body: "HELDBACK", PendingReviewID: &pending, CreatedAt: at(29)},
		},
	}
	var got []string
	for _, it := range PullActivity(src) {
		got = append(got, fmt.Sprintf("%s %s #%s %s%s%s %d%s", it.Kind, it.Actor, it.Anchor, it.Words, it.Place, it.State, it.Started, it.Reason))
	}
	want := []string{
		"resolved bo #thread-40 a.go:3 0",
		"resolved ada #conversation-1 a bold question 0",
		"comment ada #thread-40 done 0",
		"dismissal ada #  0reworked",
		"review bo #thread-40 changes_requested 2",
		"review bo #comment-3 approved 0",
		"comment cy #comment-1 a bold question 0",
		"event ada #  0",
		"opened ada #  0",
	}
	if !slices.Equal(got, want) {
		t.Errorf("activity =\n%q\nwant\n%q", got, want)
	}
}

func TestPullActivity_AClaimedApprovalStaysAnApproval(t *testing.T) {
	submitted, claimed := time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC), time.Date(2026, 5, 2, 9, 0, 0, 0, time.UTC)
	for reason, want := range map[string]model.PRReviewState{
		model.ClaimedAfterApproving:         model.PRReviewApproved,
		model.ClaimedAfterRequestingChanges: model.PRReviewChangesRequested,
	} {
		items := PullActivity(ActivitySource{Reviews: []model.PullReview{
			{ID: 7, AuthorName: "bo", State: model.PRReviewDismissed, SubmittedAt: &submitted, DismissedAt: &claimed, DismissedBy: "bo", DismissedReason: reason},
		}})
		if len(items) != 3 || items[0].Kind != ActivityDismissal || items[1].State != want {
			t.Errorf("%s: %+v, want a dismissal over %s", reason, items, want)
		}
	}
}
