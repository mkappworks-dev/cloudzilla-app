package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestSearch_EmptyTypeTabsShowZero(t *testing.T) {
	t.Parallel()
	out := renderPage(t, pages.Search(view.SearchData{
		Query: "nothing", Type: "all",
		Results: &service.SearchResults{Query: "nothing", Type: "all", Totals: service.SearchTotals{Users: 2}},
	}))

	for _, want := range []string{`aria-label="0 items">0</span>`, `aria-label="2 items">2</span>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestProjects_ProgressNamesTheDoneColumn(t *testing.T) {
	t.Parallel()
	out := renderPage(t, pages.Projects(view.ProjectsData{
		Owner: "acme", RepoName: "widgets", StateFilter: "open", CanWrite: true, OpenCount: 1,
		Items: []service.ProjectListView{{
			Project: model.Project{ID: 3, Name: "Roadmap"}, CardCount: 8, DoneCount: 2, DoneColumn: "Done",
		}, {
			Project: model.Project{ID: 4, Name: "Backlog"}, CardCount: 5, DoneCount: 1, DoneColumn: "Shipped",
		}},
	}))

	if !strings.Contains(out, "2 of 8 in Done") {
		t.Error("progress must say how many cards are in the Done column")
	}
	for _, want := range []string{
		`aria-label="Progress: 2 of 8 in Done"`,
		"1 of 5 in Shipped",
		`aria-label="Progress: 1 of 5 in Shipped"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, ">25%<") {
		t.Error("progress must not show a bare percentage")
	}
}

func TestAttention_SortLabelsOrderByWaiting(t *testing.T) {
	t.Parallel()
	out := renderPage(t, pages.AccountAttention(view.AttentionData{Sort: "overdue", Total: 1, Counts: map[string]int{}}))

	if !strings.Contains(out, "longest waiting") || strings.Contains(out, "overdue") {
		t.Error("the default sort must be named for what it orders by")
	}
}

func TestTopic_HasHeadingAndBreadcrumbToExplore(t *testing.T) {
	t.Parallel()
	out := renderPage(t, pages.Topic(view.TopicData{TopicName: "golang", Total: 0}))

	for _, want := range []string{`aria-label="Breadcrumb"`, `href="/explore"`, `>topic</span>`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestCodeSearch_PeerTabsAreNotCounted(t *testing.T) {
	t.Parallel()
	out := renderPage(t, pages.CodeSearch(view.CodeSearchData{
		Query: "x", Total: 1, Page: 1,
		Results: []model.CodeSearchResult{{OwnerName: "a", RepoName: "r", FilePath: "m.go", Snippet: "x", Line: 7}},
	}))

	if strings.Count(out, `aria-label="1 item"`) != 1 || strings.Contains(out, `aria-label="0 items"`) {
		t.Error("only the Code tab has a count here; the peers were not searched")
	}
	if !strings.Contains(out, `aria-label="Line 7"`) || !strings.Contains(out, "#L7") {
		t.Error("a hit shows its line number and links to it")
	}
}
