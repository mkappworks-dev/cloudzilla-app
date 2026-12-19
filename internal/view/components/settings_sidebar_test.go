package components

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func renderSettingsSidebar(t *testing.T, d SettingsSidebarData) string {
	t.Helper()
	var buf bytes.Buffer
	if err := SettingsSidebar(d).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render error: %v", err)
	}
	return buf.String()
}

func TestSettingsSidebar(t *testing.T) {
	items := []SettingsSidebarItem{
		{Label: "General", Href: "#general", Key: "general"},
		{Label: "Delete repository", Href: "#delete", Key: "delete", Danger: true},
		{Label: "Access", Href: "#access", Key: "access"},
		{Label: "Members", Href: "#members", Key: "members", Count: "7"},
	}
	out := renderSettingsSidebar(t, SettingsSidebarData{Items: items, Active: "access"})

	if n := strings.Count(out, `aria-label="Settings sections"`); n != 3 {
		t.Errorf("want the aside and both menus labelled Settings sections, got %d", n)
	}
	// One copy of the menu is the picker below lg, the other the sidebar; each marks the current section once.
	if n := strings.Count(out, `aria-current="page"`); n != 2 {
		t.Errorf("want aria-current once per menu, got %d", n)
	}
	if !strings.Contains(out, `<span data-settings-current class="min-w-0 truncate font-medium text-foreground">Access</span>`) {
		t.Errorf("picker summary does not name the current section")
	}
	if strings.Count(out, "Danger zone") != 2 {
		t.Errorf("want a Danger zone heading in the picker and the sidebar")
	}
	sidebar := out[strings.Index(out, `class="max-lg:hidden`):]
	if strings.Index(sidebar, "#delete") < strings.Index(sidebar, "#members") {
		t.Errorf("danger items must come after every other item")
	}
	if !strings.Contains(out, ">7</span>") {
		t.Errorf("missing the Members count")
	}
}

func TestSettingsSidebarDefaultsToFirstItem(t *testing.T) {
	out := renderSettingsSidebar(t, SettingsSidebarData{Items: []SettingsSidebarItem{
		{Label: "Profile", Href: "#profile"},
		{Label: "Email", Href: "#email"},
	}})
	if n := strings.Count(out, `aria-current="page"`); n != 2 {
		t.Fatalf("want aria-current once per menu, got %d", n)
	}
	if !strings.Contains(out, `href="#profile" data-label="Profile" aria-current="page"`) {
		t.Errorf("first item is not current: %s", out)
	}
}
