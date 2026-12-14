package handler

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestGroupDependencies_NamesAndLinksTheManifest(t *testing.T) {
	repo := &model.Repository{OwnerName: "acme", Name: "widgets", DefaultBranch: "main"}
	deps := []model.RepoDependency{
		{PackageMgr: "rubygems", Package: "rails"},
		{PackageMgr: "go", Package: "github.com/a/b", Version: "v1"},
	}
	groups := groupDependencies(deps, map[string]string{"rubygems": "Gemfile.lock"}, repo)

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
