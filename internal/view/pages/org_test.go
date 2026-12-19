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
		Org: model.Organization{ID: 1, Name: "acme", DisplayName: "Acme Inc"},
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
	if strings.Contains(out, "user13") {
		t.Error("overview sidebar should cap avatars at 12")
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
	if strings.Contains(out, `href="/acme?tab=people"`) {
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
