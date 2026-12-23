package view

import (
	"cmp"
	"slices"
	"strconv"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

type ActivityKind string

const (
	ActivityEvent     ActivityKind = "event"
	ActivityComment   ActivityKind = "comment"
	ActivityReview    ActivityKind = "review"
	ActivityDismissal ActivityKind = "dismissal"
	ActivityResolved  ActivityKind = "resolved"
	ActivityOpened    ActivityKind = "opened"
)

// ActivityItem is one line of a pull request's Activity.
type ActivityItem struct {
	Kind  ActivityKind
	At    time.Time
	Actor string
	// Anchor names the card on the Conversation tab; empty for a line that has none.
	Anchor string
	Words  string
	Event  model.PullEvent
	// Place is where on the code a resolved conversation stands; empty for a general one.
	Place string

	State   model.PRReviewState
	Summary bool
	// Started counts the conversations a review started.
	Started int

	Reviewer string
	Reason   string
}

type ActivitySource struct {
	Pull     model.PullRequest
	Author   string
	Events   []model.PullEvent
	Reviews  []model.PullReview
	Comments []model.Comment
	// Threads and LineComments must already be filtered for the viewer; pending comments are skipped here.
	Threads      []model.PullReviewThread
	LineComments []model.PullLineComment
}

// A review and everything published with it are written in one transaction, so they share its time. That tells one
// person's reviews apart although they share a row.
type submission struct{ review, at int64 }

// PullActivity is newest first.
func PullActivity(src ActivitySource) []ActivityItem {
	items := make([]ActivityItem, 0, len(src.Events)+len(src.Reviews)+len(src.Comments))
	for _, e := range src.Events {
		items = append(items, ActivityItem{Kind: ActivityEvent, At: e.CreatedAt, Actor: e.ActorName, Event: e})
	}
	items = append(items, reviewActivity(src)...)
	items = append(items, commentActivity(src)...)
	items = append(items, resolvedActivity(src)...)
	slices.SortStableFunc(items, func(a, b ActivityItem) int { return cmp.Compare(a.At.UnixMicro(), b.At.UnixMicro()) })
	slices.Reverse(items)
	return append(items, ActivityItem{Kind: ActivityOpened, At: src.Pull.CreatedAt, Actor: src.Author})
}

func reviewActivity(src ActivitySource) []ActivityItem {
	var order []submission
	byKey := map[submission]*ActivityItem{}
	at := func(reviewID int64, when time.Time, author string) *ActivityItem {
		key := submission{reviewID, when.UnixMicro()}
		if byKey[key] == nil {
			order = append(order, key)
			byKey[key] = &ActivityItem{Kind: ActivityReview, At: when, Actor: author, State: model.PRReviewCommented}
		}
		return byKey[key]
	}
	var out []ActivityItem
	for _, r := range src.Reviews {
		if r.State == model.PRReviewRequested {
			continue
		}
		it := at(r.ID, r.Date(), r.AuthorName)
		if r.State != model.PRReviewDismissed {
			it.State = r.State
			continue
		}
		// Only a request for changes can be dismissed.
		it.State = model.PRReviewChangesRequested
		dismissed := ActivityItem{Kind: ActivityDismissal, At: r.UpdatedAt, Actor: r.DismissedBy, Reviewer: r.AuthorName, Reason: r.DismissedReason}
		if r.DismissedAt != nil {
			dismissed.At = *r.DismissedAt
		}
		out = append(out, dismissed)
	}
	for _, c := range src.Comments {
		if !c.IsReviewSummary() {
			continue
		}
		var reviewID int64
		if c.ReviewID != nil {
			reviewID = *c.ReviewID
		}
		it := at(reviewID, c.CreatedAt, c.AuthorName)
		it.State, it.Summary, it.Anchor = c.ReviewState, true, commentAnchor(c.ID)
	}
	started := map[int64]bool{}
	for _, c := range src.LineComments {
		if c.IsPending() {
			continue
		}
		first := !started[c.ThreadID]
		started[c.ThreadID] = true
		if c.ReviewID == nil {
			continue
		}
		it := at(*c.ReviewID, c.CreatedAt, c.AuthorName)
		if it.Anchor == "" {
			it.Anchor = ThreadDOMID(c.ThreadID)
		}
		if first {
			it.Started++
		}
	}
	for _, key := range order {
		out = append(out, *byKey[key])
	}
	return out
}

func commentActivity(src ActivitySource) []ActivityItem {
	var out []ActivityItem
	for _, c := range src.Comments {
		if c.DeletedAt == nil && !c.IsReviewSummary() {
			out = append(out, ActivityItem{Kind: ActivityComment, At: c.CreatedAt, Actor: c.AuthorName, Anchor: commentAnchor(c.ID), Words: activityWords(c.Body)})
		}
	}
	for _, c := range src.LineComments {
		if !c.IsPending() && c.ReviewID == nil {
			out = append(out, ActivityItem{Kind: ActivityComment, At: c.CreatedAt, Actor: c.AuthorName, Anchor: ThreadDOMID(c.ThreadID), Words: activityWords(service.WithoutSuggestion(c.Body))})
		}
	}
	return out
}

func resolvedActivity(src ActivitySource) []ActivityItem {
	var out []ActivityItem
	for _, c := range src.Comments {
		if c.ResolvedAt != nil {
			out = append(out, ActivityItem{Kind: ActivityResolved, At: *c.ResolvedAt, Actor: c.ResolvedByName, Anchor: ConversationDOMID(c.ID), Words: activityWords(c.Body)})
		}
	}
	for _, t := range src.Threads {
		// Only a thread with a published comment can be resolved.
		if t.Resolved() {
			out = append(out, ActivityItem{Kind: ActivityResolved, At: *t.ResolvedAt, Actor: t.ResolvedByName, Anchor: ThreadDOMID(t.ID), Place: t.Path + ":" + LinesLabel(t.StartLine, t.Line)})
		}
	}
	return out
}

func commentAnchor(id int64) string { return "comment-" + strconv.FormatInt(id, 10) }

const activityRunes = 80

func activityWords(body string) string { return excerpt(body, activityRunes) }
