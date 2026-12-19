package fragments

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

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
	if got := strings.Count(out, `w-8 shrink-0" aria-hidden="true"`); got != 1 {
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

func TestBranchesList_CompareAndDeleteEffect(t *testing.T) {
	out := renderBranches(t, view.BranchesFragData{
		Owner: "alice", RepoName: "app", DefaultBranch: "main", CanWrite: true,
		Rows:      []service.BranchRow{{Name: "main", IsDefault: true}, {Name: "feat/x"}, {Name: "quiet"}},
		HeadPulls: map[string]service.HeadPullCounts{"feat/x": {Here: 2, Elsewhere: 1}},
	})
	if got := strings.Count(out, `href="/alice/app/compare/main...`); got != 2 {
		t.Errorf("want Compare on the two non-default branches, got %d", got)
	}
	for _, want := range []string{
		`href="/alice/app/compare/main...feat/x"`,
		"2 open pull requests in this repository lose their head branch and stay open. 1 open pull request in other repositories is closed.",
		"No open pull requests use it.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("branches list lacks %q", want)
		}
	}
}

func TestTagsList_DateAndRelease(t *testing.T) {
	var buf bytes.Buffer
	err := TagsList(view.TagsFragData{
		Owner: "alice", RepoName: "app", CanWrite: true, Releases: map[string]string{"v1.0.0": "First stable"},
		Tags: []service.TagInfo{{Name: "v1.0.0", Hash: "1234567", When: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}, {Name: "v0.9.0", Hash: "89abcde"}},
	}).Render(context.Background(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		`href="/alice/app/releases/tag/v1.0.0"`, `aria-label="Release First stable"`,
		`datetime="2026-03-01T00:00:00Z"`, "the release First stable stays without its tag.",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("tags list lacks %q", want)
		}
	}
	if got := strings.Count(out, "/releases/tag/"); got != 1 {
		t.Errorf("only the released tag links to a release, got %d", got)
	}
}
