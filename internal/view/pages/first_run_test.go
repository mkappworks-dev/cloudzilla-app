package pages_test

import (
	"html"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func emptyRepoData(owner string, canWrite bool) view.RepoData {
	return view.RepoData{
		Owner:     owner,
		RepoName:  "r",
		Repo:      model.Repository{DefaultBranch: "trunk"},
		CanWrite:  canWrite,
		CloneHTTP: "http://localhost/" + owner + "/r.git",
		CloneSSH:  "git@localhost:" + owner + "/r.git",
	}
}

func TestRepo_EmptyRepoShowsWritersHowToPush(t *testing.T) {
	out := render(t, pages.Repo(emptyRepoData("alice", true)))
	for _, want := range []string{
		`id="empty-clone-url"`,
		"git remote add origin",
		"git push -u origin trunk",
		"git init -b trunk",
		`href="/settings#ssh-keys"`,
		`href="/settings#tokens"`,
		"/alice/r/new/trunk",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("writer's empty repo lacks %q", want)
		}
	}
	if strings.Contains(out, "origin \n") || strings.Contains(out, " \ngit") {
		t.Error("push commands carry trailing spaces that a copy would keep")
	}
}

func TestRepo_EmptyRepoQuotesABranchForTheShell(t *testing.T) {
	data := emptyRepoData("alice", true)
	data.Repo.DefaultBranch = "x;curl$(id)|sh'"
	out := html.UnescapeString(render(t, pages.Repo(data)))
	for _, want := range []string{`git push -u origin 'x;curl$(id)|sh'\''`, `git init -b 'x;curl$(id)|sh'\''`, `echo '# r' > README.md`} {
		if !strings.Contains(out, want) {
			t.Errorf("commands lack %q", want)
		}
	}
}

func TestRepo_EmptyRepoKeepsReadersOnThePlainNotice(t *testing.T) {
	out := render(t, pages.Repo(emptyRepoData("alice", false)))
	if !strings.Contains(out, "This repository is empty.") {
		t.Error("reader lost the empty notice")
	}
	if strings.Contains(out, "empty-clone-url") || strings.Contains(out, "git push -u") {
		t.Error("reader sees push instructions they cannot use")
	}
}

func TestRepo_EmptyRepoSetupKeepsNamesQuoted(t *testing.T) {
	for _, name := range testutil.HostileNames {
		testutil.AssertNameStaysQuoted(t, render(t, pages.Repo(emptyRepoData(name, true))), name)
	}
}

func TestHome_FirstRunListsGetStartedSteps(t *testing.T) {
	signedIn := view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "alice"}}
	cases := []struct {
		name string
		data view.HomeData
		want bool
	}{
		{"new account", view.HomeData{BasePage: signedIn}, true},
		{"has a repository", view.HomeData{BasePage: signedIn, Recent: []model.Repository{{OwnerName: "alice", Name: "r"}}}, false},
		{"repos failed to load", view.HomeData{BasePage: signedIn, LoadWarnings: []string{"repositories"}}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := render(t, pages.Home(tc.data))
			got := strings.Contains(out, "Get started") && strings.Contains(out, `href="/repos/import"`)
			if got != tc.want {
				t.Errorf("Get started shown = %v, want %v", got, tc.want)
			}
		})
	}
}
