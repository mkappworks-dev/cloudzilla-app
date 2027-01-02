package view

import (
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestPaletteSections_OnlyWhatTheViewerCanOpen(t *testing.T) {
	bob := &middleware.Claims{Username: "bob"}
	root := &middleware.Claims{Username: "root", IsSuperadmin: true}
	page := func(u *middleware.Claims, owner string, org bool, info RepoSubnavInfo) BasePage {
		info.OwnerName, info.RepoName = owner, "app"
		return BasePage{CurrentUser: u, OwnerContext: owner, OwnerIsOrg: org, RepoSubnav: &info, CIEnabled: true}
	}
	member := func(b BasePage, role model.OrgRole) BasePage {
		b.UserOrgs = []OrgEntry{{Org: model.Organization{Name: "other"}, Role: model.OrgRoleOwner}, {Org: model.Organization{Name: "acme"}, Role: role}}
		return b
	}
	manage := RepoSubnavInfo{CanWrite: true, CanManage: true}
	inAdminMode := page(root, "acme", true, manage)
	inAdminMode.AdminMode = &AdminModeInfo{}
	repo, org, account, admin := "Repository settings", "Organization settings", "Account settings", "Admin"

	for _, tc := range []struct {
		name   string
		base   BasePage
		places []string
		owner  bool
	}{
		{"signed out", BasePage{}, nil, false},
		{"signed out, repository", page(nil, "acme", true, RepoSubnavInfo{}), []string{"Insights"}, false},
		{"signed in", BasePage{CurrentUser: bob}, []string{account}, false},
		{"reader", page(bob, "alice", false, RepoSubnavInfo{}), []string{"Insights", account}, false},
		{"writer", page(bob, "alice", false, RepoSubnavInfo{CanWrite: true}), []string{"Security", "Insights", account}, false},
		{"collaborator with the admin role", page(bob, "alice", false, manage), []string{repo, "Security", "Insights", account}, false},
		{"owner", page(bob, "bob", false, manage), []string{repo, "Security", "Insights", account}, true},
		{"organization member who manages the repository", member(page(bob, "acme", true, manage), model.OrgRoleMember), []string{repo, "Security", "Insights", account}, false},
		{"organization owner", member(page(bob, "acme", true, manage), model.OrgRoleOwner), []string{repo, "Security", "Insights", org, "Organization", account}, true},
		{"user named like the organization", page(&middleware.Claims{Username: "acme"}, "acme", true, RepoSubnavInfo{}), []string{"Insights", account}, false},
		{"superadmin, admin mode off", page(root, "acme", true, RepoSubnavInfo{}), []string{"Insights", account, admin, admin, admin}, false},
		{"superadmin, admin mode on", inAdminMode, []string{repo, "Security", "Insights", org, "Organization", account, admin, admin, admin}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var places []string
			owner := false
			for _, g := range tc.base.PaletteSections() {
				places = append(places, g.Place)
				if g.Place == repo {
					owner = slices.ContainsFunc(g.Sections, func(s Section) bool { return s.Path == "#delete" })
				}
			}
			if !slices.Equal(places, tc.places) {
				t.Errorf("places = %v, want %v", places, tc.places)
			}
			if owner != tc.owner {
				t.Errorf("owner-only sections listed = %v, want %v", owner, tc.owner)
			}
		})
	}
}

func TestPaletteSections_FollowTheInstanceAndTheRepository(t *testing.T) {
	paths := func(b BasePage) string {
		var sb strings.Builder
		for _, g := range b.PaletteSections() {
			for _, s := range g.Sections {
				sb.WriteString(g.Base + s.Path + "\n")
			}
		}
		return sb.String()
	}
	b := BasePage{
		CurrentUser: &middleware.Claims{Username: "bob", IsSuperadmin: true}, OwnerContext: "bob",
		RepoSubnav: &RepoSubnavInfo{OwnerName: "bob", RepoName: "app", CanWrite: true, CanManage: true},
	}
	gated := []string{"/bob/app/settings#mirror\n", "/bob/app/settings#ci\n", "/bob/app/settings#runners\n", "/admin/runners\n"}
	off := paths(b)
	b.CIEnabled, b.RepoSubnav.IsMirror = true, true
	on := paths(b)
	for _, p := range gated {
		if strings.Contains(off, p) || !strings.Contains(on, p) {
			t.Errorf("%q: listed while off %v, while on %v", p, strings.Contains(off, p), strings.Contains(on, p))
		}
	}
}
