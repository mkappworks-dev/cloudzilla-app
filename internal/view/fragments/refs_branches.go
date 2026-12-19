package fragments

import (
	"net/url"
	"strconv"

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

// branchDeleteConfirm names what deleting branch does to the open pull requests that use it as their head: those in
// this repository stay open without it, and those in other repositories are closed.
func branchDeleteConfirm(branch string, pulls service.HeadPullCounts) string {
	msg := "The " + branch + " branch is removed from the repository. Commits that are on no other branch can no longer be reached from any branch."
	if pulls.Here == 0 && pulls.Elsewhere == 0 {
		return msg + " No open pull requests use it."
	}
	if pulls.Here > 0 {
		msg += " " + components.Count(pulls.Here, "open pull request", "open pull requests") + " in this repository " +
			components.Pluralize(pulls.Here, "loses its", "lose their") + " head branch and " + components.Pluralize(pulls.Here, "stays", "stay") + " open."
	}
	if pulls.Elsewhere > 0 {
		msg += " " + components.Count(pulls.Elsewhere, "open pull request", "open pull requests") + " in other repositories " +
			components.Pluralize(pulls.Elsewhere, "is", "are") + " closed."
	}
	return msg
}

func tagDeleteConfirm(tag, release string) string {
	if release == "" {
		return "The " + tag + " tag is removed from the repository. The commit it marks stays."
	}
	return "The " + tag + " tag is removed from the repository. The commit it marks stays, and the release " + release + " stays without its tag."
}
