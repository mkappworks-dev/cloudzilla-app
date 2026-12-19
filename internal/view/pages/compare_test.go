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
