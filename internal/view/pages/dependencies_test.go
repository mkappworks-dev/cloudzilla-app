package pages_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestDependencies_EmptyStates(t *testing.T) {
	named := renderPage(t, pages.Dependencies(view.DependenciesData{UnsupportedManifest: "pom.xml"}))
	if !strings.Contains(named, "Found pom.xml, which the dependency graph doesn&#39;t read yet.") {
		t.Errorf("unsupported manifest not named: %s", named)
	}
	if strings.Contains(named, "No dependencies found") {
		t.Error("named state should replace the generic headline")
	}

	generic := renderPage(t, pages.Dependencies(view.DependenciesData{}))
	if !strings.Contains(generic, "No dependencies found") || !strings.Contains(generic, "Gemfile.lock, Gemfile") {
		t.Errorf("generic state should list supported manifests incl. Gemfile: %s", generic)
	}
}

func TestDependencies_EmptyVersionSaysAnyVersionInText(t *testing.T) {
	out := renderPage(t, pages.Dependencies(view.DependenciesData{
		Groups: []components.DependencyGroupData{{PackageMgr: "rubygems", Label: "Ruby", Rows: []components.DependencyRow{{Package: "rubocop"}, {Package: "rails", Version: "7.1.0"}}}},
	}))
	if !strings.Contains(out, ">any version</span>") || !strings.Contains(out, "any release is accepted") {
		t.Errorf("an unversioned dependency should say any version and explain it: %s", out)
	}
	if strings.Count(out, ">any version</span>") != 1 || !strings.Contains(out, "7.1.0") {
		t.Errorf("only the unversioned row says any version")
	}
}

var oneGroup = []components.DependencyGroupData{{PackageMgr: "npm", Label: "package.json", ShowAdvisories: true, Rows: []components.DependencyRow{{Package: "a", Version: "1.0.0"}}}}

func TestDependencies_AdvisorySummary(t *testing.T) {
	out := renderPage(t, pages.Dependencies(view.DependenciesData{Groups: oneGroup, Advisories: view.DependencyAdvisorySummary{
		FeedLoaded: true, Vulnerable: 2, Advisories: 3, Severities: []string{"1 critical", "1 high", "1 moderate"},
		PageURL: "/acme/w/network/dependencies",
	}}))
	for _, want := range []string{
		">2 vulnerable dependencies</span>",
		">3 advisories · 1 critical, 1 high, 1 moderate</span>",
		`href="/acme/w/network/dependencies?show=vulnerable"`,
		">Vulnerable only</a>",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}

	filtered := renderPage(t, pages.Dependencies(view.DependenciesData{Advisories: view.DependencyAdvisorySummary{
		FeedLoaded: true, VulnerableOnly: true, NotChecked: 3, PageURL: "/acme/w/network/dependencies",
	}}))
	if !strings.Contains(filtered, "No vulnerable dependencies in the checked versions. 3 dependencies were not checked.") ||
		!strings.Contains(filtered, `href="/acme/w/network/dependencies" class="text-xs text-muted-foreground underline hover:text-foreground">All dependencies</a>`) {
		t.Errorf("an empty filter says so and links back: %s", filtered)
	}
	if strings.Contains(filtered, "No dependencies found") {
		t.Error("the filtered empty state replaces the no-dependencies one")
	}
}

func TestDependencies_FeedNotices(t *testing.T) {
	admin := renderPage(t, pages.Dependencies(view.DependenciesData{Groups: oneGroup, Advisories: view.DependencyAdvisorySummary{CanSync: true}}))
	if !strings.Contains(admin, "Advisory data is not set up on this server") || !strings.Contains(admin, "cz-admin advisories sync --from &lt;path&gt;") {
		t.Errorf("a superadmin is told the command: %s", admin)
	}
	if strings.Contains(admin, `id="deps-summary"`) {
		t.Error("no summary without a feed")
	}
	reader := renderPage(t, pages.Dependencies(view.DependenciesData{Groups: oneGroup}))
	if !strings.Contains(reader, "Advisory data is not set up on this server") || strings.Contains(reader, "cz-admin") {
		t.Errorf("a reader gets the plain notice without the command: %s", reader)
	}

	stale := renderPage(t, pages.Dependencies(view.DependenciesData{Groups: oneGroup, Advisories: view.DependencyAdvisorySummary{
		FeedLoaded: true, StaleSince: time.Date(2026, 10, 19, 9, 0, 0, 0, time.UTC), StaleAfter: 720 * time.Hour,
	}}))
	if !strings.Contains(stale, "Advisory data was last updated on Oct 19, 2026, more than 30 days ago.") {
		t.Errorf("stale notice: %s", stale)
	}

	none := renderPage(t, pages.Dependencies(view.DependenciesData{}))
	if strings.Contains(none, "notice-no-feed") || strings.Contains(none, "deps-revision") {
		t.Errorf("a repository with no dependencies is unchanged: %s", none)
	}
}
