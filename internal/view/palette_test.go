package view

import (
	"reflect"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
)

func paletteLabels(pages []PalettePage) []string {
	var out []string
	for _, p := range pages {
		out = append(out, p.Label)
	}
	return out
}

func TestPalettePages_Anonymous(t *testing.T) {
	got := paletteLabels(BasePage{}.PalettePages())
	want := []string{"Home", "Explore", "Toggle theme"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("pages = %v, want %v", got, want)
	}
}

func TestPalettePages_SignedIn(t *testing.T) {
	pages := BasePage{CurrentUser: &middleware.Claims{Username: "bob"}}.PalettePages()
	want := []string{"Home", "Explore", "Notifications", "Your profile", "Your repositories", "Your pull requests",
		"Your issues", "Settings", "Toggle theme"}
	if got := paletteLabels(pages); !reflect.DeepEqual(got, want) {
		t.Errorf("pages = %v, want %v", got, want)
	}
	for _, p := range pages {
		switch p.Label {
		case "Your profile":
			if p.Href != "/bob" {
				t.Errorf("profile href = %q", p.Href)
			}
		case "Your pull requests", "Your issues":
			if p.Mode != "#" || !p.Everywhere {
				t.Errorf("%s: mode %q everywhere %v, want # and everywhere", p.Label, p.Mode, p.Everywhere)
			}
		case "Toggle theme":
			if p.Action != "theme" {
				t.Errorf("toggle theme action = %q", p.Action)
			}
		}
	}
}

func TestPalettePages_NeverOffersCreation(t *testing.T) {
	page := repoPage(RepoSubnavInfo{AllowIssues: true, CanWrite: true, CanManage: true})
	for _, p := range page.PalettePages() {
		if strings.HasPrefix(p.Label, "New ") {
			t.Errorf("palette offers %q", p.Label)
		}
	}
}

func TestPalettePages_RepoTabsFollowTheSubnavGates(t *testing.T) {
	all := RepoSubnavInfo{AllowIssues: true, AllowDiscussions: true, AllowProjects: true, AllowWiki: true, ShowActions: true, CanWrite: true, CanManage: true}
	for _, tc := range []struct {
		name string
		info RepoSubnavInfo
		want []string
	}{
		{"everything on", all, []string{"Code", "Pull requests", "Issues", "Milestones", "Actions", "Discussions", "Projects", "Wiki", "Releases", "Packages", "Insights", "Security", "Settings"}},
		{"reader, features off", RepoSubnavInfo{}, []string{"Code", "Pull requests", "Milestones", "Releases", "Packages", "Insights"}},
		{"writer", RepoSubnavInfo{AllowIssues: true, CanWrite: true}, []string{"Code", "Pull requests", "Issues", "Milestones", "Releases", "Packages", "Insights", "Security"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var tabs []string
			for _, p := range repoPage(tc.info).PalettePages() {
				if p.Hint == "alice/app" {
					tabs = append(tabs, p.Label)
				}
			}
			if !reflect.DeepEqual(tabs, tc.want) {
				t.Errorf("tabs = %v, want %v", tabs, tc.want)
			}
		})
	}
}

func TestPalettePages_TabModes(t *testing.T) {
	modes := map[string]string{}
	for _, p := range repoPage(RepoSubnavInfo{AllowIssues: true}).PalettePages() {
		if p.Mode != "" && p.Hint == "alice/app" {
			modes[p.Label] = p.Mode
		}
	}
	want := map[string]string{"Code": "/", "Pull requests": "#", "Issues": "#"}
	if !reflect.DeepEqual(modes, want) {
		t.Errorf("modes = %v, want %v", modes, want)
	}
}

func TestPaletteScope(t *testing.T) {
	bob := &middleware.Claims{Username: "bob"}
	for _, tc := range []struct {
		name        string
		base        BasePage
		owner, repo string
	}{
		{"none", BasePage{CurrentUser: bob}, "", ""},
		{"repository", repoPage(RepoSubnavInfo{}), "alice", "app"},
		{"owner page", BasePage{CurrentUser: bob, OwnerContext: "acme"}, "acme", ""},
		{"your own page", BasePage{CurrentUser: bob, OwnerContext: "bob"}, "", ""},
		{"anonymous owner page", BasePage{OwnerContext: "acme"}, "acme", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, repo := tc.base.PaletteScope()
			if owner != tc.owner || repo != tc.repo {
				t.Errorf("scope = %q/%q, want %q/%q", owner, repo, tc.owner, tc.repo)
			}
		})
	}
}

func TestPaletteRecent(t *testing.T) {
	if v := (BasePage{}).PaletteRecent(); v != nil {
		t.Errorf("plain page records %v", v)
	}
	if v := repoPage(RepoSubnavInfo{}).PaletteRecent(); v == nil || v.Kind != "repo" || v.URL != "/alice/app" {
		t.Errorf("repository page records %v", v)
	}
	b := repoPage(RepoSubnavInfo{}).WithVisit("issue", "Boom", "/alice/app/issues/3", 3)
	if v := b.PaletteRecent(); v == nil || v.Kind != "issue" || v.Number != 3 {
		t.Errorf("issue page records %v", v)
	}
}
