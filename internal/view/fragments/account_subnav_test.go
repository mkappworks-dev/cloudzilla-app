package fragments

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestAccountSubnav_RendersAllTabs(t *testing.T) {
	var buf bytes.Buffer
	if err := AccountSubnav(AccountSubnavData{Active: "overview"}).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	for _, label := range []string{"Overview", "Repositories", "Gists", "Pull requests", "Issues"} {
		if !strings.Contains(out, label) {
			t.Errorf("expected tab %q in output", label)
		}
	}
}

func TestAccountSubnav_MarksOnlyActiveTab(t *testing.T) {
	var buf bytes.Buffer
	if err := AccountSubnav(AccountSubnavData{Active: "pulls"}).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	if got := strings.Count(buf.String(), `aria-current="page"`); got != 1 {
		t.Fatalf("expected exactly 1 active tab, got %d", got)
	}
}

func TestAccountSubnav_RendersCountBadges(t *testing.T) {
	var buf bytes.Buffer
	data := AccountSubnavData{Active: "overview", Counts: map[string]int{"pulls": 12, "issues": 7}}
	if err := AccountSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, ">12<") || !strings.Contains(out, ">7<") {
		t.Errorf("expected count badges 12 and 7 in output")
	}
}

func TestAccountSubnav_OmitsZeroCount(t *testing.T) {
	var buf bytes.Buffer
	data := AccountSubnavData{Active: "overview", Counts: map[string]int{"pulls": 0}}
	if err := AccountSubnav(data).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(buf.String(), ">0<") {
		t.Errorf("zero count should not render a badge")
	}
}

func TestAccountSubnav_TabsAndKeys(t *testing.T) {
	want := []struct{ key, label, href string }{
		{"overview", "Overview", "/"},
		{"repositories", "Repositories", "/repos"},
		{"stars", "Stars", "/stars"},
		{"gists", "Gists", "/gists?tab=private"},
		{"pulls", "Pull requests", "/pulls"},
		{"issues", "Issues", "/issues"},
		{"attention", "Attention", "/attention"},
		{"activity", "Activity", "/activity"},
		{"organizations", "Organizations", "/organizations"},
		{"settings", "Settings", "/settings"},
	}
	var prev int
	for _, w := range want {
		var buf bytes.Buffer
		if err := AccountSubnav(AccountSubnavData{Active: w.key}).Render(context.Background(), &buf); err != nil {
			t.Fatalf("render %s: %v", w.key, err)
		}
		out := buf.String()
		if got := strings.Count(out, `aria-current="page"`); got != 1 {
			t.Errorf("active %q: %d current tabs, want 1", w.key, got)
		}
		active := out[strings.Index(out, `aria-current="page"`):]
		if !strings.Contains(active[:strings.Index(active, "</a>")], w.label) {
			t.Errorf("active %q should mark the %q tab", w.key, w.label)
		}
		link := `href="` + w.href + `"`
		at := strings.Index(out, link)
		if at < 0 {
			t.Errorf("tab %q: missing %s", w.key, link)
		}
		if at < prev {
			t.Errorf("tab %q is out of order", w.key)
		}
		prev = at
	}
}

func TestAccountSubnav_SettingsSitsAtTheRight(t *testing.T) {
	var buf bytes.Buffer
	if err := AccountSubnav(AccountSubnavData{Active: "overview"}).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := buf.String()
	if strings.Count(out, "ml-auto") != 1 || !strings.Contains(out[strings.Index(out, `href="/settings"`):], "ml-auto") {
		t.Errorf("only the Settings tab should be pushed right: %s", out)
	}
}

func TestAccountSubnav_NoExploreGistsTab(t *testing.T) {
	var buf bytes.Buffer
	if err := AccountSubnav(AccountSubnavData{Active: "overview"}).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render: %v", err)
	}
	if strings.Contains(buf.String(), "Explore gists") {
		t.Error("the Explore gists tab belongs to the Explore bar")
	}
}
