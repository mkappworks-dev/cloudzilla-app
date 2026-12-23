package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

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
