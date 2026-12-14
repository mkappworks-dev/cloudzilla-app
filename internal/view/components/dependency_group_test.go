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
		"bg-muted text-muted-foreground",
		"bg-success/15 text-success",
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
	if strings.Contains(buf.String(), "prod") || strings.Contains(buf.String(), ">Type<") {
		t.Errorf("a manager without a dev split must not label rows prod: %s", buf.String())
	}
}
