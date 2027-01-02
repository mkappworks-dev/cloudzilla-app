package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestCompare_BaseRepositoryKeepsItsFullNameInTheTitleWhenTruncated(t *testing.T) {
	out := renderHTML(t, Compare(view.ComparePageData{Owner: "beatriz-fischer", RepoName: "brave-relay", Base: "main"}))

	want := `title="beatriz-fischer/brave-relay"><span class="truncate">beatriz-fischer/brave-relay</span>`
	if !strings.Contains(out, want) {
		t.Errorf("base repository field lacks a truncating name with a title:\n%s", out)
	}
}

func TestCompare_HeadSelectStartsEmptyUntilChosen(t *testing.T) {
	branches := []service.BranchInfo{{Name: "chore/draft"}, {Name: "main"}}
	out := renderHTML(t, Compare(view.ComparePageData{Owner: "o", RepoName: "r", Base: "main", BaseBranches: branches, HeadBranches: branches, HeadRepoChoices: []string{"o/r"}}))
	if !strings.Contains(out, `<option value="" selected disabled>Choose a branch</option>`) {
		t.Errorf("head select lacks the empty placeholder:\n%s", out)
	}
	if strings.Contains(out, `value="chore/draft" selected`) {
		t.Errorf("head select shows a branch as chosen:\n%s", out)
	}

	out = renderHTML(t, Compare(view.ComparePageData{Owner: "o", RepoName: "r", Base: "main", BaseBranches: branches, HeadBranches: branches, HeadBranch: "chore/draft", HeadRepoChoices: []string{"o/r"}}))
	if strings.Contains(out, "Choose a branch") || !strings.Contains(out, `value="chore/draft" selected`) {
		t.Errorf("a chosen head should drop the placeholder:\n%s", out)
	}
}

func comparison(head string, files ...service.FileDiff) view.ComparePageData {
	owner, name, _ := strings.Cut(head, "/")
	return view.ComparePageData{
		Owner: "acme", RepoName: "widgets", Base: "main", HeadRepo: head, HeadBranch: "topic", HeadRepoChoices: []string{head},
		Preview: &view.PullCompareData{
			Owner: "acme", RepoName: "widgets", Base: "main", BaseLabel: "main", HeadLabel: "topic", HeadOwner: owner, HeadRepoName: name,
			Comparison: &service.Comparison{
				TotalCommits: 60,
				Commits:      []service.CommitSummary{{Hash: "ccccccc", FullHash: strings.Repeat("c", 40), Message: "Add topic"}},
				Diff:         &service.PRDiffResult{Files: files},
			},
		},
	}
}

func TestCompare_ForksHeadReadsTheFork(t *testing.T) {
	f := expandableFile()
	f.NewCommit = strings.Repeat("c", 40)
	out := renderHTML(t, Compare(comparison("daisy/widgets", f)))
	for _, want := range []string{
		`hx-get="/fragments/daisy/widgets/commit/` + f.NewCommit + `/expand?`,
		`href="/daisy/widgets/blob/` + f.NewCommit + `/`,
		`href="/daisy/widgets/commit/` + f.NewCommit + `"`,
		`data-marks="compare" data-marks-name="acme/widgets:main...daisy/widgets:topic"`,
		"Showing the latest 1.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s", want)
		}
	}
	if strings.Contains(out, "/fragments/acme/widgets/commit/") {
		t.Error("an expander asks the base repository for the fork's commit")
	}
}

func TestCompare_DrawsALongComparisonWhole(t *testing.T) {
	var files []service.FileDiff
	for _, path := range []string{"a.txt", "b.txt"} {
		lines := make([]service.DiffLine, compareMaxLines)
		for i := range lines {
			lines[i] = service.DiffLine{Type: "add", NewNum: i + 1, Content: "x"}
		}
		files = append(files, service.FileDiff{OldPath: path, NewPath: path, IsNew: true, Added: len(lines), NewLines: len(lines), Hunks: []service.DiffHunk{{Header: "@@ -0,0 +1 @@", Lines: lines}}})
	}
	out := renderHTML(t, Compare(comparison("acme/widgets", files...)))
	if strings.Contains(out, "Too large to preview") || strings.Count(out, "Large diff<span") != 2 || strings.Count(out, `class="group diff-line bg-diff-add"`) != 2*compareMaxLines {
		t.Error("want both long files drawn and collapsed")
	}
}

func TestCompare_SubmoduleHasNoFileAndNoViewedBox(t *testing.T) {
	out := renderHTML(t, Compare(comparison("acme/widgets", service.FileDiff{OldPath: "vendor/lib", NewPath: "vendor/lib", NewCommit: strings.Repeat("c", 40)})))
	if !strings.Contains(out, `id="diff-0"`) {
		t.Fatal("want the submodule's card")
	}
	for _, no := range []string{"diff-viewed-box", "View file"} {
		if strings.Contains(out, no) {
			t.Errorf("a submodule has %s", no)
		}
	}
}
