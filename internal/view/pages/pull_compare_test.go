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

func TestPullCompareFragment_EachBlockedStateSaysItOnceAndKeepsTheButtonsShort(t *testing.T) {
	base := view.PullCompareData{Owner: "acme", RepoName: "widgets", Base: "main", HeadLabel: "feature"}
	failed, missing, empty := base, base, base
	failed.ListFailed = true
	missing.Missing = "gone"
	empty.Comparison = &service.Comparison{TotalCommits: 0}

	for name, data := range map[string]view.PullCompareData{"list failed": failed, "missing": missing, "no commits": empty} {
		d := data
		out := renderHTML(t, PullCompareFragment(&d))
		if strings.Contains(out, "Comparing ") {
			t.Errorf("%s: the comparing line repeats a state the summary already explains:\n%s", name, out)
		}
		if got := pullCompareReason(&d); got != "Fix the branches above" {
			t.Errorf("%s: button reason = %q", name, got)
		}
	}

	out := renderHTML(t, PullCompareFragment(&failed))
	for _, want := range []string{"Couldn&#39;t list branches, try again.", ">Retry<", `hx-get="/acme/widgets/pulls/new/compare"`, `hx-include="#base_branch, #head_branch, #head_repo"`} {
		if !strings.Contains(out, want) {
			t.Errorf("listing failure misses %q:\n%s", want, out)
		}
	}
	if strings.Contains(renderHTML(t, PullCompareFragment(&missing)), ">Retry<") {
		t.Error("a missing branch can't be fixed by retrying")
	}
}

func TestPullNew_EmptyRepositoryLinksToPushInstructions(t *testing.T) {
	out := renderHTML(t, PullNew(view.PullNewData{Owner: "acme", RepoName: "widgets"}))
	if !strings.Contains(out, `href="/acme/widgets"`) || !strings.Contains(out, "See push instructions") {
		t.Errorf("the empty-repository card needs a way forward:\n%s", out)
	}
}

func TestPullNew_RejectedSubmitIsNotRepeatedByTheSummary(t *testing.T) {
	data := view.PullNewData{Error: "Pick a base and head branch that exist.", Preview: &view.PullCompareData{Missing: "gone"}}
	if !pullNewErrorShown(data) {
		t.Error("with no branches the form and its summary aren't drawn, so the alert is the only message")
	}
	data.Branches = []service.BranchInfo{{Name: "main"}}
	if pullNewErrorShown(data) {
		t.Error("the summary already names the missing branch")
	}
	data.Preview = &view.PullCompareData{Comparison: &service.Comparison{TotalCommits: 1}}
	if !pullNewErrorShown(data) {
		t.Error("an error the summary doesn't cover must show")
	}
}
