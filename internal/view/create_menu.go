package view

import (
	"net/url"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type CreateItem struct {
	Label, Href, Icon string
}

type CreateGroup struct {
	Label string
	Items []CreateItem
}

// CreateMenu gates each link the way its target handler does; the handler still re-checks.
func (b BasePage) CreateMenu() []CreateGroup {
	if b.CurrentUser == nil || b.SetupPending {
		return nil
	}
	var groups []CreateGroup
	if r := b.RepoSubnav; r != nil {
		if items := repoCreateItems(r); len(items) > 0 {
			groups = append(groups, CreateGroup{Label: "This repository", Items: items})
		}
	} else if org := b.ownedOrgContext(); org != "" {
		groups = append(groups, CreateGroup{Label: org, Items: []CreateItem{
			{Label: "New repository in " + org, Href: "/repos/new?owner=" + url.QueryEscape(org), Icon: "repo"},
		}})
	}
	return append(groups, CreateGroup{Items: []CreateItem{
		{Label: "New repository", Href: "/repos/new", Icon: "repo"},
		{Label: "Import repository", Href: "/repos/import", Icon: "import"},
		{Label: "New gist", Href: "/gists/new", Icon: "file"},
		{Label: "New organization", Href: "/organizations/new", Icon: "org"},
	}})
}

// PageNewRepo honours ?owner= only for orgs the viewer owns.
func (b BasePage) ownedOrgContext() string {
	for _, e := range b.UserOrgs {
		if e.Role == model.OrgRoleOwner && e.Org.Name == b.OwnerContext {
			return e.Org.Name
		}
	}
	return ""
}

func repoCreateItems(r *RepoSubnavInfo) []CreateItem {
	base := "/" + r.OwnerName + "/" + r.RepoName
	var items []CreateItem
	add := func(ok bool, label, path, icon string) {
		if ok {
			items = append(items, CreateItem{Label: label, Href: base + path, Icon: icon})
		}
	}
	may := func(a model.ContributionAction) bool { return !r.Refused[a].Refused() }
	add(r.AllowIssues && may(model.ContributeIssues), "New issue", "/issues/new", "issues")
	// PullService.CreateFromHead refuses a pull into a mirror.
	add(!r.IsMirror && may(model.ContributePulls), "New pull request", "/pulls/new", "pull_requests")
	add(r.AllowDiscussions && may(model.ContributeDiscussions), "New discussion", "/discussions/new", "discussions")
	add(r.CanWrite && !r.ContentReadOnly && r.DefaultBranch != "", "New file",
		"/new/"+(&url.URL{Path: r.DefaultBranch}).EscapedPath(), "code")
	add(r.CanWrite && !r.ContentReadOnly, "New release", "/releases/new", "releases")
	add(r.CanWrite && r.AllowIssues, "New milestone", "/milestones/new", "milestones")
	add(r.CanWrite && r.AllowWiki, "New wiki page", "/wiki/new", "wiki")
	return items
}
