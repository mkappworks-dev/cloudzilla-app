package fragments

import (
	"bytes"
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func activeTabLabel(out string) string {
	idx := strings.Index(out, `aria-current="page"`)
	if idx < 0 {
		return ""
	}
	slice := out[idx:]
	end := strings.Index(slice, "</a>")
	if end < 0 {
		return ""
	}
	return slice[:end]
}

func TestRepoSubnav_RendersAllTabsWithHrefs(t *testing.T) {
	data := RepoSubnavData{
		OwnerName:        "alice",
		RepoName:         "demo",
		Active:           "code",
		CanManage:        true,
		AllowIssues:      true,
		AllowDiscussions: true,
		AllowProjects:    true,
		AllowWiki:        true,
	}
	var buf bytes.Buffer
	if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	cases := []struct {
		label, href string
	}{
		{"Code", "/alice/demo"},
		{"Issues", "/alice/demo/issues"},
		{"Pull requests", "/alice/demo/pulls"},
		{"Discussions", "/alice/demo/discussions"},
		{"Projects", "/alice/demo/projects"},
		{"Wiki", "/alice/demo/wiki"},
		{"Releases", "/alice/demo/releases"},
		{"Packages", "/alice/demo/packages"},
		{"Insights", "/alice/demo/pulse"},
		{"Settings", "/alice/demo/settings"},
	}
	for _, c := range cases {
		if !strings.Contains(out, c.label) {
			t.Errorf("expected label %q in output", c.label)
		}
		if !strings.Contains(out, `href="`+c.href+`"`) {
			t.Errorf("expected href=%q for tab %q; output: %s", c.href, c.label, out)
		}
	}
}

func TestRepoSubnav_MarksOnlyActiveTab(t *testing.T) {
	data := RepoSubnavData{OwnerName: "alice", RepoName: "demo", Active: "pull_requests"}
	var buf bytes.Buffer
	if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if got := strings.Count(out, `aria-current="page"`); got != 2 {
		t.Fatalf("expected 1 active tab in the row and 1 in the sheet, got %d; output: %s", got, out)
	}
	active := activeTabLabel(out)
	if !strings.Contains(active, "Pull requests") {
		t.Errorf("expected active tab to contain 'Pull requests'; active region: %q", active)
	}
	for _, wrong := range []string{"Code", "Issues", "Discussions", "Projects", "Wiki", "Releases", "Packages", "Insights", "Settings"} {
		if strings.Contains(active, wrong) {
			t.Errorf("active region should not contain %q; got: %q", wrong, active)
		}
	}
}

func TestRepoSubnav_RendersCountBadges(t *testing.T) {
	data := RepoSubnavData{
		OwnerName:        "alice",
		RepoName:         "demo",
		Active:           "code",
		AllowIssues:      true,
		AllowDiscussions: true,
		AllowProjects:    true,
		AllowWiki:        true,
		Counts: map[string]int{
			"issues":        23,
			"pull_requests": 12,
			"discussions":   5,
			"releases":      3,
		},
	}
	var buf bytes.Buffer
	if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	for _, n := range []string{"23", "12", "5", "3"} {
		if !strings.Contains(out, ">"+n+"<") {
			t.Errorf("expected count badge %q in output", n)
		}
	}
}

const badgeSpanMarker = `class="font-mono text-xs text-muted-foreground ml-0.5"`

func TestRepoSubnav_OmitsZeroCount(t *testing.T) {
	data := RepoSubnavData{
		OwnerName: "alice",
		RepoName:  "demo",
		Active:    "code",
		Counts:    map[string]int{"issues": 0},
	}
	var buf bytes.Buffer
	if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, badgeSpanMarker) {
		t.Errorf("zero count must not render a badge span; output: %s", out)
	}
	if strings.Contains(out, ">0<") {
		t.Errorf("zero-count digit leaked into output; output: %s", out)
	}
}

func TestRepoSubnav_OmitsMissingCount(t *testing.T) {
	data := RepoSubnavData{
		OwnerName: "alice",
		RepoName:  "demo",
		Active:    "code",
		Counts:    map[string]int{"pull_requests": 7},
	}
	var buf bytes.Buffer
	if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if got := strings.Count(out, badgeSpanMarker); got != 2 {
		t.Errorf("expected 1 badge span (pull_requests=7) in the row and 1 in the sheet, got %d; output: %s", got, out)
	}
}

func TestRepoSubnav_NilCountsMapRendersNoBadges(t *testing.T) {
	data := RepoSubnavData{OwnerName: "alice", RepoName: "demo", Active: "code"}
	var buf bytes.Buffer
	if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render with nil Counts: %v", err)
	}
	if strings.Contains(buf.String(), badgeSpanMarker) {
		t.Errorf("nil Counts must render zero badges; output: %s", buf.String())
	}
}

func TestRepoSubnav_HidesSettingsWhenCannotManage(t *testing.T) {
	data := RepoSubnavData{OwnerName: "alice", RepoName: "demo", Active: "code"}
	var buf bytes.Buffer
	if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if strings.Contains(out, "Settings") {
		t.Errorf("Settings tab must not render when CanManage is false; output: %s", out)
	}
	if strings.Contains(out, "/alice/demo/settings") {
		t.Errorf("Settings href must not render when CanManage is false; output: %s", out)
	}
}

func TestRepoSubnav_ShowsSettingsWhenCanManage(t *testing.T) {
	data := RepoSubnavData{OwnerName: "alice", RepoName: "demo", Active: "code", CanManage: true}
	var buf bytes.Buffer
	if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "Settings") {
		t.Errorf("Settings tab must render when CanManage is true; output: %s", out)
	}
	if !strings.Contains(out, `href="/alice/demo/settings"`) {
		t.Errorf("Settings href must render when CanManage is true; output: %s", out)
	}
}

func TestRepoSubnav_InsightsIsUngatedAndSelectable(t *testing.T) {
	var buf bytes.Buffer
	if err := RepoSubnav(RepoSubnavData{OwnerName: "alice", RepoName: "demo", Active: "insights"}).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	if active := activeTabLabel(buf.String()); !strings.Contains(active, "Insights") {
		t.Errorf("expected Insights active; got %q", active)
	}
}

func TestRepoSubnav_PhoneButtonNamesTheCurrentSection(t *testing.T) {
	data := RepoSubnavData{
		OwnerName: "alice", RepoName: "demo",
		AllowIssues: true, AllowDiscussions: true, AllowProjects: true, AllowWiki: true,
		ShowActions: true, CanWrite: true, CanManage: true,
	}
	render := func(active string, counts map[string]int) string {
		data.Active, data.Counts = active, counts
		var buf bytes.Buffer
		if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
			t.Fatalf("render: %v", err)
		}
		_, button, _ := strings.Cut(buf.String(), `aria-controls="repo-sheet"`)
		button, _, _ = strings.Cut(button, "</button>")
		return button
	}
	for key, label := range map[string]string{
		"code": "Code", "pull_requests": "Pull requests", "issues": "Issues", "milestones": "Milestones",
		"actions": "Actions", "discussions": "Discussions", "projects": "Projects", "wiki": "Wiki",
		"releases": "Releases", "packages": "Packages", "insights": "Insights", "security": "Security",
		"settings": "Settings",
	} {
		if got := render(key, nil); !strings.Contains(got, `Repository section: </span>`+label+`</span>`) {
			t.Errorf("%s: button does not name %q: %s", key, label, got)
		}
	}
	if got := render("issues", map[string]int{"issues": 23, "releases": 3}); !strings.Contains(got, ">23<") || strings.Contains(got, ">3<") {
		t.Errorf("button should carry the current section's count only: %s", got)
	}
	if got := render("", nil); !strings.Contains(got, "Repository menu") {
		t.Errorf("button without a current section: %s", got)
	}
}

func TestRepoSubnav_SheetListsTheRowsSections(t *testing.T) {
	hrefs := regexp.MustCompile(`href="([^"]*)"`)
	for _, data := range []RepoSubnavData{
		{Active: "code"},
		{Active: "code", AllowIssues: true, CanWrite: true},
		{Active: "code", AllowIssues: true, AllowDiscussions: true, AllowProjects: true, AllowWiki: true, ShowActions: true, CanWrite: true, CanManage: true},
	} {
		data.OwnerName, data.RepoName = "alice", "demo"
		var buf bytes.Buffer
		if err := RepoSubnav(data).Render(context.Background(), &buf); err != nil {
			t.Fatalf("render: %v", err)
		}
		sheet, row, _ := strings.Cut(buf.String(), "</dialog>")
		got, want := hrefs.FindAllString(sheet, -1), hrefs.FindAllString(row, -1)
		if len(want) == 0 || !slices.Equal(got, want) {
			t.Errorf("sheet lists %v, row lists %v", got, want)
		}
		if has := slices.Contains(got, `href="/alice/demo/settings"`); has != data.CanManage {
			t.Errorf("Settings in the sheet = %v for CanManage %v", has, data.CanManage)
		}
	}
}
