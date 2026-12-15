package fragments

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func renderBranches(t *testing.T, data view.BranchesFragData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := BranchesList(data).Render(context.Background(), &buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestBranchesList_DefaultBranchKeepsTheDeleteColumn(t *testing.T) {
	out := renderBranches(t, view.BranchesFragData{
		Owner: "alice", RepoName: "app", CanWrite: true,
		Rows: []service.BranchRow{{Name: "main", IsDefault: true}, {Name: "dev"}},
	})
	if got := strings.Count(out, `w-[5.25rem] shrink-0" aria-hidden="true"`); got != 1 {
		t.Errorf("want one placeholder for the default branch, got %d", got)
	}
	if got := strings.Count(out, `aria-label="Delete branch`); got != 1 {
		t.Errorf("want a delete button on the other branch only, got %d", got)
	}
}

func TestBranchesList_Divergence(t *testing.T) {
	out := renderBranches(t, view.BranchesFragData{
		Owner: "alice", RepoName: "app", DefaultBranch: "main",
		Rows: []service.BranchRow{
			{Name: "main", IsDefault: true, Subject: "Tip of main", AuthorName: "Ada"},
			{Name: "both", HasCounts: true, Ahead: 3, Behind: 12},
			{Name: "same", HasCounts: true},
			{Name: "old", HasCounts: true, Ahead: 3, Behind: service.DivergenceLimit, Capped: true},
			{Name: "orphan", NoSharedHistory: true},
			{Name: "legacy", HasCounts: true, Behind: service.DivergenceLimit, Capped: true},
		},
	})
	for _, want := range []string{
		"Default branch", "Tip of main", "Ada",
		`tabular-nums">3</span> <span class="text-muted-foreground">ahead`,
		`tabular-nums">12</span> <span class="text-muted-foreground">behind`,
		"Up to date",
		`tabular-nums">2,000+</span> <span class="text-muted-foreground">behind`,
		"counted up to 2,000 commits",
		"No shared history",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("branches list lacks %q", want)
		}
	}
	if strings.Contains(out, `tabular-nums">3+`) {
		t.Error("the uncapped side of a capped row reads N+")
	}
	legacy := out[strings.Index(out, ">legacy<"):]
	if strings.Contains(legacy[:strings.Index(legacy, "behind")], "ahead") {
		t.Error("a capped row with nothing counted ahead still shows 0 ahead")
	}
}

func TestBranchesList_SearchPagerAndDeleteKeepTheView(t *testing.T) {
	data := view.BranchesFragData{
		Owner: "alice", RepoName: "app", CanWrite: true, Query: "dep", Sort: "name", Page: 2, PageSize: 20, Total: 45,
		Rows: []service.BranchRow{{Name: "dep/a"}},
	}
	out := renderBranches(t, data)
	for _, want := range []string{
		`value="dep"`,
		`<input type="hidden" name="sort" value="name">`,
		"45 branches",
		"Page 2 of 3",
		`href="/alice/app/refs?q=dep&amp;sort=name"`,
		`href="/alice/app/refs?page=3&amp;q=dep&amp;sort=name"`,
		`hx-delete="/api/repos/alice/app/branches?name=dep%2Fa&amp;page=2&amp;q=dep&amp;sort=name"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("branches list lacks %q", want)
		}
	}

	data.Rows, data.Total, data.Page = nil, 0, 1
	out = renderBranches(t, data)
	if !strings.Contains(out, "No branches match &ldquo;dep&rdquo;.") || !strings.Contains(out, `href="/alice/app/refs?sort=name" class="text-primary hover:underline">Clear search`) {
		t.Errorf("empty search state missing:\n%s", out)
	}
}
