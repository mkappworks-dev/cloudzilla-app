package pages_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func renderOrg(t *testing.T, data view.OrgData) string {
	t.Helper()
	var sb strings.Builder
	if err := pages.Org(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	return sb.String()
}

func orgFixture() view.OrgData {
	return view.OrgData{
		Org:  model.Organization{ID: 1, Name: "acme", DisplayName: "Acme Inc"},
		Tabs: view.OrgSubnavInfo{Active: "overview", OrgName: "acme", IsMember: true},
		Repos: []model.Repository{
			{ID: 1, OwnerName: "acme", Name: "rocket"},
		},
		Members: []model.OrgMember{
			{ID: 1, OrgID: 1, UserID: 7, Username: "alice", Role: model.OrgRoleOwner},
		},
		MemberCount: 1,
		RecentRepos: []components.PinnedRepoData{{OwnerName: "acme", Name: "rocket"}},
	}
}

func TestOrg_RendersHeaderAndSections(t *testing.T) {
	out := renderOrg(t, orgFixture())

	for _, want := range []string{
		"Acme Inc",
		"@acme",
		"acme/rocket",
		"alice",
		"Recently updated",
		"People",
		`href="/acme?tab=repositories"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("org detail page missing %q", want)
		}
	}
}

// ?tab=repositories is the only place an org's full repo list is reachable,
// so it must swap the "Recently updated" teaser for the full list.
func TestOrg_ShowAllRepos(t *testing.T) {
	data := orgFixture()
	data.ShowAllRepos = true
	out := renderOrg(t, data)

	if !strings.Contains(out, `>Repositories</h2>`) {
		t.Error("repositories view missing Repositories heading")
	}
	if strings.Contains(out, "Recently updated") {
		t.Error("repositories view still shows the Recently updated teaser")
	}
	if !strings.Contains(out, "acme/rocket") {
		t.Error("repositories view missing repo")
	}
}

// Websites saved before validation existed can still hold a javascript: URL.
func TestOrg_UnsafeWebsiteNotLinked(t *testing.T) {
	data := orgFixture()
	data.Org.Website = "javascript:alert(1)"
	out := renderOrg(t, data)

	if strings.Contains(out, `href="javascript:`) {
		t.Error("org page links a javascript: website")
	}
}

func TestOrg_RepoRowsLeaveOutTheOwner(t *testing.T) {
	data := orgFixture()
	data.RecentRepos[0].Private = true
	data.PinnedRepos = []components.PinnedRepoData{{OwnerName: "acme", Name: "lander"}}
	out := renderOrg(t, data)
	if strings.Contains(out, ">acme/") {
		t.Error("a repository repeats the organization in its name")
	}
	for _, want := range []string{`href="/acme/rocket"`, `href="/acme/lander"`, ">rocket<", ">lander<", "Private", "All 1 repository"} {
		if !strings.Contains(out, want) {
			t.Errorf("overview lacks %s", want)
		}
	}
}

func TestOrg_VisibilityFilterWithNoMatches(t *testing.T) {
	data := orgFixture()
	data.ShowAllRepos, data.RepoStatus, data.RecentRepos = true, "private", nil
	out := renderOrg(t, data)
	for _, want := range []string{`<option value="private" selected`, "No repositories match."} {
		if !strings.Contains(out, want) {
			t.Errorf("filtered repositories tab lacks %s", want)
		}
	}
}

func orgWithMembers(n int) view.OrgData {
	data := orgFixture()
	data.Members = make([]model.OrgMember, n)
	for i := range data.Members {
		data.Members[i] = model.OrgMember{ID: int64(i + 1), OrgID: 1, UserID: int64(i + 1), Username: fmt.Sprintf("user%02d", i+1), Role: model.OrgRoleMember}
	}
	data.MemberCount = n
	return data
}

// No /orgs/{org}/people route exists; "View all" must land on the org page's people tab.
func TestOrg_ViewAllPeopleLinksToPeopleTab(t *testing.T) {
	out := renderOrg(t, orgWithMembers(13))

	if !strings.Contains(out, `href="/acme?tab=people"`) {
		t.Error("people sidebar missing View all link to ?tab=people")
	}
	if strings.Contains(out, "/orgs/acme/people") {
		t.Error("people sidebar still links to the nonexistent /orgs/acme/people")
	}
	if !strings.Contains(out, "user06") || strings.Contains(out, "user07") {
		t.Error("overview sidebar should list the first 6 people")
	}
	if strings.Contains(renderOrg(t, orgWithMembers(6)), "View all") {
		t.Error("View all shows when every member is already listed")
	}
}

func TestOrg_ShowAllPeople(t *testing.T) {
	data := orgWithMembers(13)
	data.ShowAllPeople = true
	data.People = data.Members
	out := renderOrg(t, data)

	if !strings.Contains(out, `id="all-people-heading"`) {
		t.Error("people view missing People list")
	}
	for _, want := range []string{`href="/user01"`, `href="/user13"`} {
		if !strings.Contains(out, want) {
			t.Errorf("people view missing member link %s", want)
		}
	}
	if strings.Contains(out, "Recently updated") {
		t.Error("people view still shows the Recently updated teaser")
	}
	if strings.Contains(out, "View all") {
		t.Error("people view links to itself")
	}
}

// The avatar summary repeats the members, so only the Overview shows it; beside a filter it would contradict it.
func TestOrg_PeopleSummaryOnOverviewOnly(t *testing.T) {
	data := orgWithMembers(3)
	if out := renderOrg(t, data); !strings.Contains(out, `id="org-people-heading"`) {
		t.Error("overview lacks the people summary")
	}
	for name, set := range map[string]func(*view.OrgData){
		"people":       func(d *view.OrgData) { d.ShowAllPeople = true; d.People = nil; d.PeopleQuery = "zzz" },
		"teams":        func(d *view.OrgData) { d.ShowTeams = true },
		"packages":     func(d *view.OrgData) { d.ShowPackages = true },
		"repositories": func(d *view.OrgData) { d.ShowAllRepos = true },
	} {
		d := orgWithMembers(3)
		set(&d)
		if out := renderOrg(t, d); strings.Contains(out, `id="org-people-heading"`) {
			t.Errorf("%s tab repeats the people summary", name)
		}
	}
}

func TestOrg_PeopleSearch(t *testing.T) {
	data := orgWithMembers(13)
	data.ShowAllPeople = true
	data.People = data.Members[:1]
	data.PeopleQuery = "user01"
	data.PeopleRole = model.OrgRoleMember
	out := renderOrg(t, data)

	for _, want := range []string{
		`name="q"`, `value="user01"`, `<option value="member" selected`, `id="org-people-list"`,
		`1 of 13 members`, `href="/acme?tab=people"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("filtered people view missing %s", want)
		}
	}
	list := out[strings.Index(out, `id="org-people-list"`):]
	list = list[:strings.Index(list, "</section>")]
	if strings.Contains(list, `href="/user02"`) {
		t.Error("filtered people view lists a member the filter excludes")
	}

	data.People = nil
	out = renderOrg(t, data)
	if !strings.Contains(out, "No members match.") {
		t.Error("an empty filtered view needs its empty state")
	}
}

func TestOrg_OutsiderSeesNoPeople(t *testing.T) {
	data := orgWithMembers(3)
	data.Tabs.IsMember = false
	out := renderOrg(t, data)
	for _, hidden := range []string{"user01", "tab=people", "tab=teams", "<aside"} {
		if strings.Contains(out, hidden) {
			t.Errorf("outsider's overview shows %q", hidden)
		}
	}

	data.TopLangs = []components.LangBarItem{{Name: "Go", Percent: 100}}
	if out := renderOrg(t, data); !strings.Contains(out, "Top languages") || strings.Contains(out, "user01") {
		t.Error("outsider's side panel should hold only the languages")
	}
}

func TestOrg_NewRepositoryOnlyOnRepositoriesTab(t *testing.T) {
	data := orgFixture()
	data.CanManage = true
	const link = `href="/repos/new?owner=acme"`
	if strings.Contains(renderOrg(t, data), link) {
		t.Error("overview still has New repository")
	}
	data.ShowAllRepos = true
	if n := strings.Count(renderOrg(t, data), link); n != 1 {
		t.Errorf("repositories tab has %d New repository links, want 1", n)
	}
	data.Repos, data.RecentRepos = nil, nil
	if n := strings.Count(renderOrg(t, data), link); n != 1 {
		t.Errorf("empty repositories tab has %d New repository links, want 1", n)
	}
	data.CanManage = false
	if strings.Contains(renderOrg(t, data), link) {
		t.Error("a non-owner is offered New repository")
	}
}

func TestOrg_TabsCountWhatTheyList(t *testing.T) {
	data := orgFixture()
	data.Tabs.Repos, data.Tabs.Packages, data.Tabs.People, data.Tabs.Teams = 14, 2, 47, 3
	out := renderOrg(t, data)
	for _, want := range []string{`aria-label="14 Repositories"`, `aria-label="2 Packages"`, `aria-label="47 People"`, `aria-label="3 Teams"`} {
		if !strings.Contains(out, want) {
			t.Errorf("tabs lack %s", want)
		}
	}
}

func TestOrg_NewTeamForOwnersOnTeamsTab(t *testing.T) {
	data := orgFixture()
	data.ShowTeams = true
	if strings.Contains(renderOrg(t, data), "team-dialog") {
		t.Error("a plain member is offered New team")
	}
	data.CanManage = true
	out := renderOrg(t, data)
	for _, want := range []string{`hx-post="/api/v1/orgs/acme/teams"`, `hx-target="#org-teams-list"`, `id="org-teams-list"`} {
		if !strings.Contains(out, want) {
			t.Errorf("owner's Teams tab lacks %s", want)
		}
	}
}

func TestOrgTeam_SwitcherNeedsAnotherTeam(t *testing.T) {
	core, docs := model.Team{Name: "Core", Slug: "core"}, model.Team{Name: "Docs", Slug: "docs"}
	data := view.OrgTeamData{Org: model.Organization{Name: "acme"}, Team: core, Teams: []model.Team{core}}
	if page := render(t, pages.OrgTeam(data)); strings.Contains(page, "Switch team") {
		t.Error("the only team offers a switcher")
	}
	data.Teams = append(data.Teams, docs)
	page := render(t, pages.OrgTeam(data))
	for _, want := range []string{`aria-label="Switch team, current: Core"`, `href="/orgs/acme/teams/docs"`} {
		if !strings.Contains(page, want) {
			t.Errorf("team page lacks %s", want)
		}
	}
}

func TestOrgTeam_OwnerGetsSections(t *testing.T) {
	page := render(t, pages.OrgTeam(view.OrgTeamData{Org: model.Organization{Name: "acme"}, Team: model.Team{Name: "Core", Slug: "core"}, CanManage: true}))
	last := -1
	for _, id := range []string{"edit", "members", "repositories", "delete"} {
		if !strings.Contains(page, `href="#`+id+`"`) {
			t.Errorf("no panel link to #%s", id)
		}
		at := strings.Index(page, `<section id="`+id+`"`)
		if at <= last {
			t.Errorf("section %s missing or out of order", id)
		}
		last = at
	}
}
