package service

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func parseFixture(t *testing.T, name string) OSVDocument {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "osv", name))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := ParseOSV(data)
	if err != nil {
		t.Fatalf("ParseOSV(%s): %v", name, err)
	}
	return doc
}

func TestParseOSV_EachEcosystem(t *testing.T) {
	for _, tc := range []struct {
		file, id, severity, mgr, pkg string
		ranges                       int
	}{
		{"go.json", "GHSA-449p-3h89-pw88", model.SeverityCritical, "go", "github.com/go-git/go-git/v5", 1},
		{"npm.json", "GHSA-jf85-cpcp-j695", model.SeverityCritical, "npm", "lodash", 1},
		{"pypi.json", "GHSA-h5c8-rqwp-cp95", model.SeverityModerate, "pip", "jinja2", 1},
		{"crates.json", "RUSTSEC-2021-0003", model.SeverityUnknown, "cargo", "smallvec", 1},
		{"rubygems.json", "GHSA-wq4h-7r42-5hrr", model.SeverityCritical, "rubygems", "rack", 3},
	} {
		t.Run(tc.file, func(t *testing.T) {
			doc := parseFixture(t, tc.file)
			if doc.Withdrawn || doc.Advisory.OSVID != tc.id || doc.Advisory.Severity != tc.severity {
				t.Errorf("advisory = %+v withdrawn=%v", doc.Advisory, doc.Withdrawn)
			}
			if doc.Advisory.Summary == "" || doc.Advisory.ModifiedAt == nil {
				t.Errorf("summary and modified time are kept: %+v", doc.Advisory)
			}
			if len(doc.Affected) == 0 {
				t.Fatal("no affected entries")
			}
			a := doc.Affected[0]
			if a.PackageMgr != tc.mgr || a.Package != tc.pkg || len(a.Ranges) != tc.ranges {
				t.Errorf("affected = %+v", a)
			}
		})
	}
}

func TestParseOSV_KeepsEventsAndVersions(t *testing.T) {
	crates := parseFixture(t, "crates.json")
	want := []model.AdvisoryEvent{{Introduced: "0.6.3"}, {Fixed: "0.6.14"}, {Introduced: "1.0.0"}, {Fixed: "1.6.1"}}
	if got := crates.Affected[0].Ranges[0]; got.Type != "SEMVER" || !reflect.DeepEqual(got.Events, want) {
		t.Errorf("smallvec range = %+v", got)
	}
	pypi := parseFixture(t, "pypi.json")
	if got := pypi.Affected[0].Versions; !reflect.DeepEqual(got, []string{"3.1.0", "3.1.1", "3.1.2"}) {
		t.Errorf("jinja2 versions = %v", got)
	}
	if npm := parseFixture(t, "npm.json"); len(npm.Affected) != 2 || npm.Affected[1].Package != "lodash-es" {
		t.Errorf("every affected package is kept: %+v", npm.Affected)
	}
}

func TestParseOSV_Skips(t *testing.T) {
	if doc := parseFixture(t, "withdrawn.json"); !doc.Withdrawn {
		t.Error("a withdrawn advisory is flagged withdrawn")
	}
	doc := parseFixture(t, "gitonly.json")
	if len(doc.Affected) != 0 {
		t.Errorf("GIT-only and unsupported entries are dropped: %+v", doc.Affected)
	}
	if doc.GitOnly["npm"] != 1 || doc.Unsupported != 1 {
		t.Errorf("skips counted: git-only %v, unsupported %d", doc.GitOnly, doc.Unsupported)
	}
}

func TestParseOSV_DropsGitRangesBesideOthers(t *testing.T) {
	doc, err := ParseOSV([]byte(`{"id":"X-1","affected":[{"package":{"ecosystem":"npm","name":"a"},"ranges":[
		{"type":"GIT","repo":"r","events":[{"introduced":"0"}]},
		{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.0.0"}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Affected) != 1 || len(doc.Affected[0].Ranges) != 1 || doc.Affected[0].Ranges[0].Type != "SEMVER" {
		t.Errorf("only the SEMVER range is kept: %+v", doc.Affected)
	}
	if doc.Advisory.Severity != model.SeverityUnknown {
		t.Errorf("no database_specific.severity is unknown, got %q", doc.Advisory.Severity)
	}
}

func TestParseOSV_SeverityMapping(t *testing.T) {
	for raw, want := range map[string]string{
		"LOW": model.SeverityLow, "MODERATE": model.SeverityModerate, "HIGH": model.SeverityHigh,
		"CRITICAL": model.SeverityCritical, "MEDIUM": model.SeverityUnknown, "": model.SeverityUnknown,
	} {
		doc, err := ParseOSV([]byte(`{"id":"X","database_specific":{"severity":"` + raw + `"}}`))
		if err != nil || doc.Advisory.Severity != want {
			t.Errorf("severity %q = %q, %v; want %q", raw, doc.Advisory.Severity, err, want)
		}
	}
}

func TestParseOSV_NormalisesPipNames(t *testing.T) {
	doc, err := ParseOSV([]byte(`{"id":"X","affected":[{"package":{"ecosystem":"PyPI","name":"Zope.Interface"},"versions":["1.0"]}]}`))
	if err != nil || len(doc.Affected) != 1 || doc.Affected[0].Package != "zope-interface" {
		t.Errorf("pip name = %+v, %v", doc.Affected, err)
	}
}

func TestParseOSV_Malformed(t *testing.T) {
	for _, in := range []string{`{`, `[]`, `{"summary":"no id"}`} {
		if _, err := ParseOSV([]byte(in)); err == nil {
			t.Errorf("ParseOSV(%q): want an error", in)
		}
	}
}
