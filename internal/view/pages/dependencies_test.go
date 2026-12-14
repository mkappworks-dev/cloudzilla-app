package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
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
