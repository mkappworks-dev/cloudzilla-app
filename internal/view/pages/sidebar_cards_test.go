package pages_test

import (
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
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
			Release: model.Release{ID: 7, TagName: "v1", IsDraft: true}, AuthorName: "daisy",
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
