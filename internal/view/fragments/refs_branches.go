package fragments

import (
	"net/url"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func branchCount(n int) string {
	if n == 1 {
		return "1 branch"
	}
	return strconv.Itoa(n) + " branches"
}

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

// divergenceNumber marks a count the walk stopped at, which Divergence reports as the limit itself.
func divergenceNumber(n int, capped bool) string {
	s := thousands(n)
	if capped && n >= service.DivergenceLimit {
		s += "+"
	}
	return s
}

func divergenceTitle(b service.BranchRow, defaultBranch string) string {
	t := "Compared with " + defaultBranch
	if b.Capped {
		t += "; counted up to " + thousands(service.DivergenceLimit) + " commits"
	}
	return t
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
