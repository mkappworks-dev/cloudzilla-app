package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestFilesReviewButton_HiddenFromTheAuthorUnlessAReviewIsPending(t *testing.T) {
	data := filesData(nil)
	data.Pull.AuthorID = data.CurrentUser.UserID

	if out := renderHTML(t, FilesReviewButton(data.BasePage, *data.Pull, true, 0)); strings.Contains(out, "<button") {
		t.Errorf("an author can't approve their own pull request, so no Review changes: %s", out)
	}
	if out := renderHTML(t, FilesReviewButton(data.BasePage, *data.Pull, true, 2)); !strings.Contains(out, "<button") {
		t.Errorf("an author with a pending review must be able to finish it")
	}

	data.Pull.AuthorID = data.CurrentUser.UserID + 1
	if out := renderHTML(t, FilesReviewButton(data.BasePage, *data.Pull, true, 0)); !strings.Contains(out, "<button") {
		t.Errorf("another writer keeps Review changes")
	}
}

func TestPRFileDiff_ShowsBothGuttersAndHidesEmptyStats(t *testing.T) {
	f := modifiedFile("src/app.go")
	out := renderHTML(t, prFileDiff(filesData(nil), f))
	if got := strings.Count(out, "w-12 min-w-12"); got != 2*len(f.Hunks[0].Lines) {
		t.Errorf("gutter cells = %d, want an old and a new one per row", got)
	}

	added := service.FileDiff{NewPath: "a.txt", IsNew: true, Added: 3, Hunks: modifiedFile("a.txt").Hunks}
	data := filesData(nil)
	data.Diff = &service.PRDiffResult{Files: []service.FileDiff{added}, TotalAdded: 3}
	data.Pull = &model.PullRequest{Number: 7, State: model.PRStateOpen}
	out = renderHTML(t, pullFilesBody(data))
	if strings.Contains(out, "−0") || strings.Contains(out, "-0<") {
		t.Errorf("an empty deletion count is noise: %s", out)
	}
}
