package service

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func affectedRow(id, severity, mgr, pkg string, versions []string, ranges ...model.AdvisoryRange) model.AffectedAdvisory {
	return model.AffectedAdvisory{
		Advisory: model.Advisory{OSVID: id, Summary: id + " summary", Severity: severity},
		Affected: model.AdvisoryAffected{PackageMgr: mgr, Package: pkg, Ranges: ranges, Versions: versions},
	}
}

func semverRange(events ...model.AdvisoryEvent) model.AdvisoryRange {
	return model.AdvisoryRange{Type: "SEMVER", Events: events}
}

func intro(v string) model.AdvisoryEvent { return model.AdvisoryEvent{Introduced: v} }
func fixed(v string) model.AdvisoryEvent { return model.AdvisoryEvent{Fixed: v} }

func fixtureRows(t *testing.T, file string) []model.AffectedAdvisory {
	t.Helper()
	doc := parseFixture(t, file)
	var rows []model.AffectedAdvisory
	for _, a := range doc.Affected {
		rows = append(rows, model.AffectedAdvisory{Advisory: doc.Advisory, Affected: a})
	}
	return rows
}

func matchIDs(ms []AdvisoryMatch) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.OSVID)
	}
	return out
}

func TestMatchAdvisories_Boundaries(t *testing.T) {
	rows := []model.AffectedAdvisory{affectedRow("A", model.SeverityHigh, "npm", "x", nil, semverRange(intro("1.0.0"), fixed("1.5.0")))}
	for version, want := range map[string]bool{
		"0.9.9": false, "1.0.0-rc.1": false, "1.0.0": true, "1.4.9": true, "1.5.0-beta": true, "1.5.0": false, "2.0.0": false,
	} {
		ms, ok := matchAdvisories("npm", version, rows)
		if !ok || (len(ms) == 1) != want {
			t.Errorf("%s: matches %v ok %v, want affected=%v", version, matchIDs(ms), ok, want)
		}
	}
}

func TestMatchAdvisories_IntroducedZeroAndDisplay(t *testing.T) {
	rows := []model.AffectedAdvisory{
		affectedRow("A", model.SeverityHigh, "npm", "x", nil, semverRange(intro("0"), fixed("10.9.1"))),
		affectedRow("B", model.SeverityModerate, "npm", "x", nil, semverRange(intro("10.0.0"), fixed("10.9.3"))),
	}
	ms, _ := matchAdvisories("npm", "10.9.0", rows)
	if len(ms) != 2 {
		t.Fatalf("matches = %+v", ms)
	}
	if ms[0].Affected != "< 10.9.1" || ms[0].Fixed != "10.9.1" {
		t.Errorf("A = %+v", ms[0])
	}
	if ms[1].Affected != "≥ 10.0.0, < 10.9.3" || ms[1].Fixed != "10.9.3" {
		t.Errorf("B = %+v", ms[1])
	}
	if fix := fixVersion("npm", ms); fix != "10.9.3" {
		t.Errorf("fix across advisories = %q, want 10.9.3", fix)
	}
}

func TestMatchAdvisories_SeveralRangesAndEvents(t *testing.T) {
	rows := fixtureRows(t, "crates.json")
	for version, wantFix := range map[string]string{"0.6.5": "0.6.14", "1.6.0": "1.6.1", "1.0.0": "1.6.1"} {
		ms, _ := matchAdvisories("cargo", version, rows)
		if len(ms) != 1 || ms[0].Fixed != wantFix {
			t.Errorf("smallvec %s = %+v, want fix %s", version, ms, wantFix)
		}
	}
	for _, version := range []string{"0.6.2", "0.6.14", "0.9.0", "1.6.1", "1.13.2"} {
		if ms, _ := matchAdvisories("cargo", version, rows); len(ms) != 0 {
			t.Errorf("smallvec %s is outside every range: %+v", version, ms)
		}
	}
	ms, _ := matchAdvisories("cargo", "1.6.0", rows)
	if ms[0].Affected != "≥ 1.0.0, < 1.6.1" || ms[0].Severity != model.SeverityUnknown {
		t.Errorf("the range that matched is shown: %+v", ms[0])
	}
}

func TestMatchAdvisories_LastAffectedAndLimitHaveNoFix(t *testing.T) {
	rows := []model.AffectedAdvisory{
		affectedRow("LA", model.SeverityLow, "npm", "x", nil, semverRange(intro("0"), model.AdvisoryEvent{LastAffected: "1.2.3"})),
		affectedRow("LIM", model.SeverityLow, "npm", "x", nil, semverRange(intro("1.0.0"), model.AdvisoryEvent{Limit: "2.0.0"})),
	}
	ms, _ := matchAdvisories("npm", "1.2.3", rows)
	if len(ms) != 2 || ms[0].Affected != "≤ 1.2.3" || ms[0].Fixed != "" || ms[1].Affected != "≥ 1.0.0, < 2.0.0" {
		t.Fatalf("matches = %+v", ms)
	}
	if fix := fixVersion("npm", ms); fix != "" {
		t.Errorf("an advisory with no fix leaves no fix, got %q", fix)
	}
	if ms, _ := matchAdvisories("npm", "1.2.4", rows); len(ms) != 1 || ms[0].OSVID != "LIM" {
		t.Errorf("1.2.4 is past last_affected: %+v", ms)
	}
	if ms, _ := matchAdvisories("npm", "2.0.0", rows); len(ms) != 0 {
		t.Errorf("2.0.0 is at the limit: %+v", ms)
	}
}

func TestMatchAdvisories_VersionsListAndFixedOnly(t *testing.T) {
	rows := []model.AffectedAdvisory{
		affectedRow("V", model.SeverityHigh, "npm", "x", []string{"1.0.0", "1.0.1"}),
		affectedRow("F", model.SeverityHigh, "npm", "x", nil, semverRange(fixed("1.0.1"))),
	}
	ms, _ := matchAdvisories("npm", "1.0.1", rows)
	if len(ms) != 1 || ms[0].OSVID != "V" || ms[0].Affected != "1.0.1" {
		t.Errorf("a listed version matches by equality: %+v", ms)
	}
	if ms, _ := matchAdvisories("npm", "1.0.2", rows); len(ms) != 0 {
		t.Errorf("an unlisted version outside every range: %+v", ms)
	}
}

func TestMatchAdvisories_OneMatchPerAdvisory(t *testing.T) {
	rows := []model.AffectedAdvisory{
		affectedRow("A", model.SeverityHigh, "npm", "x", nil, semverRange(intro("0"), fixed("2.0.0"))),
		affectedRow("A", model.SeverityHigh, "npm", "x", nil, semverRange(intro("1.0.0"), fixed("1.5.0"))),
	}
	if ms, _ := matchAdvisories("npm", "1.2.0", rows); len(ms) != 1 {
		t.Errorf("one advisory matched twice is one match: %+v", ms)
	}
}

func TestMatchAdvisories_RealFixtures(t *testing.T) {
	ms, _ := matchAdvisories("go", "v5.4.2", fixtureRows(t, "go.json"))
	if len(ms) != 1 || ms[0].Affected != "< v5.11.0" || fixVersion("go", ms) != "v5.11.0" || ms[0].Severity != model.SeverityCritical {
		t.Errorf("go-git v5.4.2 = %+v fix %q", ms, fixVersion("go", ms))
	}
	if ms, _ := matchAdvisories("go", "v5.11.0", fixtureRows(t, "go.json")); len(ms) != 0 {
		t.Errorf("go-git v5.11.0 is fixed: %+v", ms)
	}
	npmRows := fixtureRows(t, "npm.json")[:1]
	if ms, _ := matchAdvisories("npm", "4.17.11", npmRows); len(ms) != 1 || fixVersion("npm", ms) != "4.17.12" {
		t.Errorf("lodash 4.17.11 = %+v", ms)
	}
	if ms, _ := matchAdvisories("npm", "4.17.21", npmRows); len(ms) != 0 {
		t.Errorf("lodash 4.17.21 = %+v", ms)
	}
}

func TestMatchAdvisories_Unparseable(t *testing.T) {
	rows := fixtureRows(t, "npm.json")
	if _, ok := matchAdvisories("npm", "4.x", rows); ok {
		t.Error("4.x does not parse as SemVer")
	}
	if _, ok := matchAdvisories("maven", "1.0.0", rows); ok {
		t.Error("a manager with no order is not parseable")
	}
}

func TestMatchAdvisories_PyPIAndRubyGemsFixtures(t *testing.T) {
	jinja := fixtureRows(t, "pypi.json")
	for version, want := range map[string]bool{"3.1.2": true, "3.1.3rc1": true, "3.0.0": true, "3.1.3": false, "3.1.4": false} {
		ms, ok := matchAdvisories("pip", version, jinja)
		if !ok || (len(ms) == 1) != want {
			t.Errorf("jinja2 %s = %+v ok %v, want affected=%v", version, ms, ok, want)
		}
	}
	if ms, _ := matchAdvisories("pip", "3.1.2", jinja); fixVersion("pip", ms) != "3.1.3" {
		t.Errorf("jinja2 fix = %q", fixVersion("pip", ms))
	}
	if ms, _ := matchAdvisories("pip", "===3.1.1", jinja); len(ms) != 1 {
		t.Errorf("a === pin is matched: %+v", ms)
	}

	rack := fixtureRows(t, "rubygems.json")
	for version, wantFix := range map[string]string{"2.0.9": "2.0.9.1", "2.1.4": "2.1.4.1", "2.2.3": "2.2.3.1", "2.0.0.beta": "2.0.9.1"} {
		ms, ok := matchAdvisories("rubygems", version, rack)
		if !ok || len(ms) != 1 || ms[0].Fixed != wantFix {
			t.Errorf("rack %s = %+v, want fix %s", version, ms, wantFix)
		}
	}
	for _, version := range []string{"2.0.9.1", "2.1.4.1", "2.2.3.1", "2.2.0.beta", "2.2.8", "3.0.0"} {
		if ms, _ := matchAdvisories("rubygems", version, rack); len(ms) != 0 {
			t.Errorf("rack %s is fixed: %+v", version, ms)
		}
	}
	if ms, ok := matchAdvisories("rubygems", "2.2.3-x86_64-linux", rack); !ok || len(ms) != 1 {
		t.Errorf("a platform gem is matched on its version: %+v ok %v", ms, ok)
	}
}

func TestMatchAdvisories_PyPIAndRubyGemsUnparseable(t *testing.T) {
	if _, ok := matchAdvisories("pip", "3.1.x", fixtureRows(t, "pypi.json")); ok {
		t.Error("3.1.x is not PEP 440")
	}
	if _, ok := matchAdvisories("rubygems", "~> 2.2", fixtureRows(t, "rubygems.json")); ok {
		t.Error("~> 2.2 is not a gem version")
	}
}
