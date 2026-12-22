package handler

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/listquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// accountScope is a tab of an account list: it sets one @me qualifier. legacy is the old ?filter= value, which also keys
// the tab counts.
type accountScope struct {
	key, label, legacy string
}

var (
	// The first scope is the default for a bare URL, as the first tab was before the qualifier bar.
	accountIssueScopes = []accountScope{
		{listquery.KeyAssignee, "Assigned", "assigned"},
		{listquery.KeyAuthor, "Created by you", "created"},
		{listquery.KeyMentions, "Mentioned", "mentioned"},
	}
	accountPullScopes = []accountScope{
		{listquery.KeyAuthor, "Created by you", "created"},
		{listquery.KeyAssignee, "Assigned", "assigned"},
		{listquery.KeyReviewer, "Review requests", "review_requested"},
		{listquery.KeyMentions, "Mentioned", "mentioned"},
	}
)

// accountAllScope keys the counts of everything that involves the viewer, the list with no @me qualifier.
const accountAllScope = "all"

func withoutScope(q listquery.Query, scopes []accountScope) listquery.Query {
	for _, sc := range scopes {
		if q.Has(sc.key, listquery.Me) {
			q = q.Without(sc.key, "")
		}
	}
	return q
}

// withScope returns q showing only the scope's @me qualifier, so the tabs switch rather than stack.
func withScope(q listquery.Query, scopes []accountScope, key string) listquery.Query {
	return withoutScope(q, scopes).With(key, listquery.Me)
}

// redirectAccountList sends the old ?filter=, ?state= and ?sort= URLs, and a bare address, to the canonical ?q= one, so
// every account list view has the address the qualifier bar would build.
func redirectAccountList(w http.ResponseWriter, r *http.Request, base string, scopes []accountScope) bool {
	if redirectListForm(w, r, base) {
		return true
	}
	qv := r.URL.Query()
	legacy := qv.Has("filter") || qv.Has("state") || qv.Has("sort")
	if qv.Has("q") && !legacy {
		return false
	}
	q := listquery.FromValues(qv)
	if q.State == "open" {
		q = q.Without(listquery.KeyIs, "")
	}
	// An address with a q and no filter= keeps the scope its q gives, even none.
	if !qv.Has("q") || qv.Has("filter") {
		key := scopes[0].key
		for _, sc := range scopes {
			if sc.legacy == qv.Get("filter") {
				key = sc.key
			}
		}
		q = withScope(q, scopes, key)
	}
	http.Redirect(w, r, listURL(base, q, listPage(r)), http.StatusSeeOther)
	return true
}

// accountStoreFilter is listStoreFilter plus the repository, which only the account lists can filter on.
func accountStoreFilter(viewer *middleware.Claims, q listquery.Query, state string, page int) store.ListFilter {
	f := listStoreFilter(viewer, q, state, page)
	f.Repo = q.Repo
	return f
}

// accountListNav builds the tabs, search bar and paging around an account list. repos are the "owner/name" choices of
// the repository menu; people are the Author and Assignee choices besides @me.
func accountListNav(base, noun string, scopes []accountScope, withReview bool, q listquery.Query, state string, counts map[string]int, total, page int, repos, people []string) view.AccountListNav {
	link := func(q listquery.Query) string { return listURL(base, q, 1) }
	countState := "open"
	if state == "closed" {
		countState = "closed"
	}
	nav := view.AccountListNav{
		Filter:      accountFilterData(base, noun, withReview, q, total, repos, people),
		StateFilter: state,
		Sort:        q.Sort,
		OpenURL:     link(q.Without(listquery.KeyIs, "").Without(listquery.KeyClose, "")),
		ClosedURL:   link(q.With(listquery.KeyIs, "closed")),
		ClearURL:    link(listquery.Query{State: q.State}),
		Counts:      counts,
		Page:        page,
		TotalPages:  listTotalPages(total),
	}
	for _, sc := range scopes {
		active := q.Has(sc.key, listquery.Me)
		nav.ScopeTabs = append(nav.ScopeTabs, view.AccountListTab{
			Label: sc.label, URL: link(withScope(q, scopes, sc.key)), Active: active, CountKey: sc.legacy + ":" + countState,
		})
		if active && nav.ActiveScope == "" {
			nav.ActiveScope = sc.legacy
		}
	}
	noScope := nav.ActiveScope == ""
	if noScope {
		nav.ActiveScope = accountAllScope
	}
	nav.ScopeTabs = append(nav.ScopeTabs, view.AccountListTab{
		Label: "All", URL: link(withoutScope(q, scopes)), Active: noScope, CountKey: accountAllScope + ":" + countState,
	})
	if state == "merged" {
		nav.MergedURL = link(q)
	}
	if page > 1 {
		nav.PrevURL = listURL(base, q, page-1)
	}
	if page < nav.TotalPages {
		nav.NextURL = listURL(base, q, page+1)
	}
	return nav
}

// accountFilterData is the repository lists' search bar without the menus that belong to one repository (labels and
// milestones), plus a Repository menu.
func accountFilterData(base, noun string, withReview bool, q listquery.Query, total int, repos, people []string) components.ListFilterData {
	d := listFilterData(base, noun, withReview, q, total, people, true, nil, nil)
	d.Placeholder = "Search, e.g. repo:owner/name"
	link := func(q listquery.Query) string { return listURL(base, q, 1) }

	repoMenu := components.ListFilterMenu{Title: "Repository", Base: q.Without(listquery.KeyRepo, "").String()}
	if q.Repo != "" && !slices.ContainsFunc(repos, func(r string) bool { return q.Has(listquery.KeyRepo, r) }) {
		repos = append([]string{q.Repo}, repos...)
	}
	for _, name := range repos {
		repoMenu.Options = append(repoMenu.Options, components.ListFilterOption{
			Token: listquery.Token(listquery.KeyRepo, name), Label: name, Checked: q.Has(listquery.KeyRepo, name),
		})
	}

	// The tabs say open or closed; the rest of the pull request lifecycle is a menu.
	statusMenu := pullStatusMenu(q, "merged")

	menus := d.Menus[:0:0]
	for _, m := range d.Menus {
		switch m.Title {
		case "Label", "Milestone":
			continue
		case "Author":
			m.Note = "Authors on this page. Type author:name in the search to find anyone else."
		case "Review":
			// "Review required" depends on each repository's branch rules, which a cross-repository list doesn't load.
			m.Options = slices.DeleteFunc(slices.Clone(m.Options), func(o components.ListFilterOption) bool {
				return o.Token == listquery.Token(listquery.KeyReview, "required")
			})
		case "Sort":
			if withReview {
				menus = append(menus, statusMenu)
			}
			if len(repoMenu.Options) > 0 {
				menus = append(menus, repoMenu)
			}
		}
		menus = append(menus, m)
	}
	d.Menus = menus

	// The tabs show open and closed, so only the other states need a chip to be seen and removed.
	if q.State != "closed" {
		d.Chips = withPullStatusChip(d.Chips, q, link)
	}
	return d
}

// pullStatusMenu is the pull request lists' Status menu: ready for review and draft narrow the Open tab, which counts
// drafts, plus any extra states the list has no tab for.
func pullStatusMenu(q listquery.Query, extra ...string) components.ListFilterMenu {
	labels := map[string]string{"ready": "Ready for review", "draft": "Draft", "merged": "Merged"}
	m := components.ListFilterMenu{Title: "Status", Base: q.Without(listquery.KeyIs, "").String(), Note: "Ready for review is open and not a draft."}
	for _, v := range append([]string{"ready", "draft"}, extra...) {
		m.Options = append(m.Options, components.ListFilterOption{
			Token: listquery.Token(listquery.KeyIs, v), Label: labels[v], Checked: q.Has(listquery.KeyIs, v),
		})
	}
	return m
}

// withPullStatusChip puts a removable chip for q's state first, so a state the tabs don't name can be seen and removed.
func withPullStatusChip(chips []components.ListFilterChip, q listquery.Query, link func(listquery.Query) string) []components.ListFilterChip {
	if q.State == "" || q.State == "open" {
		return chips
	}
	label := listquery.Token(listquery.KeyIs, q.State)
	if q.State == "ready" {
		// is:ready alone reads as ready to merge; the filter is every open non-draft, blocked ones included.
		label = "Ready for review"
	}
	chip := components.ListFilterChip{Label: label, RemoveHref: link(q.Without(listquery.KeyIs, ""))}
	return append([]components.ListFilterChip{chip}, chips...)
}

// accountListQuery is the request's query with what the list can't honour taken out, and a notice for each.
func accountListQuery(v url.Values, issues bool) (listquery.Query, []string) {
	q, notes := foreignQualifiers(listquery.FromValues(v), issues)
	switch {
	case issues && (q.Review != "" || q.Reviewer != "" || q.CI != ""):
		q = q.Without(listquery.KeyReview, "").Without(listquery.KeyReviewer, "").Without(listquery.KeyCI, "")
		notes = append(notes, "review:, reviewer: and ci: apply to pull requests, so they were ignored.")
	case !issues && q.Review == "required":
		q = q.Without(listquery.KeyReview, "")
		notes = append(notes, "review:required depends on each repository’s branch rules, so it was ignored here.")
	}
	if !issues && !slices.Contains([]string{"", "open", "closed", "draft", "merged", "ready"}, q.State) {
		notes = append(notes, "is:"+q.State+" applies to notifications, so it was ignored.")
		q = q.Without(listquery.KeyIs, "")
	}
	return q, notes
}

// accountListPeople is the Author and Assignee menus' choices on a cross-repository list, which has no one repository's
// participants to offer: the authors on this page, plus a filtered author so the menu still shows it checked. The
// viewer is left out because @me already stands for them.
func accountListPeople(viewer string, q listquery.Query, authors []string) []string {
	var out []string
	for _, a := range append(authors, q.Author, q.Assignee) {
		if a == "" || a == listquery.Me || strings.EqualFold(a, viewer) || slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, a) }) {
			continue
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out
}
