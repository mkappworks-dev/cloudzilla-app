package fragments

import (
	"net/url"
	"strconv"

	"github.com/a-h/templ"
	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func branchPages(data view.BranchesFragData) int {
	if data.PageSize <= 0 {
		return 1
	}
	return max(1, (data.Total+data.PageSize-1)/data.PageSize)
}

// branchListQuery encodes the list's search, sort and page into extra, leaving out the defaults.
func branchListQuery(data view.BranchesFragData, page int, extra url.Values) string {
	v := url.Values{}
	for k, vs := range extra {
		v[k] = vs
	}
	if data.Query != "" {
		v.Set("q", data.Query)
	}
	if data.Sort != "" {
		v.Set("sort", data.Sort)
	}
	if data.TagQuery != "" {
		v.Set("tq", data.TagQuery)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	return v.Encode()
}

// branchListURL is the refs page at page, searching q.
func branchListURL(data view.BranchesFragData, page int, q string) string {
	data.Query = q
	u := "/" + data.Owner + "/" + data.RepoName + "/refs"
	if qs := branchListQuery(data, page, nil); qs != "" {
		u += "?" + qs
	}
	return u
}

func branchPagerURL(data view.BranchesFragData, page, pages int) string {
	if page < 1 || page > pages {
		return ""
	}
	return branchListURL(data, page, data.Query)
}

// divergenceNumber marks a count the walk stopped at, which divergence reports as the limit itself.
func divergenceNumber(n int, capped bool) string {
	s := components.Thousands(n)
	if capped && n >= service.DivergenceLimit {
		s += "+"
	}
	return s
}

func divergenceTitle(b service.BranchRow, defaultBranch string) string {
	t := "Compared with " + defaultBranch
	if b.Capped {
		t += "; counted up to " + components.Thousands(service.DivergenceLimit) + " commits"
	}
	return t
}

// compareURL is the compare page of branch against the default branch.
func compareURL(data view.BranchesFragData, branch string) string {
	return "/" + data.Owner + "/" + data.RepoName + "/compare/" + codeurl.Escape(data.DefaultBranch) + "..." + codeurl.Escape(branch)
}

// branchDeleteConfirm says what deleting branch does to the open pull requests that use it as their head: those in this
// repository stay open without it, and those in other repositories are closed. headPullLinks names them.
func branchDeleteConfirm(branch string, pulls service.HeadPulls) string {
	msg := "The " + branch + " branch is removed from the repository. Commits that are on no other branch can no longer be reached from any branch."
	here, elsewhere := len(pulls.Here), len(pulls.Elsewhere)+pulls.Hidden
	if here == 0 && elsewhere == 0 {
		return msg + " No open pull requests use it."
	}
	if here > 0 {
		msg += " " + components.Count(here, "open pull request", "open pull requests") + " in this repository " +
			components.Pluralize(here, "loses its", "lose their") + " head branch and " + components.Pluralize(here, "stays", "stay") + " open."
	}
	if elsewhere > 0 {
		msg += " " + components.Count(elsewhere, "open pull request", "open pull requests") + " in other repositories " +
			components.Pluralize(elsewhere, "is", "are") + " closed."
	}
	return msg
}

func branchDeleteAttrs(data view.BranchesFragData, branch string) templ.Attributes {
	return templ.Attributes{
		"hx-delete":           "/api/repos/" + data.Owner + "/" + data.RepoName + "/branches?" + branchListQuery(data, data.Page, url.Values{"name": {branch}}),
		"hx-target":           "#branches-list",
		"hx-swap":             "outerHTML",
		"hx-confirm":          branchDeleteConfirm(branch, data.HeadPulls[branch]),
		"data-confirm-title":  "Delete branch " + branch + "?",
		"data-confirm-label":  "Delete branch",
		"data-confirm-danger": "true",
		"data-toast":          "Branch deleted",
		"title":               "Delete branch " + branch,
		"aria-label":          "Delete branch " + branch,
	}
}

func tagDeleteAttrs(data view.TagsFragData, tag string) templ.Attributes {
	v := url.Values{"name": {tag}}
	for k, s := range map[string]string{"tq": data.Query, "q": data.BranchQuery, "sort": data.BranchSort} {
		if s != "" {
			v.Set(k, s)
		}
	}
	return templ.Attributes{
		"hx-delete":           "/api/repos/" + data.Owner + "/" + data.RepoName + "/tags?" + v.Encode(),
		"hx-target":           "#tags-list",
		"hx-swap":             "outerHTML",
		"hx-confirm":          tagDeleteConfirm(tag, data.Releases[tag]),
		"data-confirm-title":  "Delete tag " + tag + "?",
		"data-confirm-label":  "Delete tag",
		"data-confirm-danger": "true",
		"data-toast":          "Tag deleted",
		"title":               "Delete tag " + tag,
		"aria-label":          "Delete tag " + tag,
	}
}

// tagListURL is the refs page with the branch list as it is and the tags unfiltered.
func tagListURL(data view.TagsFragData) string {
	return branchListURL(view.BranchesFragData{Owner: data.Owner, RepoName: data.RepoName, Sort: data.BranchSort}, 1, data.BranchQuery) + "#tags"
}

func headPullURL(p service.HeadPull) string {
	return "/" + p.RepoOwner + "/" + p.RepoName + "/pulls/" + strconv.Itoa(p.Number)
}

func tagDeleteConfirm(tag, release string) string {
	if release == "" {
		return "The " + tag + " tag is removed from the repository. The commit it marks stays."
	}
	return "The " + tag + " tag is removed from the repository. The commit it marks stays, and the release " + release + " stays without its tag."
}
