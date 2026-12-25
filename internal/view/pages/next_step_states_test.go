package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func requireAll(t *testing.T, name, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("%s missing %q", name, w)
		}
	}
}

func TestEmptyStates_PointToTheNextStep(t *testing.T) {
	owner := orgFixture()
	owner.CanManage = true
	owner.Tabs = view.OrgSubnavInfo{OrgName: "acme", IsMember: true, CanManage: true}
	owner.RecentRepos, owner.PinnedRepos = nil, nil
	requireAll(t, "owner overview", renderOrg(t, owner),
		`href="/repos/new?owner=acme"`, `href="/orgs/acme/settings"`)

	member := owner
	member.CanManage = false
	member.Tabs.CanManage = false
	if out := renderOrg(t, member); strings.Contains(out, "/repos/new?owner=acme") || strings.Contains(out, "/orgs/acme/settings") {
		t.Error("a non-owner is offered owner actions")
	}

	people := owner
	people.ShowAllPeople = true
	requireAll(t, "owner people tab", renderOrg(t, people), `id="invite-member-dialog"`, `hx-post="/api/v1/orgs/acme/members"`, `hx-target="#org-people-list"`,
		`onclick="document.getElementById(&#39;invite-member-dialog&#39;).showModal()"`, `onchange="this.form.requestSubmit()"`)

	requireAll(t, "team repos with nothing to add",
		renderToString(t, fragments.TeamRepos(view.TeamReposFragData{OrgName: "acme", TeamSlug: "core"})),
		`href="/repos/new?owner=acme"`)
	requireAll(t, "team members with no candidates",
		renderToString(t, fragments.TeamMembers(view.TeamMembersFragData{OrgName: "acme", TeamSlug: "core", CanManage: true})),
		`href="/acme?tab=people"`)

	requireAll(t, "token empty state",
		renderToString(t, fragments.TokensList(view.TokensListFragData{})),
		"repo:read", "packages:write", "API reference")

	requireAll(t, "package settings",
		renderToString(t, pages.Settings(view.SettingsData{User: model.User{ID: 1, Username: "alice"}, PackageUsage: "Package storage: 0 B used, no limit set"})),
		"no limit set", "packages:write", "Publishing guide")
}

func TestSettings_SitUnderTheOwnerHeader(t *testing.T) {
	org := renderToString(t, pages.OrgSettings(view.OrgSettingsData{
		Org:  model.Organization{Name: "acme"},
		Tabs: view.OrgSubnavInfo{Active: "settings", OrgName: "acme", IsMember: true, CanManage: true},
	}))
	requireAll(t, "org settings", org, `id="org-name"`, `href="/acme?tab=repositories"`, `href="/orgs/acme/settings" aria-current="page"`)

	account := renderToString(t, pages.Settings(view.SettingsData{
		Profile: view.ProfileHeader{User: model.User{Username: "alice"}, IsOwnProfile: true, Active: "settings"},
	}))
	requireAll(t, "account settings", account, `id="profile-name"`, `href="/alice?tab=stars"`, `href="/settings" aria-current="page"`)
}
