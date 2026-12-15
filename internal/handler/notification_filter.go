package handler

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/listquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// notificationFilter reads the inbox's filter from the request. The address carries ?filter, ?reason, ?repo and the
// search text in ?q; the search form sends ?f (the qualifiers it keeps) beside ?q, and a qualifier typed into the search
// field counts too, so all of it goes through listquery. An explicit ?filter, ?reason or ?repo wins.
func notificationFilter(v url.Values) store.NotifFilter {
	lq := listquery.Parse(strings.TrimSpace(v.Get("f") + " " + v.Get("q")))
	f := store.NotifFilter{State: v.Get("filter"), Reason: v.Get("reason"), Repo: v.Get("repo"), Text: lq.Text}
	if f.State == "" {
		f.State = lq.State
	}
	if f.Reason == "" {
		f.Reason = lq.Reason
	}
	if f.Repo == "" {
		f.Repo = lq.Repo
	}
	return f
}

// notificationURL is the address of the inbox showing f, the canonical form the search form redirects to.
func notificationURL(f store.NotifFilter, page int) string {
	v := url.Values{}
	if f.State != "" && f.State != store.NotifFilterInbox {
		v.Set("filter", f.State)
	}
	if f.Reason != "" {
		v.Set("reason", f.Reason)
	}
	if f.Repo != "" {
		v.Set("repo", f.Repo)
	}
	if f.Text != "" {
		v.Set("q", f.Text)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return "/notifications"
	}
	return "/notifications?" + v.Encode()
}

// redirectNotificationForm turns a submitted search or menu form (?f and ?v) into the canonical address.
func redirectNotificationForm(w http.ResponseWriter, r *http.Request) bool {
	qv := r.URL.Query()
	if !qv.Has("f") && !qv.Has("v") {
		return false
	}
	parts := append([]string{qv.Get("f")}, qv["v"]...)
	parts = append(parts, qv.Get("q"))
	lq := listquery.Parse(strings.Join(parts, " "))
	f := store.NotifFilter{State: lq.State, Reason: lq.Reason, Repo: lq.Repo, Text: lq.Text}
	http.Redirect(w, r, notificationURL(f, 1), http.StatusSeeOther)
	return true
}

// notificationFilterBar builds the search field, menus and chips above the inbox.
func notificationFilterBar(page service.NotificationPage) components.ListFilterData {
	f := store.NotifFilter{State: page.Filter, Reason: page.Reason, Repo: page.Repo, Text: page.Text}
	// base is the query without what a control sets, so the form's f carries the rest, the sidebar's state included.
	base := func(strip func(*listquery.Query)) string {
		q := listquery.Query{Reason: f.Reason, Repo: f.Repo}
		if f.State != store.NotifFilterInbox {
			q.State = f.State
		}
		strip(&q)
		return q.String()
	}
	d := components.ListFilterData{
		Action:      "/notifications",
		Placeholder: "Search or filter, e.g. repo:acme-corp/api reason:mention is:saved",
		Text:        f.Text,
		SearchBase:  base(func(*listquery.Query) {}),
		HasFilters:  f.Reason != "" || f.Repo != "" || f.Text != "" || f.State == store.NotifFilterSaved,
		Total:       page.Total,
		Noun:        "notification",
		Notices:     listquery.Parse(f.Text).Unrecognized(),
	}
	clear := store.NotifFilter{State: f.State}
	if f.State == store.NotifFilterSaved {
		clear.State = store.NotifFilterInbox
	}
	d.ClearHref = notificationURL(clear, 1)

	chip := func(key, value string, without func(*store.NotifFilter)) {
		w := f
		without(&w)
		d.Chips = append(d.Chips, components.ListFilterChip{Label: listquery.Token(key, value), RemoveHref: notificationURL(w, 1)})
	}
	if f.State == store.NotifFilterSaved {
		chip(listquery.KeyIs, "saved", func(w *store.NotifFilter) { w.State = store.NotifFilterInbox })
	}
	if f.Reason != "" {
		chip(listquery.KeyReason, f.Reason, func(w *store.NotifFilter) { w.Reason = "" })
	}
	if f.Repo != "" {
		chip(listquery.KeyRepo, f.Repo, func(w *store.NotifFilter) { w.Repo = "" })
	}

	reasons := components.ListFilterMenu{Title: "Reason", Base: base(func(q *listquery.Query) { q.Reason = "" })}
	for _, r := range []struct{ value, label string }{
		{store.NotifReasonMention, "Mentions"}, {store.NotifReasonReviewRequested, "Review requested"},
		{store.NotifReasonAssigned, "Assigned"}, {store.NotifReasonSubscribed, "Subscribed"},
	} {
		reasons.Options = append(reasons.Options, components.ListFilterOption{
			Token: listquery.Token(listquery.KeyReason, r.value), Label: r.label, Checked: f.Reason == r.value,
		})
	}
	repos := components.ListFilterMenu{Title: "Repository", Base: base(func(q *listquery.Query) { q.Repo = "" })}
	names := page.Repos
	if f.Repo != "" && !containsFold(names, f.Repo) {
		names = append([]string{f.Repo}, names...)
	}
	for _, n := range names {
		repos.Options = append(repos.Options, components.ListFilterOption{
			Token: listquery.Token(listquery.KeyRepo, n), Label: n, Checked: strings.EqualFold(f.Repo, n),
		})
	}
	if len(page.Repos) >= service.MaxInboxRepos {
		repos.Note = "Your most recently active repositories. Type repo:owner/name in the search for another."
	}
	d.Menus = []components.ListFilterMenu{reasons, repos}
	return d
}

func containsFold(s []string, v string) bool {
	for _, e := range s {
		if strings.EqualFold(e, v) {
			return true
		}
	}
	return false
}
