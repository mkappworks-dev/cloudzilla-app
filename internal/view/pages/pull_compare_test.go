package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestPullCompareFragment_DiffWithHiddenLinesRendersWithoutExpanders(t *testing.T) {
	data := &view.PullCompareData{
		Owner: "acme", RepoName: "widgets", Base: "main", HeadLabel: "feature",
		Comparison: &service.Comparison{
			TotalCommits: 1,
			Diff:         &service.PRDiffResult{Files: []service.FileDiff{expandableFile()}},
		},
	}

	out := renderHTML(t, PullCompareFragment(data))

	if strings.Contains(out, "diff-expander") {
		t.Errorf("a pull request that doesn't exist yet has nothing to expand against:\n%s", out)
	}
	for _, header := range []string{"@@ -8,6 +8,7 @@", "@@ -37,7 +38,7 @@"} {
		if !strings.Contains(out, header) {
			t.Errorf("hunk header %q missing:\n%s", header, out)
		}
	}
}
