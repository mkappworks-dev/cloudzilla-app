package handler

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/listquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

const listPageSize = 25

// redirectListForm turns a submitted search or menu form into the canonical ?q= URL, so a filtered list always has one
// shareable address at base, which the caller builds from the validated route rather than the request path. The forms send f (the query minus what the control sets), v (menu qualifier tokens) and q (typed
// text, which may itself hold qualifiers).
func redirectListForm(w http.ResponseWriter, r *http.Request, base string) bool {
	qv := r.URL.Query()
	if !qv.Has("f") && !qv.Has("v") {
		return false
	}
	parts := append([]string{qv.Get("f")}, qv["v"]...)
	parts = append(parts, qv.Get("q"))
	http.Redirect(w, r, listURL(base, listquery.Parse(strings.Join(parts, " ")), 1), http.StatusSeeOther)
	return true
}

// listURL is the address of page of the list at base showing q.
func listURL(base string, q listquery.Query, page int) string {
	v := url.Values{}
	if s := q.String(); s != "" {
		v.Set("q", s)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if len(v) == 0 {
		// An account list with no q means its default scope, so a cleared query has to be explicit.
		if base == "/issues" || base == "/pulls" {
			return base + "?q="
		}
		return base
	}
	return base + "?" + v.Encode()
}

func listPage(r *http.Request) int {
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 1 {
		return p
	}
	return 1
}

// withPageNotice says so when a page past the end was asked for and the last page is shown instead, rather than
// silently showing different rows than the address names.
func withPageNotice(d components.ListFilterData, asked, shown int) components.ListFilterData {
	if n := pageNotice(asked, shown); n != "" {
		d.Notices = append(d.Notices, n)
	}
	return d
}

func withNotices(d components.ListFilterData, notes []string) components.ListFilterData {
	d.Notices = append(d.Notices, notes...)
	return d
}

func pageNotice(asked, shown int) string {
	if asked > shown {
		return "There’s no page " + strconv.Itoa(asked) + ", so this is page " + strconv.Itoa(shown) + ", the last one."
	}
	return ""
}

func listTotalPages(total int) int {
	return max(1, (total+listPageSize-1)/listPageSize)
}

// foreignQualifiers takes out what belongs to another kind of list, with a notice for each: is:answered and category:
// are discussion qualifiers, and close: applies to issues only.
func foreignQualifiers(q listquery.Query, issues bool) (listquery.Query, []string) {
	var notes []string
	if q.State == "answered" {
		q = q.Without(listquery.KeyIs, "")
		notes = append(notes, "is:answered applies to discussions, so it was ignored.")
	}
	if q.Category != "" {
		q = q.Without(listquery.KeyCategory, "")
		notes = append(notes, "category: applies to discussions, so it was ignored.")
	}
	if !issues && q.Close != "" {
		q = q.Without(listquery.KeyClose, "")
		notes = append(notes, "close: applies to issues, so it was ignored.")
	}
	return q, notes
}

// issueListState picks an issue list's tab: closed for is:closed or any close: qualifier, which implies it, else open
// with is: dropped.
func issueListState(q listquery.Query) (listquery.Query, string) {
	if q.Close != "" {
		q.State = "closed"
	}
	if q.State == "closed" {
		return q, "closed"
	}
	return q.Without(listquery.KeyIs, ""), "open"
}

// closedIssuePlaceholder is the search hint on a closed issue tab, where close: is the qualifier worth discovering.
const closedIssuePlaceholder = "Search, e.g. close:not_planned"

// listViewer is the signed-in user, or nil.
func listViewer(r *http.Request) *middleware.Claims {
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		return &claims
	}
	return nil
}

// listStoreFilter converts q into a store filter for the page, resolving @me to the viewer.
func listStoreFilter(viewer *middleware.Claims, q listquery.Query, state string, page int) store.ListFilter {
	f := store.ListFilter{
		Text:        q.Text,
		Author:      q.Author,
		Assignee:    q.Assignee,
		Labels:      q.Labels,
		Milestone:   q.Milestone,
		MilestoneID: q.MilestoneID,
		No:          q.No,
		CloseReason: q.Close,
		Review:      q.Review,
		CI:          q.CI,
		Reviewer:    q.Reviewer,
		Mentions:    q.Mentions,
		Sort:        q.Sort,
		State:       state,
		Limit:       listPageSize,
		Offset:      (page - 1) * listPageSize,
	}
	for _, who := range []*string{&f.Author, &f.Assignee, &f.Reviewer, &f.Mentions} {
		if !strings.EqualFold(*who, listquery.Me) {
			continue
		}
		if viewer != nil {
			*who = viewer.Username
		} else {
			f.NoMatch = true
		}
	}
	return f
}

// listMilestoneTitle lets a legacy ?milestone=<id> link show up as a milestone: chip. An ID with no milestone becomes a
// title that matches nothing, so the filter stays visible in the chips and survives into tab and page links.
func listMilestoneTitle(q listquery.Query, milestones []model.Milestone) listquery.Query {
	if q.MilestoneID == 0 {
		return q
	}
	for _, m := range milestones {
		if m.ID == q.MilestoneID {
			q.Milestone, q.MilestoneID = m.Title, 0
			return q
		}
	}
	q.Milestone, q.MilestoneID = strconv.FormatInt(q.MilestoneID, 10), 0
	return q
}

// listFilterData builds the search field, menus and chips for the list at base. q has its is: set to the active tab.
func listFilterData(base, noun string, withReview bool, q listquery.Query, total int, people []string, signedIn bool, labels []model.Label, milestones []model.Milestone) components.ListFilterData {
	link := func(q listquery.Query) string { return listURL(base, q, 1) }
	d := components.ListFilterData{
		Action:      base,
		Placeholder: "Search, e.g. is:open author:@me",
		Text:        q.Text,
		SearchBase:  q.Without(listquery.KeyText, "").String(),
		ClearHref:   link(listquery.Query{State: q.State}),
		HasFilters:  q.HasFilters(),
		Total:       total,
		Noun:        noun,
		Chips:       listChips(link, q),
		Notices:     q.Unrecognized(),
	}
	if total == 0 {
		keys := "is:, author:, assignee:, label:, milestone:, no: and sort:"
		if withReview {
			keys = "is:, author:, assignee:, label:, milestone:, no:, review:, ci: and sort:"
		}
		for _, tok := range q.UnknownKeys() {
			d.Notices = append(d.Notices, "“"+tok+"” isn’t a filter, so it was searched as text. Filters are "+keys)
		}
	}

	// strip removes what the menu sets, so the form's f carries everything else and unchecking all clears the menu.
	menu := func(title string, multi bool, strip func(listquery.Query) listquery.Query, opts []components.ListFilterOption) components.ListFilterMenu {
		m := components.ListFilterMenu{Title: title, Multi: multi, Base: strip(q).String(), Options: opts}
		if multi {
			for _, o := range opts {
				if o.Checked {
					m.Selected++
				}
			}
		}
		return m
	}
	opt := func(key, value, label string) components.ListFilterOption {
		return components.ListFilterOption{Token: listquery.Token(key, value), Label: label, Checked: q.Has(key, value)}
	}
	none := func(key, label string, divider bool) components.ListFilterOption {
		o := opt(listquery.KeyNo, key, label)
		o.Divider = divider
		return o
	}
	names := people
	if signedIn {
		names = append([]string{listquery.Me}, people...)
	}
	person := func(key string) []components.ListFilterOption {
		opts := make([]components.ListFilterOption, 0, len(names)+1)
		for _, n := range names {
			opts = append(opts, opt(key, n, n))
		}
		return opts
	}

	d.Menus = append(d.Menus, menu("Author", false, func(q listquery.Query) listquery.Query {
		return q.Without(listquery.KeyAuthor, "")
	}, person(listquery.KeyAuthor)))

	var labelOpts []components.ListFilterOption
	for _, l := range labels {
		o := opt(listquery.KeyLabel, l.Name, l.Name)
		o.Color = l.Color
		labelOpts = append(labelOpts, o)
	}
	labelOpts = append(labelOpts, none("label", "No label", len(labelOpts) > 0))
	d.Menus = append(d.Menus, menu("Label", true, func(q listquery.Query) listquery.Query {
		for _, l := range q.Labels {
			q = q.Without(listquery.KeyLabel, l)
		}
		return q.Without(listquery.KeyNo, "label")
	}, labelOpts))

	var msOpts []components.ListFilterOption
	for _, m := range milestones {
		msOpts = append(msOpts, opt(listquery.KeyMilestone, m.Title, m.Title))
	}
	msOpts = append(msOpts, none("milestone", "No milestone", len(msOpts) > 0))
	d.Menus = append(d.Menus, menu("Milestone", false, func(q listquery.Query) listquery.Query {
		return q.Without(listquery.KeyMilestone, "").Without(listquery.KeyNo, "milestone")
	}, msOpts))

	assigneeOpts := append(person(listquery.KeyAssignee), none("assignee", "Assigned to nobody", len(names) > 0))
	d.Menus = append(d.Menus, menu("Assignee", false, func(q listquery.Query) listquery.Query {
		return q.Without(listquery.KeyAssignee, "").Without(listquery.KeyNo, "assignee")
	}, assigneeOpts))

	if withReview {
		var reviewOpts []components.ListFilterOption
		for _, r := range []struct{ value, label string }{
			{"required", "Review required"}, {"approved", "Approved"}, {"changes_requested", "Changes requested"}, {"none", "No reviews"},
		} {
			reviewOpts = append(reviewOpts, opt(listquery.KeyReview, r.value, r.label))
		}
		d.Menus = append(d.Menus, menu("Review", false, func(q listquery.Query) listquery.Query {
			return q.Without(listquery.KeyReview, "")
		}, reviewOpts))

		var ciOpts []components.ListFilterOption
		for _, c := range []struct{ value, label string }{{"passing", "Passing"}, {"failing", "Failing"}, {"pending", "Pending"}} {
			ciOpts = append(ciOpts, opt(listquery.KeyCI, c.value, c.label))
		}
		checks := menu("Checks", false, func(q listquery.Query) listquery.Query {
			return q.Without(listquery.KeyCI, "")
		}, ciOpts)
		checks.Note = "Pull requests with no checks match none of these."
		d.Menus = append(d.Menus, checks)
	}

	var sortOpts []components.ListFilterOption
	for _, s := range []struct{ value, label string }{
		{"newest", "Newest"}, {"oldest", "Oldest"}, {"updated", "Recently updated"}, {"comments", "Most commented"},
	} {
		o := opt(listquery.KeySort, s.value, s.label)
		o.Checked = q.Sort == s.value || q.Sort == "" && s.value == "newest"
		sortOpts = append(sortOpts, o)
	}
	sortMenu := menu("Sort", false, func(q listquery.Query) listquery.Query {
		return q.Without(listquery.KeySort, "")
	}, sortOpts)
	sortMenu.Sort = true
	d.Menus = append(d.Menus, sortMenu)
	return d
}

// filteredTabCounts counts each state tab under the list's filters, so "Open 9" never sits over one result. The current
// tab reuses the list's own total; the others cost one count query each, only while a filter is set.
func filteredTabCounts(states []string, current string, currentTotal int, count func(state string) (int, error)) (map[string]int, error) {
	counts := make(map[string]int, len(states))
	var firstErr error
	for _, s := range states {
		if s == current {
			counts[s] = currentTotal
			continue
		}
		n, err := count(s)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		counts[s] = n
	}
	return counts, firstErr
}

// listChips has one removable chip per filter qualifier. The state shows as the active tab and the order on the Sort
// button, not as chips.
func listChips(link func(listquery.Query) string, q listquery.Query) []components.ListFilterChip {
	var chips []components.ListFilterChip
	add := func(key, value string) {
		chips = append(chips, components.ListFilterChip{Label: listquery.Token(key, value), RemoveHref: link(q.Without(key, value))})
	}
	if q.Close != "" {
		add(listquery.KeyClose, q.Close)
	}
	if q.Author != "" {
		add(listquery.KeyAuthor, q.Author)
	}
	if q.Assignee != "" {
		add(listquery.KeyAssignee, q.Assignee)
	}
	if q.Reviewer != "" {
		add(listquery.KeyReviewer, q.Reviewer)
	}
	if q.Mentions != "" {
		add(listquery.KeyMentions, q.Mentions)
	}
	if q.Repo != "" {
		add(listquery.KeyRepo, q.Repo)
	}
	for _, l := range q.Labels {
		add(listquery.KeyLabel, l)
	}
	if q.Milestone != "" {
		add(listquery.KeyMilestone, q.Milestone)
	}
	for _, n := range q.No {
		add(listquery.KeyNo, n)
	}
	if q.Review != "" {
		add(listquery.KeyReview, q.Review)
	}
	if q.CI != "" {
		add(listquery.KeyCI, q.CI)
	}
	return chips
}
