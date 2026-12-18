package handler

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/commitquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

const commitsPageSize = 30

// historyFormKeys are the fields the history popovers send beside q.
var historyFormKeys = []string{commitquery.KeyAuthor, commitquery.KeySince, commitquery.KeyUntil, commitquery.KeyMerges}

// redirectHistoryForm folds a submitted popover's fields into q and redirects to the canonical ?q= URL at base, which
// the caller builds from the validated route. A blank field clears its qualifier.
func redirectHistoryForm(w http.ResponseWriter, r *http.Request, base string) bool {
	v := r.URL.Query()
	q := commitquery.Parse(v.Get("q"))
	submitted := false
	for _, key := range historyFormKeys {
		if v.Has(key) {
			submitted = true
			q = q.With(key, v.Get(key))
		}
	}
	if submitted {
		http.Redirect(w, r, historyURL(base, q, 1), http.StatusSeeOther)
	}
	return submitted
}

func historyURL(base string, q commitquery.Query, page int) string {
	v := url.Values{}
	if s := q.String(); s != "" {
		v.Set("q", s)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return base
	}
	return base + "?" + v.Encode()
}

func historyFilterData(base string, q commitquery.Query, log *service.CommitLog, truncated bool) components.HistoryFilterData {
	d := components.HistoryFilterData{
		ListFilterData: components.ListFilterData{
			Action:      base,
			Placeholder: "Search messages, or filter: author:daisy since:2026-05-01",
			Text:        q.String(),
			Notices:     historyNotices(q),
			ClearHref:   base,
			HasFilters:  !q.IsZero(),
			Total:       (log.Page-1)*commitsPageSize + len(log.Commits),
		},
		AtLeast:    len(log.Commits) > 0 && (log.HasMore || truncated),
		Author:     q.Author,
		Since:      q.SinceDate(),
		Until:      q.UntilDate(),
		Merges:     q.Merges,
		AuthorBase: q.Without(commitquery.KeyAuthor).String(),
		DateBase:   q.Without(commitquery.KeySince).Without(commitquery.KeyUntil).String(),
		MergesBase: q.Without(commitquery.KeyMerges).String(),
	}
	chip := func(key, label string) {
		if q.Has(key) {
			d.Chips = append(d.Chips, components.ListFilterChip{Label: label, RemoveHref: historyURL(base, q.Without(key), 1)})
		}
	}
	chip(commitquery.KeyAuthor, commitquery.Token(commitquery.KeyAuthor, q.Author))
	chip(commitquery.KeySince, commitquery.KeySince+":"+q.SinceDate())
	chip(commitquery.KeyUntil, commitquery.KeyUntil+":"+q.UntilDate())
	chip(commitquery.KeyMerges, commitquery.KeyMerges+":"+q.Merges)
	chip(commitquery.KeyText, "“"+q.Text+"”")
	return d
}

func historyNotices(q commitquery.Query) []string {
	var out []string
	for _, tok := range q.Invalid() {
		key, _, _ := strings.Cut(tok, ":")
		var hint string
		switch strings.ToLower(key) {
		case commitquery.KeySince, commitquery.KeyUntil:
			hint = "since: and until: take a date as YYYY-MM-DD."
		case commitquery.KeyMerges:
			hint = "merges: takes only or hide."
		default:
			hint = "author: takes part of a name or email."
		}
		out = append(out, "“"+tok+"” isn’t a valid filter, so it was searched as text. "+hint)
	}
	return out
}
