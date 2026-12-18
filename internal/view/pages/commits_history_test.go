package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func filteredHistory(t *testing.T, log *service.CommitLog, truncated bool) string {
	return renderPage(t, pages.Commits(view.CommitsData{
		Owner: "o", RepoName: "r", Log: log, Truncated: truncated, Scanned: 10_000,
		Filter: components.HistoryFilterData{ListFilterData: components.ListFilterData{
			Action: "/o/r/commits/main", ClearHref: "/o/r/commits/main", HasFilters: true, Text: "lockfile",
		}, AtLeast: truncated},
	}))
}

func TestCommits_TruncatedAndEmptyStatesSayWhy(t *testing.T) {
	sha := strings.Repeat("a", 40)
	one := &service.CommitLog{Ref: "main", Page: 1, Commits: []service.CommitSummary{{FullHash: sha, Hash: sha[:7], Message: "m"}}}
	empty := &service.CommitLog{Ref: "main", Page: 1}

	out := filteredHistory(t, one, true)
	for _, want := range []string{"Searched the latest 10,000 commits.", ">m<"} {
		if !strings.Contains(out, want) {
			t.Errorf("truncated page lacks %q", want)
		}
	}
	out = filteredHistory(t, empty, true)
	for _, want := range []string{"Searched the latest 10,000 commits.", "No commits match these filters."} {
		if !strings.Contains(out, want) {
			t.Errorf("truncated empty page lacks %q", want)
		}
	}
	out = filteredHistory(t, empty, false)
	if !strings.Contains(out, "No commits match these filters.") || strings.Contains(out, "Searched the latest") {
		t.Errorf("an empty complete search says no commits match and nothing about a cut-off")
	}
}
