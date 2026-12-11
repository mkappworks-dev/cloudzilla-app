package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestSearch_Failed_ShowsTheErrorNotTheEmptyState(t *testing.T) {
	t.Parallel()
	out := renderPage(t, pages.Search(view.SearchData{
		Query: "brave", Type: "all", Failed: true,
		Results: &service.SearchResults{Query: "brave", Type: "all"},
	}))

	if !strings.Contains(out, "Some results couldn't be loaded") {
		t.Error("missing the error alert")
	}
	if strings.Contains(out, "No results found") {
		t.Error("a failed search must not claim there were no results")
	}
}

func TestSearch_TypeTab_PagesKeepQueryTypeAndSort(t *testing.T) {
	t.Parallel()
	repos := make([]model.Repository, service.SearchPerPage)
	for i := range repos {
		repos[i] = model.Repository{ID: int64(i + 1), OwnerName: "o", Name: "r"}
	}
	out := renderPage(t, pages.Search(view.SearchData{
		Query: "brave", Type: "repos", Sort: "newest",
		Results: &service.SearchResults{
			Query: "brave", Type: "repos", Sort: "newest", Page: 2,
			Repos: repos, Totals: service.SearchTotals{Repos: 45},
		},
	}))

	for _, want := range []string{
		"Page 2 of 3",
		`href="/search?q=brave&amp;sort=newest&amp;type=repos"`,
		`href="/search?page=3&amp;q=brave&amp;sort=newest&amp;type=repos"`,
		"45 results",
		`<option value="newest" selected>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestSearch_AllTab_LinksToTheRestOfAGroup(t *testing.T) {
	t.Parallel()
	out := renderPage(t, pages.Search(view.SearchData{
		Query: "brave", Type: "all",
		Results: &service.SearchResults{
			Query: "brave", Type: "all",
			Repos: []model.Repository{{ID: 1, OwnerName: "o", Name: "r"}}, Totals: service.SearchTotals{Repos: 30},
		},
	}))

	if !strings.Contains(out, "View all 30 repositories") || !strings.Contains(out, `href="/search?q=brave&amp;type=repos"`) {
		t.Error("missing the link to every repository match")
	}
	if strings.Contains(out, `aria-label="Pagination"`) {
		t.Error("the All tab has no pager")
	}
}
