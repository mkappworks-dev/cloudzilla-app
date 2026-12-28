package view

import (
	"reflect"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func createLabels(groups []CreateGroup) map[string][]string {
	out := map[string][]string{}
	for _, g := range groups {
		for _, it := range g.Items {
			out[g.Label] = append(out[g.Label], it.Label)
		}
	}
	return out
}

func repoPage(info RepoSubnavInfo) BasePage {
	info.OwnerName, info.RepoName = "alice", "app"
	return BasePage{CurrentUser: &middleware.Claims{Username: "bob"}, RepoSubnav: &info}
}

var alwaysItems = []string{"New repository", "Import repository", "New gist", "New organization"}

func TestCreateMenu_AnonymousAndSetupPendingGetNothing(t *testing.T) {
	if got := (BasePage{}).CreateMenu(); got != nil {
		t.Errorf("anonymous menu = %v, want none", got)
	}
	if got := (BasePage{CurrentUser: &middleware.Claims{}, SetupPending: true}).CreateMenu(); got != nil {
		t.Errorf("setup-pending menu = %v, want none", got)
	}
}

func TestCreateMenu_PlainPageHasOnlyTheAlwaysGroup(t *testing.T) {
	got := createLabels(BasePage{CurrentUser: &middleware.Claims{}}.CreateMenu())
	want := map[string][]string{"": alwaysItems}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("menu = %v, want %v", got, want)
	}
}

func TestCreateMenu_Repo(t *testing.T) {
	no := components.ContributionNotice{Message: "No."}
	refused := func(actions ...model.ContributionAction) map[model.ContributionAction]components.ContributionNotice {
		out := map[model.ContributionAction]components.ContributionNotice{}
		for _, a := range actions {
			out[a] = no
		}
		return out
	}
	all := RepoSubnavInfo{AllowIssues: true, AllowDiscussions: true, AllowWiki: true, CanWrite: true, DefaultBranch: "main"}
	for _, tc := range []struct {
		name string
		info RepoSubnavInfo
		want []string
	}{
		{"writer", all, []string{"New issue", "New pull request", "New discussion", "New file", "New release", "New milestone", "New wiki page"}},
		{"reader", RepoSubnavInfo{AllowIssues: true, AllowDiscussions: true, AllowWiki: true, DefaultBranch: "main", Refused: refused(model.ContributeDiscussions)}, []string{"New issue", "New pull request"}},
		{"banned reader", RepoSubnavInfo{AllowIssues: true, AllowDiscussions: true, DefaultBranch: "main", Refused: refused(model.ContributionActions...)}, nil},
		{"mirror", RepoSubnavInfo{AllowIssues: true, AllowDiscussions: true, AllowWiki: true, CanWrite: true, DefaultBranch: "main", IsMirror: true, ContentReadOnly: true},
			[]string{"New issue", "New discussion", "New milestone", "New wiki page"}},
		{"archived", RepoSubnavInfo{AllowIssues: true, AllowDiscussions: true, AllowWiki: true, CanWrite: true, DefaultBranch: "main", ContentReadOnly: true},
			[]string{"New issue", "New pull request", "New discussion", "New milestone", "New wiki page"}},
		{"features off", RepoSubnavInfo{CanWrite: true, DefaultBranch: "main"}, []string{"New pull request", "New file", "New release"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := createLabels(repoPage(tc.info).CreateMenu())
			if !reflect.DeepEqual(got["This repository"], tc.want) {
				t.Errorf("repository group = %v, want %v", got["This repository"], tc.want)
			}
			if !reflect.DeepEqual(got[""], alwaysItems) {
				t.Errorf("always group = %v", got[""])
			}
		})
	}
}

func TestCreateMenu_NewFileFollowsDefaultBranch(t *testing.T) {
	groups := repoPage(RepoSubnavInfo{CanWrite: true, DefaultBranch: "release/1.x"}).CreateMenu()
	for _, it := range groups[0].Items {
		if it.Label == "New file" && it.Href != "/alice/app/new/release/1.x" {
			t.Errorf("New file href = %q", it.Href)
		}
	}
}

func TestCreateMenu_OrgPage(t *testing.T) {
	orgs := []OrgEntry{
		{Org: model.Organization{Name: "acme"}, Role: model.OrgRoleOwner},
		{Org: model.Organization{Name: "globex"}, Role: model.OrgRoleMember},
	}
	for _, tc := range []struct {
		owner string
		want  []string
	}{
		{"acme", []string{"New repository in acme"}},
		{"globex", nil},
		{"stranger", nil},
	} {
		b := BasePage{CurrentUser: &middleware.Claims{}, UserOrgs: orgs, OwnerContext: tc.owner}
		got := createLabels(b.CreateMenu())
		if !reflect.DeepEqual(got[tc.owner], tc.want) {
			t.Errorf("%s group = %v, want %v", tc.owner, got[tc.owner], tc.want)
		}
	}
	b := BasePage{CurrentUser: &middleware.Claims{}, UserOrgs: orgs, OwnerContext: "acme"}
	if href := b.CreateMenu()[0].Items[0].Href; href != "/repos/new?owner=acme" {
		t.Errorf("href = %q", href)
	}
}

func TestCreateMenu_AlwaysGroupHasDistinctIcons(t *testing.T) {
	groups := BasePage{CurrentUser: &middleware.Claims{}}.CreateMenu()
	seen := map[string]string{}
	for _, it := range groups[len(groups)-1].Items {
		if prev, dup := seen[it.Icon]; dup {
			t.Errorf("%q and %q share the %q icon", prev, it.Label, it.Icon)
		}
		seen[it.Icon] = it.Label
	}
}
