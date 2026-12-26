package view_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func summaries() []model.PackageSummary {
	return []model.PackageSummary{
		{Package: model.Package{Type: model.PackageTypeContainer, Name: "cloudzilla-server"}},
		{Package: model.Package{Type: model.PackageTypeGeneric, Name: "cz-cli"}},
		{Package: model.Package{Type: model.PackageTypeContainer, Name: "runner"}},
	}
}

func names(l []model.PackageSummary) []string {
	out := make([]string, len(l))
	for i, p := range l {
		out[i] = p.Name
	}
	return out
}

func TestFilterPackages(t *testing.T) {
	tests := []struct {
		name, typ, q string
		want         []string
		counts       view.PackageCounts
	}{
		{"all", "", "", []string{"cloudzilla-server", "cz-cli", "runner"}, view.PackageCounts{All: 3, Container: 2, Generic: 1}},
		{"type", "generic", "", []string{"cz-cli"}, view.PackageCounts{All: 3, Container: 2, Generic: 1}},
		{"name ignores case and counts follow it", "", "CLOUD", []string{"cloudzilla-server"}, view.PackageCounts{All: 1, Container: 1}},
		{"type and name", "container", "r", []string{"cloudzilla-server", "runner"}, view.PackageCounts{All: 2, Container: 2}},
		{"unknown type is all", "maven", "", []string{"cloudzilla-server", "cz-cli", "runner"}, view.PackageCounts{All: 3, Container: 2, Generic: 1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			shown, counts := view.FilterPackages(summaries(), tc.typ, tc.q)
			if got := names(shown); len(got) != len(tc.want) || (len(got) > 0 && got[0] != tc.want[0]) || counts != tc.counts {
				t.Errorf("FilterPackages = %v %+v, want %v %+v", got, counts, tc.want, tc.counts)
			}
		})
	}
}

func TestPullCommand(t *testing.T) {
	tag := func(n string) model.TagRow { return model.TagRow{Name: n, Digest: "sha256:aa"} }
	untagged := []model.ManifestRow{{Digest: "sha256:bb"}}
	tests := []struct {
		name     string
		tags     []model.TagRow
		untagged []model.ManifestRow
		newest   string
		want     string
	}{
		{"newest tag", []model.TagRow{tag("v1"), tag("v2")}, nil, "v2", "docker pull git.example/o/img:v2"},
		{"falls back to the first tag", []model.TagRow{tag("v1")}, nil, "gone", "docker pull git.example/o/img:v1"},
		{"digest when only untagged", nil, untagged, "", "docker pull git.example/o/img@sha256:bb"},
		{"image only when empty", nil, nil, "", "docker pull git.example/o/img"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := view.PullCommand("git.example", "o", "img", tc.tags, tc.untagged, tc.newest); got != tc.want {
				t.Errorf("PullCommand = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRegistryHost(t *testing.T) {
	for in, want := range map[string]string{"http://localhost:8080": "localhost:8080", "https://git.example.com/": "git.example.com", "": ""} {
		if got := view.RegistryHost(in); got != want {
			t.Errorf("RegistryHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPullTag(t *testing.T) {
	d := view.PackageDetailData{Host: "cz.example:8080", Pkg: model.PackageSummary{Package: model.Package{Name: "app/web"}, OwnerName: "ada"}}
	if got, want := d.PullTag("0.4"), "docker pull cz.example:8080/ada/app/web:0.4"; got != want {
		t.Errorf("PullTag = %q, want %q", got, want)
	}
}

func TestTagBuilds(t *testing.T) {
	day := func(n int) time.Time { return time.Date(2026, 12, n, 0, 0, 0, 0, time.UTC) }
	tags := []model.TagRow{
		{Name: "0.10", Digest: "b", PullCount: 1, UpdatedAt: day(10)},
		{Name: "0.10.0", Digest: "b", PullCount: 2, Publisher: "ada", UpdatedAt: day(11)},
		{Name: "0.2", Digest: "a", UpdatedAt: day(2)},
		{Name: "latest", Digest: "c", UpdatedAt: day(12)},
		{Name: "v0.11.0", Digest: "c", UpdatedAt: day(12)},
	}
	var got []string
	builds := view.TagBuilds(tags)
	for _, b := range builds {
		got = append(got, b.Digest+": "+strings.Join(b.Tags, " "))
	}
	if want := []string{"c: latest v0.11.0", "b: 0.10.0 0.10", "a: 0.2"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if b := builds[1]; b.PullCount != 3 || b.Publisher != "ada" || !b.UpdatedAt.Equal(day(11)) {
		t.Errorf("build of 0.10 = %+v", b)
	}
	for newest, want := range map[string]string{"0.10.0": "b", "gone": "c"} {
		d := view.PackageDetailData{Tags: tags}
		d.Pkg.LatestVersion = newest
		if got := d.PinDigest(); got != want {
			t.Errorf("with %s newest the pin is %s, want %s", newest, got, want)
		}
	}
}
