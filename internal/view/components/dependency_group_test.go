package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestDependencyGroup_RendersRows(t *testing.T) {
	d := DependencyGroupData{
		PackageMgr:  "go",
		Label:       "go.mod",
		Manifest:    "go.mod",
		ManifestURL: "/acme/widgets/blob/main/go.mod",
		TracksDev:   true,
		Rows: []DependencyRow{
			{Package: "github.com/foo/bar", Version: "v1.2.3", IsDev: false},
			{Package: "github.com/baz/qux", Version: "v0.9.0", IsDev: true},
		},
	}

	var buf bytes.Buffer
	if err := DependencyGroup(d).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()

	for _, want := range []string{
		"github.com/foo/bar",
		"v1.2.3",
		"github.com/baz/qux",
		"v0.9.0",
		"border-foreground/25 text-foreground\">prod<",
		"border-foreground/25 text-foreground\">dev<",
		`href="/acme/widgets/blob/main/go.mod"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in output:\n%s", want, out)
		}
	}
}

func TestDependencyGroup_NoTypeColumnWhenManifestHasNoDevSplit(t *testing.T) {
	var buf bytes.Buffer
	d := DependencyGroupData{PackageMgr: "go", Label: "go.mod", Rows: []DependencyRow{{Package: "a", Version: "v1"}}}
	if err := DependencyGroup(d).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(buf.String(), "prod") || !strings.Contains(buf.String(), `<span class="sr-only">Type</span>`) {
		t.Errorf("a manager without a dev split keeps an empty Type column and labels no row prod: %s", buf.String())
	}
}

func TestDependencyGroup_LinksPackagesWithARegistryURL(t *testing.T) {
	var buf bytes.Buffer
	d := DependencyGroupData{PackageMgr: "npm", Label: "package.json", TracksDev: true, Rows: []DependencyRow{
		{Package: "mermaid", Version: "10.9.0", RegistryURL: "https://www.npmjs.com/package/mermaid"},
		{Package: "internal-lib", Version: "1.0.0"},
	}}
	if err := DependencyGroup(d).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, `<a href="https://www.npmjs.com/package/mermaid" target="_blank" rel="noopener noreferrer"`) {
		t.Errorf("mermaid should link to its registry page: %s", out)
	}
	if strings.Count(out, "<a ") != 1 || !strings.Contains(out, "internal-lib") {
		t.Errorf("a row without a URL renders its name as text: %s", out)
	}
}

func renderGroup(t *testing.T, d DependencyGroupData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := DependencyGroup(d).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	return buf.String()
}

func TestDependencyGroup_AdvisoryVerdicts(t *testing.T) {
	vulnerable := DependencyAdvisory{Checked: true, Severity: "high", Fix: "10.9.3", Items: []DependencyAdvisoryItem{
		{ID: "GHSA-1", URL: "https://osv.dev/vulnerability/GHSA-1", Summary: "XSS", Severity: "high", Affected: "≥ 10.0.0, < 10.9.3", Fixed: "10.9.3"},
		{ID: "GHSA-2", Summary: "ReDoS", Severity: "moderate", Affected: "≤ 10.9.0"},
	}}
	out := renderGroup(t, DependencyGroupData{PackageMgr: "npm", Label: "package.json", TracksDev: true, ShowAdvisories: true, Rows: []DependencyRow{
		{Package: "mermaid", Version: "10.9.0", Advisory: vulnerable},
		{Package: "htmx.org", Version: "2.0.4", Advisory: DependencyAdvisory{Checked: true}},
		{Package: "tailwindcss", Version: "4.1.0", Advisory: DependencyAdvisory{NotChecked: "Not checked", NotCheckedTitle: "The version is a range", Range: true}},
		{Package: "jinja2", Version: "3.1.4", Advisory: DependencyAdvisory{NotChecked: "Not checked: no PyPI feed", NotCheckedTitle: "No PyPI advisory feed is loaded"}},
	}})
	for _, want := range []string{
		`>Advisories</th>`,
		`bg-destructive/15 text-destructive border-destructive/30">2 · high</span>`,
		`<span class="text-xs text-success">Fix: 10.9.3</span>`,
		`<a href="https://osv.dev/vulnerability/GHSA-1" target="_blank" rel="noopener noreferrer" class="font-mono hover:underline">GHSA-1</a>`,
		`<span class="font-mono">GHSA-2</span>`,
		`· Fixed in <span class="font-mono">10.9.3</span>`,
		`· No fixed version`,
		`>No known advisories</span>`,
		`title="The version is a range">Not checked</span>`,
		`title="No PyPI advisory feed is loaded">Not checked: no PyPI feed</span>`,
		`Not checked: the manifest gives a version range or no version`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Count(out, "<details") != 1 {
		t.Errorf("only the vulnerable row opens details")
	}
	if strings.Contains(out, "any release is accepted") {
		t.Errorf("with advisories shown, the not-checked footnote replaces the any-version one")
	}
}

func TestDependencyGroup_SeverityTones(t *testing.T) {
	for severity, tone := range map[string]string{
		"critical": "text-destructive", "high": "text-destructive", "moderate": "text-warning",
		"low": "text-foreground/75", "unknown": "text-foreground/75",
	} {
		out := renderGroup(t, DependencyGroupData{PackageMgr: "go", ShowAdvisories: true, Rows: []DependencyRow{{Package: "a", Version: "v1.0.0",
			Advisory: DependencyAdvisory{Checked: true, Severity: severity, Items: []DependencyAdvisoryItem{{ID: "X", Severity: severity}}}}}})
		if !strings.Contains(out, tone+" ") || !strings.Contains(out, ">1 · "+severity+"</span>") {
			t.Errorf("%s badge should be %s with its name in the text: %s", severity, tone, out)
		}
	}
}

func TestDependencyGroup_NoAdvisoriesColumnWithoutAFeed(t *testing.T) {
	out := renderGroup(t, DependencyGroupData{PackageMgr: "npm", TracksDev: true, Rows: []DependencyRow{{Package: "a"}}})
	if strings.Contains(out, "Advisories") || strings.Contains(out, "Not checked") {
		t.Errorf("no Advisories column without a feed: %s", out)
	}
	if !strings.Contains(out, "any release is accepted") {
		t.Errorf("the any-version footnote stays as today: %s", out)
	}
}
