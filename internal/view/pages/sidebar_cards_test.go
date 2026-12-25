package pages_test

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func viewerPage(username string) view.BasePage {
	if username == "" {
		return view.BasePage{}
	}
	return view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: username}}
}

func TestSidebars_ButtonsByViewer(t *testing.T) {
	issue := func(user string, write bool) templ.Component {
		return pages.IssueDetail(view.IssueDetailData{
			BasePage: viewerPage(user), Owner: "acme", RepoName: "widgets", CanWrite: write, CanManage: write,
			Issue: model.Issue{Number: 3, Title: "Crash", State: model.IssueStateOpen}, ThreadSubscription: threadSub("issues", "", ""),
		})
	}
	discussion := func(user string, write bool) templ.Component {
		return pages.DiscussionDetail(view.DiscussionDetailData{
			BasePage: viewerPage(user), Owner: "acme", RepoName: "widgets", CanWrite: write,
			Discussion: model.Discussion{Number: 3, Title: "SSH certs"}, ThreadSubscription: threadSub("discussions", "", ""),
		})
	}
	milestone := func(user string, write bool) templ.Component {
		return pages.MilestoneDetail(view.MilestoneDetailData{
			BasePage: viewerPage(user), Owner: "acme", RepoName: "widgets", CanWrite: write,
			Milestone: model.Milestone{Number: 3, Title: "v1", State: "open"}, Tab: "issues", State: "open",
		})
	}
	release := func(write bool) templ.Component {
		return pages.ReleaseDetail(view.ReleaseDetailData{
			BasePage: viewerPage("daisy"), Owner: "acme", RepoName: "widgets", CanWrite: write,
			Release: model.Release{ID: 7, TagName: "v1", IsDraft: true, AuthorName: "daisy"},
		})
	}
	pkg := func(del bool) templ.Component {
		return pages.PackageDetail(view.PackageDetailData{
			BasePage: viewerPage("daisy"), CanWrite: del, CanDelete: del,
			Repo: model.Repository{OwnerName: "acme", Name: "widgets"},
		})
	}
	subscribe, manage := `id="thread-subscription"`, `id="maintainer-section"`
	closeMS, deleteMS := "<span>Close milestone</span>", "<span>Delete milestone</span>"
	publish, prerelease := "rel-publish-dialog", "rel-demote-dialog"
	deleteRel, deletePkg := "rel-delete-dialog", "pkg-delete-dialog"
	cases := []struct {
		name          string
		page          templ.Component
		present, gone []string
	}{
		{"issue/writer", issue("daisy", true), []string{subscribe, manage}, nil},
		{"issue/reader", issue("daisy", false), []string{subscribe}, []string{manage}},
		{"issue/signed out", issue("", false), nil, []string{subscribe, manage}},
		{"discussion/writer", discussion("daisy", true), []string{subscribe}, nil},
		{"discussion/reader", discussion("daisy", false), []string{subscribe}, nil},
		{"discussion/signed out", discussion("", false), nil, []string{subscribe}},
		{"milestone/writer", milestone("daisy", true), []string{closeMS, deleteMS}, nil},
		{"milestone/reader", milestone("daisy", false), nil, []string{closeMS, deleteMS}},
		{"release/writer", release(true), []string{publish, prerelease, deleteRel}, nil},
		{"release/reader", release(false), nil, []string{publish, prerelease, deleteRel}},
		{"package/may delete", pkg(true), []string{deletePkg}, nil},
		{"package/reader", pkg(false), nil, []string{deletePkg}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := renderToString(t, c.page)
			for _, s := range c.present {
				if !strings.Contains(out, s) {
					t.Errorf("missing %q", s)
				}
			}
			for _, s := range c.gone {
				if strings.Contains(out, s) {
					t.Errorf("unexpected %q", s)
				}
			}
			wantCards := min(len(c.present), 1)
			if got := strings.Count(out, components.SidebarButtonCardClass); got != wantCards {
				t.Errorf("button cards = %d, want %d", got, wantCards)
			}
		})
	}
}

func TestRepo_HeaderAndActions(t *testing.T) {
	signedOut := emptyRepoData("alice", false)
	signedOut.CurrentUser = nil
	signedOut.IsFork, signedOut.ForkOfPath = true, "acme/upstream"
	signedOut.Repo.Description = "A compass"
	signedOut.StarCount = 1234
	repo := "/" + signedOut.Owner + "/" + signedOut.RepoName
	signedIn := signedOut
	signedIn.CurrentUser = &middleware.Claims{UserID: 1, Username: "alice"}
	signedIn.IsStarred = true

	for name, c := range map[string]struct {
		data view.RepoData
		want []string
	}{
		"signed out": {signedOut, []string{`href="/login"`, `href="` + view.WithNext("/login", repo+"/fork") + `"`, `href="` + repo + `/stargazers"`}},
		"signed in":  {signedIn, []string{`href="` + repo + `/fork"`, "Unstar", ">1234</span>", `href="` + repo + `/stargazers"`}},
	} {
		t.Run(name, func(t *testing.T) {
			out := render(t, pages.Repo(c.data))
			for _, once := range []string{"<h1", `id="watch-button"`, `id="star-button"`, `id="fork-button"`, "Forked from"} {
				if got := strings.Count(out, once); got != 1 {
					t.Errorf("%q appears %d times, want 1", once, got)
				}
			}
			for _, s := range c.want {
				if !strings.Contains(out, s) {
					t.Errorf("missing %q", s)
				}
			}
		})
	}
}

func TestCodePages_ShareOnePath(t *testing.T) {
	crumbs := []service.BreadcrumbPart{{Name: "acme", URL: "/acme"}, {Name: "widgets", URL: "/acme/widgets"}, {Name: "cmd", URL: "/acme/widgets/tree/main/cmd"}}
	h1 := func(page templ.Component) string {
		out := render(t, page)
		from, to := strings.Index(out, "<h1"), strings.Index(out, "</h1>")
		if from < 0 || to < 0 {
			t.Fatal("no h1")
		}
		return out[from:to]
	}
	base := viewerPage("daisy")
	tree := h1(pages.Tree(view.TreeData{BasePage: base, Owner: "acme", RepoName: "widgets", Ref: "main", Path: "cmd", Breadcrumbs: crumbs}))
	blob := h1(pages.Blob(view.BlobData{BasePage: base, Owner: "acme", RepoName: "widgets", Ref: "main", Path: "cmd", Breadcrumbs: crumbs}))
	blame := h1(pages.Blame(view.BlameData{BasePage: base, Owner: "acme", RepoName: "widgets", Ref: "main", Path: "cmd", Breadcrumbs: crumbs}))
	if tree != blob || tree != blame {
		t.Errorf("paths differ:\ntree  %s\nblob  %s\nblame %s", tree, blob, blame)
	}
	if strings.Contains(tree, `href="/acme"`) || !strings.Contains(tree, `href="/acme/widgets"`) {
		t.Errorf("path should start at the repository: %s", tree)
	}
	if !strings.Contains(tree, `<span aria-current="page"`) {
		t.Errorf("last part should be the current item: %s", tree)
	}
}

func TestSidebarPeople(t *testing.T) {
	names := []string{"ghost", "daisy", "kiyo", "malith", "priya", "rchen", "tomas", "yumi"}
	row := render(t, components.SidebarPeople(components.SidebarAccounts(names)))
	for _, want := range []string{`data-fold="6"`, `title="daisy" aria-label="daisy"`, `title="ghost"`} {
		if !strings.Contains(row, want) {
			t.Errorf("row missing %q", want)
		}
	}
	if strings.Contains(row, `href="/ghost"`) {
		t.Error("the ghost has no profile to link to")
	}
	if one := render(t, components.SidebarPeople(components.SidebarAccounts(names[1:2]))); !strings.Contains(one, ">daisy</span>") {
		t.Errorf("one person should keep their name: %s", one)
	}
}
