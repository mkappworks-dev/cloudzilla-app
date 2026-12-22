package handler

import (
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/listquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// PageDiscussions renders /{owner}/{repo}/discussions, filtered by q (see listquery).
func (h *Handler) PageDiscussions(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	if !repo.AllowDiscussions {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	base := "/" + url.PathEscape(owner) + "/" + url.PathEscape(repoName) + "/discussions"
	if redirectListForm(w, r, base) {
		return
	}
	userID := viewerOf(r)

	categories, err := h.Services.Discussion.ListCategories(r.Context())
	if err != nil {
		slog.Warn("discussions: category list failed", "owner", owner, "repo", repoName, "error", err)
	}
	if categories == nil {
		categories = []model.DiscussionCategory{}
	}

	qv := r.URL.Query()
	q := discussionQuery(listquery.FromValues(qv), qv.Get("category"), categories)
	if qv.Has("state") || qv.Has("category") || qv.Has("label") || qv.Has("sort") {
		http.Redirect(w, r, listURL(base, q, listPage(r)), http.StatusSeeOther)
		return
	}
	state := q.State
	if state == "" {
		state = "open"
	}
	var activeCategoryID int64
	if c := discussionCategoryNamed(categories, q.Category); c != nil {
		activeCategoryID = c.ID
	}

	counts, err := h.Services.Discussion.Counts(r.Context(), repo.ID)
	if err != nil {
		slog.Warn("discussions: counts failed", "owner", owner, "repo", repoName, "error", err)
	}
	allLabels, err := h.Services.Label.ListByRepo(r.Context(), owner, repoName)
	if err != nil {
		slog.Warn("discussions: label list failed", "owner", owner, "repo", repoName, "error", err)
	}
	authors, err := h.Services.Discussion.Authors(r.Context(), repo.ID)
	if err != nil {
		slog.Warn("discussions: author list failed", "owner", owner, "repo", repoName, "error", err)
	}

	filter := store.DiscussionListFilter{CategoryID: activeCategoryID, State: state, Text: q.Text, AuthorName: q.Author, Sort: q.Sort, Limit: listPageSize}
	viewer := listViewer(r)
	if strings.EqualFold(filter.AuthorName, listquery.Me) && viewer != nil {
		filter.AuthorName = viewer.Username
	}
	for _, name := range q.Labels {
		// Label 0 never exists, so an unknown label name matches nothing rather than being dropped.
		var id int64
		for _, l := range allLabels {
			if strings.EqualFold(l.Name, name) {
				id = l.ID
			}
		}
		filter.LabelIDs = append(filter.LabelIDs, id)
	}

	page := listPage(r)
	asked := page
	listAt := func(page int) ([]model.Discussion, int, error) {
		filter.Offset = (page - 1) * listPageSize
		return h.Services.Discussion.ListPage(r.Context(), repo.ID, filter)
	}
	discussions, total, err := listAt(page)
	if err == nil && len(discussions) == 0 && total > 0 && page > 1 {
		page = listTotalPages(total)
		discussions, total, err = listAt(page)
	}
	if err != nil {
		slog.Warn("discussions: list failed", "owner", owner, "repo", repoName, "error", err)
	}
	if discussions == nil {
		discussions = []model.Discussion{}
	}

	ids := make([]int64, len(discussions))
	for i, d := range discussions {
		ids[i] = d.ID
	}
	labelsByDisc, err := h.Services.Label.BatchForDiscussionIDs(r.Context(), ids)
	if err != nil {
		slog.Warn("discussions list: label fetch failed", "owner", owner, "repo", repoName, "error", err)
	}
	replyCounts, repliers, err := h.Services.Discussion.ReplyStats(r.Context(), ids)
	if err != nil {
		slog.Warn("discussions list: reply stats failed", "owner", owner, "repo", repoName, "error", err)
	}
	participantsByDisc := make(map[int64][]string, len(discussions))
	for _, d := range discussions {
		parts := []string{d.AuthorName}
		for _, name := range repliers[d.ID] {
			if name != d.AuthorName {
				parts = append(parts, name)
			}
		}
		participantsByDisc[d.ID] = parts
	}

	totalPages := listTotalPages(total)
	var prevURL, nextURL string
	if page > 1 {
		prevURL = listURL(base, q, page-1)
	}
	if page < totalPages {
		nextURL = listURL(base, q, page+1)
	}
	link := func(q listquery.Query) string { return listURL(base, q, 1) }
	categoryURLs := make(map[int64]string, len(categories))
	for _, c := range categories {
		categoryURLs[c.ID] = link(q.With(listquery.KeyCategory, c.Name))
	}
	stateURLs := map[string]string{"open": link(q.Without(listquery.KeyIs, ""))}
	for _, s := range []string{"answered", "closed"} {
		stateURLs[s] = link(q.With(listquery.KeyIs, s))
	}

	canWrite := userID != nil && h.Services.Repo.CanWrite(r.Context(), repo, *userID)
	canManage := userID != nil && h.Services.Repo.CanManage(r.Context(), repo, *userID)

	var avatarNames []string
	for _, parts := range participantsByDisc {
		avatarNames = append(avatarNames, parts...)
	}
	h.render(w, h.withAvatars(r, avatarNames...), pages.Discussions(view.DiscussionsData{
		BasePage:         h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "discussions", canManage),
		Repo:             *repo,
		Owner:            owner,
		RepoName:         repoName,
		Categories:       categories,
		Discussions:      discussions,
		ActiveCategoryID: activeCategoryID,
		CategoryCounts:   counts.ByCategory,
		TotalCount:       counts.Total(),
		StateFilter:      state,
		OpenCount:        counts.Open,
		AnsweredCount:    counts.Answered,
		ClosedCount:      counts.Closed,
		CanWrite:         canWrite,
		Labels:           labelsByDisc,
		ReplyCounts:      replyCounts,
		Participants:     participantsByDisc,
		Page:             page,
		TotalPages:       totalPages,
		PrevURL:          prevURL,
		NextURL:          nextURL,
		PageNotice:       pageNotice(asked, page),
		Filter:           discussionFilterData(base, q, total, authors, viewer != nil, allLabels),
		Query:            q.Text,
		AllCategoriesURL: link(q.Without(listquery.KeyCategory, "")),
		CategoryURLs:     categoryURLs,
		StateURLs:        stateURLs,
		ClearURL:         link(listquery.Query{State: q.State}),
	}))
}

// discussionQuery keeps the qualifiers the discussion list honours, folds a legacy ?category=<id> into category:, and
// turns a category name that names no category back into search text.
func discussionQuery(in listquery.Query, legacyCategory string, categories []model.DiscussionCategory) listquery.Query {
	q := listquery.Query{Text: in.Text, State: in.State, Category: in.Category, Author: in.Author, Labels: in.Labels, Sort: in.Sort}
	q = q.OnlyStates("open", "answered", "closed")
	if q.State == "open" {
		q.State = ""
	}
	if q.Category == "" {
		if id, err := strconv.ParseInt(legacyCategory, 10, 64); err == nil {
			for _, c := range categories {
				if c.ID == id {
					q.Category = c.Name
				}
			}
		}
	}
	if q.Category != "" {
		if c := discussionCategoryNamed(categories, q.Category); c != nil {
			q.Category = c.Name
		} else {
			q.Text = strings.TrimSpace(q.Text + " " + listquery.Token(listquery.KeyCategory, q.Category))
			q.Category = ""
		}
	}
	return q
}

func discussionCategoryNamed(categories []model.DiscussionCategory, name string) *model.DiscussionCategory {
	for i := range categories {
		if name != "" && strings.EqualFold(categories[i].Name, name) {
			return &categories[i]
		}
	}
	return nil
}

// discussionFilterData builds the search field, Author, Label and Sort menus and chips above the discussion list. The
// state tabs and category pills sit above it, so neither has a menu.
func discussionFilterData(base string, q listquery.Query, total int, authors []string, signedIn bool, labels []model.Label) components.ListFilterData {
	link := func(q listquery.Query) string { return listURL(base, q, 1) }
	d := components.ListFilterData{
		Action:      base,
		Placeholder: "Search, e.g. category:ideas",
		Text:        q.Text,
		SearchBase:  q.Without(listquery.KeyText, "").String(),
		ClearHref:   link(listquery.Query{State: q.State}),
		HasFilters:  q.HasFilters(),
		Total:       total,
		Noun:        "discussion",
		Notices:     q.Unrecognized(),
	}
	if q.Category != "" {
		d.Chips = append(d.Chips, components.ListFilterChip{Label: listquery.Token(listquery.KeyCategory, q.Category), RemoveHref: link(q.Without(listquery.KeyCategory, ""))})
	}
	d.Chips = append(d.Chips, listChips(link, q)...)
	if total == 0 {
		for _, tok := range q.UnknownKeys() {
			d.Notices = append(d.Notices, "“"+tok+"” isn’t a filter, so it was searched as text. Filters are is:, category:, author:, label: and sort:")
		}
	}

	opt := func(key, value, label string) components.ListFilterOption {
		return components.ListFilterOption{Token: listquery.Token(key, value), Label: label, Checked: q.Has(key, value)}
	}
	names := authors
	if signedIn {
		names = append([]string{listquery.Me}, authors...)
	}
	author := components.ListFilterMenu{Title: "Author", Base: q.Without(listquery.KeyAuthor, "").String()}
	for _, n := range names {
		author.Options = append(author.Options, opt(listquery.KeyAuthor, n, n))
	}

	withoutLabels := q
	for _, l := range q.Labels {
		withoutLabels = withoutLabels.Without(listquery.KeyLabel, l)
	}
	label := components.ListFilterMenu{Title: "Label", Multi: true, Base: withoutLabels.String()}
	for _, l := range labels {
		o := opt(listquery.KeyLabel, l.Name, l.Name)
		o.Color = l.Color
		label.Options = append(label.Options, o)
		if o.Checked {
			label.Selected++
		}
	}

	sort := components.ListFilterMenu{Title: "Sort", Sort: true, Base: q.Without(listquery.KeySort, "").String()}
	for _, s := range []struct{ value, label string }{
		{"newest", "Newest"}, {"oldest", "Oldest"}, {"updated", "Recently active"}, {"comments", "Most replies"},
	} {
		o := opt(listquery.KeySort, s.value, s.label)
		o.Checked = q.Sort == s.value || q.Sort == "" && s.value == "newest"
		sort.Options = append(sort.Options, o)
	}
	d.Menus = []components.ListFilterMenu{author, label, sort}
	return d
}

// PageDiscussionDetail renders /{owner}/{repo}/discussions/{number}
func (h *Handler) PageDiscussionDetail(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	numberStr := chi.URLParam(r, "number")
	number, err := strconv.Atoi(numberStr)
	if err != nil {
		http.Error(w, "invalid discussion number", http.StatusBadRequest)
		return
	}

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	if !repo.AllowDiscussions {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	userID := viewerOf(r)

	discussion, err := h.Services.Discussion.Get(r.Context(), owner, repoName, number)
	if err != nil || discussion == nil {
		http.Error(w, "discussion not found", http.StatusNotFound)
		return
	}

	rawReplies, repliesErr := h.Services.Discussion.ListReplies(r.Context(), discussion.ID)
	if repliesErr != nil {
		slog.Warn("discussion detail: reply fetch failed", "owner", owner, "repo", repoName, "discussion", discussion.ID, "error", repliesErr)
	}
	if rawReplies == nil {
		rawReplies = []model.DiscussionReply{}
	}
	render := h.bodyRenderer(r, repo, append([]string{discussion.Body}, replyBodies(rawReplies)...)...)
	// The body renders before the replies so it is first in line for the request's highlight budget.
	bodyHTML := render(discussion.Body)
	var callerID int64
	if userID != nil {
		callerID = *userID
	}
	replies := h.renderDiscussionReplies(r, render, rawReplies, callerID)
	opReactions, opRxnErr := h.Services.Reaction.ListByDiscussion(r.Context(), discussion.ID, callerID)
	if opRxnErr != nil {
		slog.Warn("discussion detail: OP reactions failed", "discussion", discussion.ID, "error", opRxnErr)
	}

	participants := make([]string, 0, len(rawReplies)+1)
	seen := make(map[string]bool)
	addParticipant := func(name string) {
		if name != "" && !seen[name] {
			seen[name] = true
			participants = append(participants, name)
		}
	}
	addParticipant(discussion.AuthorName)
	for _, rr := range rawReplies {
		addParticipant(rr.AuthorName)
	}

	cats, catsErr := h.Services.Discussion.ListCategories(r.Context())
	if catsErr != nil {
		slog.Warn("discussion detail: category list failed", "owner", owner, "repo", repoName, "error", catsErr)
	}
	var category model.DiscussionCategory
	for _, c := range cats {
		if c.ID == discussion.CategoryID {
			category = c
			break
		}
	}

	labels, labelsErr := h.Services.Label.GetForDiscussion(r.Context(), discussion.ID)
	if labelsErr != nil {
		slog.Warn("discussion detail: label fetch failed", "owner", owner, "repo", repoName, "discussion", discussion.ID, "error", labelsErr)
	}
	if labels == nil {
		labels = []model.Label{}
	}
	allLabels, allLabelsErr := h.Services.Label.ListByRepo(r.Context(), owner, repoName)
	if allLabelsErr != nil {
		slog.Warn("discussion detail: label list failed", "owner", owner, "repo", repoName, "error", allLabelsErr)
	}
	if allLabels == nil {
		allLabels = []model.Label{}
	}

	canWrite := userID != nil && h.Services.Repo.CanWrite(r.Context(), repo, *userID)
	canManage := userID != nil && h.Services.Repo.CanManage(r.Context(), repo, *userID)

	threadSub, err := h.threadSubscriptionData(r, repo, model.ThreadKindDiscussion, "discussions", discussion.Number)
	if err != nil {
		slog.Warn("discussion detail: subscription lookup failed; rendering as not subscribed", "owner", owner, "repo", repoName, "discussion", discussion.Number, "error", err)
	}

	replyTo, _ := strconv.ParseInt(r.URL.Query().Get("reply_to"), 10, 64)
	h.render(w, h.withAvatars(r, participants...), pages.DiscussionDetail(view.DiscussionDetailData{
		BasePage:           h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "discussions", canManage),
		Repo:               *repo,
		Owner:              owner,
		RepoName:           repoName,
		Discussion:         *discussion,
		Category:           category,
		AllCategories:      cats,
		Labels:             labels,
		AllLabels:          allLabels,
		Replies:            replies,
		Threads:            view.DiscussionThreads(replies),
		ReplyTo:            replyTo,
		Participants:       participants,
		OPReactions:        opReactions,
		BodyHTML:           bodyHTML,
		CanWrite:           canWrite,
		ThreadSubscription: threadSub,
	}))
}

func replyBodies(replies []model.DiscussionReply) []string {
	out := make([]string, len(replies))
	for i, rr := range replies {
		out[i] = rr.Body
	}
	return out
}

// renderDiscussionReplies renders each reply's Markdown and loads its reactions as callerID sees them.
func (h *Handler) renderDiscussionReplies(r *http.Request, render func(string) string, raw []model.DiscussionReply, callerID int64) []view.RenderedDiscussionReply {
	out := make([]view.RenderedDiscussionReply, len(raw))
	for i, rr := range raw {
		rxn, err := h.Services.Reaction.ListByReply(r.Context(), rr.ID, callerID)
		if err != nil {
			slog.Warn("discussion: reply reactions failed", "discussion", rr.DiscussionID, "reply", rr.ID, "error", err)
		}
		out[i] = view.RenderedDiscussionReply{
			DiscussionReply: rr,
			BodyHTML:        render(rr.Body),
			Reactions:       rxn,
		}
	}
	return out
}

func resolveDiscussionCategory(r *http.Request, categories []model.DiscussionCategory) int64 {
	if cidStr := r.URL.Query().Get("category"); cidStr != "" {
		if cid, err := strconv.ParseInt(cidStr, 10, 64); err == nil {
			for _, c := range categories {
				if c.ID == cid {
					return cid
				}
			}
		}
	}
	if len(categories) > 0 {
		return categories[0].ID
	}
	return 0
}

func (h *Handler) PageNewDiscussion(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if !repo.AllowDiscussions {
		h.NotFound(w, r)
		return
	}
	if !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	categories, err := h.Services.Discussion.ListCategories(r.Context())
	if err != nil {
		slog.Warn("new discussion: category list failed", "owner", owner, "repo", repoName, "error", err)
	}
	if categories == nil {
		categories = []model.DiscussionCategory{}
	}

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)

	h.render(w, r, pages.DiscussionNew(view.DiscussionNewData{
		BasePage:         h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "discussions", canManage),
		Repo:             *repo,
		Owner:            owner,
		RepoName:         repoName,
		Categories:       categories,
		ActiveCategoryID: resolveDiscussionCategory(r, categories),
	}))
}

func (h *Handler) PageNewDiscussionSubmit(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}

	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if !repo.AllowDiscussions {
		h.NotFound(w, r)
		return
	}
	if !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	title := r.FormValue("title")
	body := r.FormValue("body")
	var categoryID int64
	if raw := r.FormValue("category_id"); raw != "" {
		v, perr := strconv.ParseInt(raw, 10, 64)
		if perr != nil {
			writeError(w, http.StatusBadRequest, "invalid category id")
			return
		}
		categoryID = v
	}

	categories, _ := h.Services.Discussion.ListCategories(r.Context())
	if categories == nil {
		categories = []model.DiscussionCategory{}
	}
	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	renderErr := func(msg string) {
		h.render(w, r, pages.DiscussionNew(view.DiscussionNewData{
			BasePage:         h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "discussions", canManage),
			Repo:             *repo,
			Owner:            owner,
			RepoName:         repoName,
			Categories:       categories,
			ActiveCategoryID: categoryID,
			Title:            title,
			Body:             body,
			Error:            msg,
		}))
	}

	if title == "" {
		renderErr("Title is required")
		return
	}
	if categoryID == 0 {
		renderErr("Pick a category for your discussion")
		return
	}

	d, err := h.Services.Discussion.Create(r.Context(), owner, repoName, claims.UserID, claims.Username, categoryID, title, body)
	if err != nil {
		renderErr(createFailedMessage(err, "discussion", "owner", owner, "repo", repoName))
		return
	}
	http.Redirect(w, r, "/"+owner+"/"+repoName+"/discussions/"+strconv.Itoa(d.Number), http.StatusSeeOther)
}
