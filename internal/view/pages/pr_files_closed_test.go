package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestPullFiles_ClosedPullRequestDropsTheUnresolvedCount(t *testing.T) {
	data := filesData(nil)
	data.Diff = &service.PRDiffResult{Files: []service.FileDiff{modifiedFile("a.go")}}
	data.Unresolved = 1
	if out := renderHTML(t, pullFilesBody(data)); !strings.Contains(out, "unresolved-summary") {
		t.Fatalf("an open pull request should show its unresolved count: %s", out)
	}

	data.Pull.State = model.PRStateClosed
	if out := renderHTML(t, pullFilesBody(data)); strings.Contains(out, "unresolved-summary") {
		t.Errorf("a closed pull request still shows its unresolved count: %s", out)
	}
}
