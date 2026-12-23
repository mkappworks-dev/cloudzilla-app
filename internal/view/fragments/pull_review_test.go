package fragments

import (
	"regexp"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestPullChrome_WhoCanReviewOnEveryTab(t *testing.T) {
	const author, other = 1, 2
	for name, tc := range map[string]struct {
		viewer         int64
		canWrite       bool
		state          model.PRState
		draft          bool
		pending        int
		button, dialog bool
	}{
		"writer":                   {other, true, model.PRStateOpen, false, 0, true, true},
		"reader":                   {other, false, model.PRStateOpen, false, 0, false, false},
		"signed out":               {0, false, model.PRStateOpen, false, 0, false, false},
		"author":                   {author, true, model.PRStateOpen, false, 0, false, true},
		"author with a review":     {author, true, model.PRStateOpen, false, 2, true, true},
		"draft":                    {other, true, model.PRStateOpen, true, 0, false, false},
		"merged":                   {other, true, model.PRStateMerged, false, 0, false, false},
		"merged, review unfinised": {other, true, model.PRStateMerged, false, 1, true, true},
	} {
		for _, tab := range []string{"overview", "conversation", "commits", "checks", "files"} {
			d := PullChromeData{
				Active: tab, CanWrite: tc.canWrite, PendingCount: tc.pending,
				Pull: &model.PullRequest{Number: 4, AuthorID: author, State: tc.state, IsDraft: tc.draft},
			}
			if tc.viewer != 0 {
				d.Base = view.BasePage{CurrentUser: &middleware.Claims{UserID: tc.viewer}}
			}
			out := renderChrome(t, d)
			if got := strings.Contains(out, "data-review "); got != tc.button {
				t.Errorf("%s on %s: button = %v, want %v", name, tab, got, tc.button)
			}
			if got := strings.Contains(out, `<dialog id="review-dialog"`) || strings.Contains(out, `id="review-dialog"`); got != tc.dialog {
				t.Errorf("%s on %s: dialog = %v, want %v", name, tab, got, tc.dialog)
			}
		}
	}
}

func TestPullChrome_FilesTabShowsTheChangeOrTheTotal(t *testing.T) {
	tab := func(changed int) string {
		out := renderChrome(t, PullChromeData{Pull: &model.PullRequest{Number: 4}, FilesCount: 9, ChangedFiles: changed})
		link := regexp.MustCompile(`(?s)<a href="[^"]*/files".*?</a>`).FindString(out)
		return strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(link, " ")), " ")
	}
	if got := tab(0); got != "Files changed 9" {
		t.Errorf("nothing new: tab reads %q", got)
	}
	if got := tab(2); got != "Files changed 2 changed" {
		t.Errorf("two files changed since the review: tab reads %q", got)
	}
}
