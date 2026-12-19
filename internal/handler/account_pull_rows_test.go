package handler

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/listquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func TestAccountPullRows(t *testing.T) {
	pulls := []store.PullListItem{
		{ID: 1, Number: 1, Title: "ready", State: "open", RepoFullName: "a/r", HeadBranch: "feat/x", BaseBranch: "main"},
		{ID: 2, Number: 2, Title: "wip", State: "open", IsDraft: true, RepoFullName: "a/r"},
		{ID: 3, Number: 3, Title: "gated", State: "open", RepoFullName: "a/r"},
		{ID: 4, Number: 4, Title: "done", State: "merged", RepoFullName: "a/r"},
	}
	states := map[int64]string{1: "approved", 2: "approved", 3: "required", 4: "approved"}
	rows := accountPullRows(pulls, "open", "", nil, nil, nil, nil, states, nil)

	if r := rows[0]; r.OwnerName != "a" || r.RepoName != "r" || !r.ShowRepo || r.HeadBranch != "feat/x" || r.BaseBranch != "main" || r.ReviewState != "approved" || !r.HideState {
		t.Errorf("open row = %+v", r)
	}
	if r := rows[1]; r.State != "draft" || r.ReviewState != "" || r.HideState {
		t.Errorf("a draft shows Draft and no review state: %+v", r)
	}
	if rows[2].ReviewState != "" {
		t.Errorf("review required depends on branch rules this list doesn't load: %+v", rows[2])
	}
	if rows[3].ReviewState != "" {
		t.Errorf("a merged pull request has no review state to show: %+v", rows[3])
	}
}

func TestAccountPullTime_NamesTheMomentTheSortShows(t *testing.T) {
	now := time.Now()
	pr := store.PullListItem{CreatedAt: now.Add(-3 * 24 * time.Hour), UpdatedAt: now.Add(-11 * time.Minute)}
	if got := accountPullTime("", pr); !strings.HasPrefix(got, "opened ") || strings.Contains(got, "minutes") {
		t.Errorf("newest first shows the opening: %q", got)
	}
	if got := accountPullTime("updated", pr); !strings.HasPrefix(got, "updated ") || !strings.Contains(got, "11 minutes") {
		t.Errorf("sorted by update shows the update: %q", got)
	}
}

func TestAccountPullRows_ReadyHidesTheOpenBadgeButKeepsMarkers(t *testing.T) {
	pulls := []store.PullListItem{{ID: 1, Number: 1, Title: "blocked", State: "open", RepoFullName: "a/r"}}
	markers := map[int64]service.RowMarkers{1: {HasConflicts: true}}
	rows := accountPullRows(pulls, "ready", "", nil, nil, nil, nil, map[int64]string{1: "changes_requested"}, markers)

	if r := rows[0]; !r.HideState || !r.Conflicts || r.ReviewState != "changes_requested" {
		t.Errorf("ready row = %+v", r)
	}
}

func TestAccountFilterData_ReadyChipSaysReadyForReview(t *testing.T) {
	d := accountFilterData("/pulls", "pull request", true, listquery.Parse("is:ready"), 1, nil, nil)
	if len(d.Chips) == 0 || d.Chips[0].Label != "Ready for review" {
		t.Errorf("chips = %+v", d.Chips)
	}
}
