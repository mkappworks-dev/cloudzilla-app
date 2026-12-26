package pages

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func sidebarData(viewer int64, canWrite bool) view.PullDetailData {
	data := view.PullDetailData{
		Owner: "o", RepoName: "r", CanWrite: canWrite,
		Pull: model.PullRequest{Number: 5, State: model.PRStateOpen, AuthorID: 1, HeadSHA: "new"},
	}
	data.FilesCount = 4
	if viewer != 0 {
		data.CurrentUser = &middleware.Claims{UserID: viewer, Username: "someone"}
	}
	return data
}

func TestNeedsALook_OwnReviewRow(t *testing.T) {
	since := func(known bool, changes ...service.ReviewChange) func(*view.PullDetailData) {
		at := time.Date(2026, 5, 13, 0, 0, 0, 0, time.UTC)
		return func(d *view.PullDetailData) {
			d.SinceReview = &view.SinceReview{ReviewedAt: at, Known: known, Changes: changes}
		}
	}
	all := []string{"4 files to review", "up to date", "1 changed file", "?show=changed", "The branch changed since your review", "2 pending comments"}
	for name, tc := range map[string]struct {
		viewer   int64
		canWrite bool
		set      func(*view.PullDetailData)
		want     []string
	}{
		"not reviewed":     {2, true, nil, []string{"4 files to review"}},
		"up to date":       {2, true, since(true), []string{"up to date"}},
		"changed":          {2, true, since(true, service.ReviewChange{Path: "a.go"}), []string{"1 changed file", "?show=changed"}},
		"unreadable":       {2, true, since(false), []string{"The branch changed since your review"}},
		"pending":          {2, true, func(d *view.PullDetailData) { d.PendingCount = 2 }, []string{"2 pending comments"}},
		"draft":            {2, true, func(d *view.PullDetailData) { d.Pull.IsDraft = true }, []string{"4 files to review"}},
		"merged":           {2, true, func(d *view.PullDetailData) { d.Pull.State = model.PRStateMerged }, nil},
		"author":           {1, true, nil, nil},
		"author's pending": {1, true, func(d *view.PullDetailData) { d.PendingCount = 2 }, []string{"2 pending comments"}},
		"reader":           {3, false, nil, nil},
		"signed out":       {0, false, nil, nil},
	} {
		data := sidebarData(tc.viewer, tc.canWrite)
		if tc.set != nil {
			tc.set(&data)
		}
		html := renderHTML(t, needsALook(data, false))
		for _, text := range all {
			want := false
			for _, w := range tc.want {
				want = want || w == text
			}
			if got := strings.Contains(html, text); got != want {
				t.Errorf("%s: %q shown = %v, want %v", name, text, got, want)
			}
		}
	}
}

func TestLookComments(t *testing.T) {
	last := time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		n           model.ConversationCounts
		live        bool
		title, note string
	}{
		{model.ConversationCounts{}, true, "No comments yet", "Start a conversation"},
		{model.ConversationCounts{Total: 7, Unresolved: 5, UnresolvedOnCode: 2, LastCommentAt: last}, true, "5 unresolved, 2 on code", "Last comment May 15, 2026"},
		{model.ConversationCounts{Total: 7, Unresolved: 1, LastCommentAt: last}, true, "1 unresolved", "Last comment May 15, 2026"},
		{model.ConversationCounts{Total: 7, LastCommentAt: last}, true, "All resolved", "Last comment May 15, 2026"},
		{model.ConversationCounts{Total: 7, Unresolved: 5, LastCommentAt: last}, false, "7 comments and reviews", "Last comment May 15, 2026"},
	} {
		if title, note := lookComments(tc.n, tc.live); title != tc.title || note != tc.note {
			t.Errorf("%+v live %v = %q, %q; want %q, %q", tc.n, tc.live, title, note, tc.title, tc.note)
		}
	}
}

func TestReviewerRows_WhoStandsInTheWayFirst(t *testing.T) {
	rows := reviewerRows(view.PullDetailData{
		TeamRequests: []model.PullTeamReview{{Slug: "done", Reviewed: true}, {Slug: "asked"}},
		Reviews: []model.PullReview{
			{AuthorName: "approver", State: model.PRReviewApproved}, {AuthorName: "commenter", State: model.PRReviewCommented},
			{AuthorName: "waiting", State: model.PRReviewRequested}, {AuthorName: "blocker", State: model.PRReviewChangesRequested},
		},
	})
	var got []string
	for _, r := range rows {
		if r.Team != nil {
			got = append(got, r.Team.Slug)
		} else {
			got = append(got, r.Name)
		}
	}
	if s := strings.Join(got, " "); s != "blocker asked waiting done approver commenter" {
		t.Errorf("order = %s", s)
	}
}

func TestPullSidebar_ConversationKeepsThePeople(t *testing.T) {
	data := sidebarData(2, true)
	overview, conversation := renderHTML(t, pullSidebar(data, false)), renderHTML(t, pullSidebar(data, true))
	for _, both := range []string{"What needs a look", ">Reviewers", ">Participants", "thread-subscription"} {
		if !strings.Contains(overview, both) || !strings.Contains(conversation, both) {
			t.Errorf("want %q on both tabs", both)
		}
	}
	for _, one := range []string{">Assignees", ">Labels", ">Milestone", ">Linked issues", "Convert to draft", `href="/o/r/pulls/5/conversation"`} {
		if !strings.Contains(overview, one) || strings.Contains(conversation, one) {
			t.Errorf("want %q on Overview alone", one)
		}
	}
}

func TestReviewerRows_LeaveOutAMatchedAuthorsVerdict(t *testing.T) {
	names := func(state model.PRState, verdict model.PRReviewState) int {
		return len(reviewerRows(view.PullDetailData{
			Pull:    model.PullRequest{AuthorID: 1, ImportedAccountID: 7, State: state},
			Reviews: []model.PullReview{{AuthorID: 7, AuthorName: "carol", State: verdict}, {AuthorID: 1, AuthorName: "octo@h.test", State: model.PRReviewApproved}},
		}))
	}
	for _, tc := range []struct {
		state   model.PRState
		verdict model.PRReviewState
		want    int
	}{
		{model.PRStateOpen, model.PRReviewApproved, 1},
		{model.PRStateOpen, model.PRReviewChangesRequested, 1},
		{model.PRStateOpen, model.PRReviewCommented, 2},
		{model.PRStateOpen, model.PRReviewDismissed, 2},
		{model.PRStateMerged, model.PRReviewApproved, 2},
	} {
		if got := names(tc.state, tc.verdict); got != tc.want {
			t.Errorf("%s, %s: %d rows, want %d", tc.state, tc.verdict, got, tc.want)
		}
	}
}
