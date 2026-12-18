package pages

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func TestCompare_BaseRepositoryKeepsItsFullNameInTheTitleWhenTruncated(t *testing.T) {
	out := renderHTML(t, Compare(view.ComparePageData{Owner: "beatriz-fischer", RepoName: "brave-relay", Base: "main"}))

	want := `title="beatriz-fischer/brave-relay"><span class="truncate">beatriz-fischer/brave-relay</span>`
	if !strings.Contains(out, want) {
		t.Errorf("base repository field lacks a truncating name with a title:\n%s", out)
	}
}
