package service

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func fixtureDir(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join("testdata", "osv", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func feedCounts(t *testing.T, svc *AdvisoryService) map[string]int {
	t.Helper()
	feeds, err := svc.FeedStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, f := range feeds {
		if f.SyncedAt.IsZero() {
			t.Errorf("%s: no sync time", f.PackageMgr)
		}
		out[f.PackageMgr] = f.AdvisoryCount
	}
	return out
}

func affectedPackages(t *testing.T, db *sql.DB, mgr string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT package FROM advisory_affected WHERE package_mgr = $1 ORDER BY package`, mgr)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		_ = rows.Scan(&p)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAdvisorySync_ReplacesEachEcosystemFound(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	svc := NewAdvisoryService(store.NewAdvisoryStore(db))

	all := fixtureDir(t, "go.json", "npm.json", "pypi.json", "crates.json", "rubygems.json", "withdrawn.json", "gitonly.json")
	_ = os.WriteFile(filepath.Join(all, "broken.json"), []byte("{"), 0o600)
	report, err := svc.Sync(ctx, all)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if report.Malformed != 1 || report.Unsupported != 1 {
		t.Errorf("report = %+v", report)
	}
	var npm AdvisoryEcosystemReport
	for _, e := range report.Ecosystems {
		if e.PackageMgr == "npm" {
			npm = e
		}
	}
	if npm.Loaded != 1 || npm.Withdrawn != 1 || npm.GitOnly != 1 {
		t.Errorf("npm report = %+v", npm)
	}
	want := map[string]int{"go": 1, "npm": 1, "pip": 1, "cargo": 1, "rubygems": 1}
	if got := feedCounts(t, svc); len(got) != len(want) || got["npm"] != 1 || got["pip"] != 1 {
		t.Errorf("feeds = %v, want %v", got, want)
	}
	if got := affectedPackages(t, db, "npm"); len(got) != 2 || got[0] != "lodash" || got[1] != "lodash-es" {
		t.Errorf("npm packages = %v", got)
	}

	again, err := svc.Sync(ctx, all)
	if err != nil || len(affectedPackages(t, db, "npm")) != 2 || again.Malformed != 1 {
		t.Errorf("a second identical sync is idempotent: %v %v", affectedPackages(t, db, "npm"), err)
	}

	newer := t.TempDir()
	_ = os.WriteFile(filepath.Join(newer, "a.json"), []byte(`{"id":"GHSA-new","modified":"2025-01-01T00:00:00Z",
		"affected":[{"package":{"ecosystem":"npm","name":"minimist"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.2.6"}]}]}]}`), 0o600)
	if _, err := svc.Sync(ctx, newer); err != nil {
		t.Fatalf("npm-only sync: %v", err)
	}
	if got := affectedPackages(t, db, "npm"); len(got) != 1 || got[0] != "minimist" {
		t.Errorf("npm is replaced: %v", got)
	}
	if got := affectedPackages(t, db, "go"); len(got) != 1 {
		t.Errorf("go is left alone: %v", got)
	}
	var lodash int
	_ = db.QueryRow(`SELECT COUNT(*) FROM advisories WHERE osv_id = 'GHSA-jf85-cpcp-j695'`).Scan(&lodash)
	if lodash != 0 {
		t.Error("an advisory dropped from its only ecosystem is deleted")
	}
}

func TestAdvisoryStore_ReplaceIsAtomic(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	st := store.NewAdvisoryStore(db)
	good := []model.AdvisoryDocument{{
		Advisory: model.Advisory{OSVID: "A-1", Severity: model.SeverityHigh},
		Affected: []model.AdvisoryAffected{{PackageMgr: "npm", Package: "a"}},
	}}
	if err := st.ReplaceEcosystem(ctx, "npm", good, "first"); err != nil {
		t.Fatal(err)
	}
	bad := []model.AdvisoryDocument{
		{Advisory: model.Advisory{OSVID: "B-1", Severity: model.SeverityLow}, Affected: []model.AdvisoryAffected{{PackageMgr: "npm", Package: "b"}}},
		{Advisory: model.Advisory{OSVID: "B-2", Severity: "bogus"}, Affected: []model.AdvisoryAffected{{PackageMgr: "npm", Package: "c"}}},
	}
	if err := st.ReplaceEcosystem(ctx, "npm", bad, "second"); err == nil {
		t.Fatal("a failing replace must return its error")
	}
	if got := affectedPackages(t, db, "npm"); len(got) != 1 || got[0] != "a" {
		t.Errorf("a failed replace leaves the previous feed: %v", got)
	}
	feeds, _ := st.ListFeeds(ctx)
	if len(feeds) != 1 || feeds[0].Source != "first" {
		t.Errorf("feed row unchanged: %+v", feeds)
	}
}

func TestForDependencies_SemverEcosystems(t *testing.T) {
	db, queries := testutil.OpenFreshCountingTestDB(t)
	ctx := context.Background()
	svc := NewAdvisoryService(store.NewAdvisoryStore(db))
	if _, err := svc.Sync(ctx, fixtureDir(t, "go.json", "npm.json", "pypi.json")); err != nil {
		t.Fatal(err)
	}

	deps := []model.RepoDependency{
		{PackageMgr: "go", Package: "github.com/go-git/go-git/v5", Version: "v5.4.2", Pinned: true},
		{PackageMgr: "npm", Package: "lodash", Version: "4.17.21", Pinned: true},
		{PackageMgr: "npm", Package: "lodash", Version: "4.17.11", Pinned: false},
		{PackageMgr: "npm", Package: "left-pad", Pinned: true},
		{PackageMgr: "npm", Package: "lodash", Version: "4.17", Pinned: true},
		{PackageMgr: "cargo", Package: "smallvec", Version: "1.6.0", Pinned: true},
		{PackageMgr: "pip", Package: "Jinja2", Version: "3.1.2", Pinned: true},
		{PackageMgr: "npm", Package: "lodash-es", Version: "4.17.11", Pinned: true},
	}
	before := queries.Count()
	got, err := svc.ForDependencies(ctx, deps)
	if err != nil {
		t.Fatal(err)
	}
	if n := queries.Count() - before; n != 2 {
		t.Errorf("ForDependencies sent %d queries, want 2 (feeds and one batched advisory query)", n)
	}

	if v := got[0]; !v.Checked || len(v.Matches) != 1 || v.Fix != "v5.11.0" || v.WorstSeverity() != model.SeverityCritical {
		t.Errorf("go-git v5.4.2 = %+v", v)
	}
	if v := got[1]; !v.Checked || len(v.Matches) != 0 {
		t.Errorf("lodash 4.17.21 is checked with no advisories: %+v", v)
	}
	for i, reason := range map[int]string{
		2: AdvisoryReasonRange, 3: AdvisoryReasonNoVersion, 4: AdvisoryReasonUnparseable,
		5: AdvisoryReasonNoFeed,
	} {
		if v := got[i]; v.Checked || v.Reason != reason {
			t.Errorf("%s %s = %+v, want not checked: %s", deps[i].Package, deps[i].Version, v, reason)
		}
	}
	if v := got[6]; !v.Checked || len(v.Matches) != 1 || v.Fix != "3.1.3" {
		t.Errorf("Jinja2 3.1.2 matches the normalised jinja2 advisory: %+v", v)
	}
	if v := got[7]; !v.Checked || v.Fix != "4.17.14" {
		t.Errorf("lodash-es 4.17.11 = %+v", v)
	}
}

func TestForDependencies_ManifestPinsEndToEnd(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	svc := NewAdvisoryService(store.NewAdvisoryStore(db))
	if _, err := svc.Sync(ctx, fixtureDir(t, "pypi.json", "rubygems.json")); err != nil {
		t.Fatal(err)
	}
	lock, _ := parseGemfileLock("GEM\n  remote: https://rubygems.org/\n  specs:\n    rack (2.2.3)\n    puma (6.4.0)\n")
	reqs := parseRequirementsTxt("Jinja2==3.1.2\nflask>=2.0\n")
	deps := append(lock, reqs...)

	got, err := svc.ForDependencies(ctx, deps)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"rack": "2.2.3.1", "Jinja2": "3.1.3"}
	for i, d := range deps {
		v := got[i]
		switch d.Package {
		case "rack", "Jinja2":
			if !v.Checked || len(v.Matches) != 1 || v.Fix != want[d.Package] {
				t.Errorf("%s %s = %+v", d.Package, d.Version, v)
			}
		case "puma":
			if !v.Checked || len(v.Matches) != 0 {
				t.Errorf("puma is checked and clean: %+v", v)
			}
		case "flask":
			if v.Checked || v.Reason != AdvisoryReasonRange {
				t.Errorf("flask>=2.0 is a range: %+v", v)
			}
		}
	}
}
