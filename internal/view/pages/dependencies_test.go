package pages_test

import (
	"strings"
	"testing"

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
