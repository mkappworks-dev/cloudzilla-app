package handler

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestGroupDependencies_NamesAndLinksTheManifest(t *testing.T) {
	repo := &model.Repository{OwnerName: "acme", Name: "widgets", DefaultBranch: "main"}
	deps := []model.RepoDependency{
		{PackageMgr: "rubygems", Package: "rails"},
		{PackageMgr: "go", Package: "github.com/a/b", Version: "v1"},
	}
	groups := groupDependencies(deps, nil, map[string]string{"rubygems": "Gemfile.lock"}, repo, config.AdvisoriesConfig{})

	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(groups))
	}
	if g := groups[0]; g.PackageMgr != "go" || g.Manifest != "" || g.TracksDev {
		t.Errorf("go without a known manifest: %+v", g)
	}
	g := groups[1]
	if g.Manifest != "Gemfile.lock" || g.ManifestURL != "/acme/widgets/blob/main/Gemfile.lock" || !g.TracksDev {
		t.Errorf("rubygems group: %+v", g)
	}
}

func TestGroupDependencies_LinksPackagesToTheirRegistry(t *testing.T) {
	repo := &model.Repository{OwnerName: "acme", Name: "widgets", DefaultBranch: "main"}
	deps := []model.RepoDependency{{PackageMgr: "npm", Package: "@types/node"}, {PackageMgr: "go", Package: "golang.org/x/net"}}

	on := groupDependencies(deps, nil, nil, repo, config.AdvisoriesConfig{ExternalLinks: true,
		RegistryURLs: map[string]string{"npm": "https://npm.corp.example/pkg"}})
	if got := on[0].Rows[0].RegistryURL; got != "https://pkg.go.dev/golang.org/x/net" {
		t.Errorf("go link = %q", got)
	}
	if got := on[1].Rows[0].RegistryURL; got != "https://npm.corp.example/pkg/@types/node" {
		t.Errorf("npm override link = %q", got)
	}

	off := groupDependencies(deps, nil, nil, repo, config.AdvisoriesConfig{ExternalLinks: false})
	for _, g := range off {
		if g.Rows[0].RegistryURL != "" {
			t.Errorf("external_links off: %s row links to %q", g.PackageMgr, g.Rows[0].RegistryURL)
		}
	}
}
