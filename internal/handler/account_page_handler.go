package handler

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/listquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageAccountRepos(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := middleware.ClaimsFromContext(ctx)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	filter := r.URL.Query().Get("filter")
	switch filter {
	case "owned", "collaborator", "forks":
	default:
		filter = "all"
	}
	sortBy := r.URL.Query().Get("sort")
	switch sortBy {
	case "name", "stars", "created":
	default:
		sortBy = "updated"
	}
	language := r.URL.Query().Get("language")

	all, err := h.Services.Repo.ListForUser(ctx, claims.UserID, "all")
	if err != nil {
		slog.Error("repos: failed to load repositories", "error", err)
		h.ServerError(w, r)
		return
	}

	seen := map[string]struct{}{}
	var languages []string
	for _, repo := range all {
		if repo.PrimaryLanguage == nil || *repo.PrimaryLanguage == "" {
			continue
		}
		if _, dup := seen[*repo.PrimaryLanguage]; dup {
			continue
		}
		seen[*repo.PrimaryLanguage] = struct{}{}
		languages = append(languages, *repo.PrimaryLanguage)
	}
	sort.Strings(languages)

	typeCounts := map[string]int{"all": len(all)}
	for _, repo := range all {
		if repo.OwnerID == claims.UserID {
			typeCounts["owned"]++
		} else {
			typeCounts["collaborator"]++
		}
		if repo.IsFork {
			typeCounts["forks"]++
		}
	}

	repos := make([]model.Repository, 0, len(all))
	for _, repo := range all {
		switch filter {
		case "owned":
			if repo.OwnerID != claims.UserID {
				continue
			}
		case "collaborator":
			if repo.OwnerID == claims.UserID {
				continue
			}
		case "forks":
			if !repo.IsFork {
				continue
			}
		}
		if language != "" && (repo.PrimaryLanguage == nil || *repo.PrimaryLanguage != language) {
			continue
		}
		repos = append(repos, repo)
	}

	// Star counts are fetched for the whole filtered set so the "stars" sort
	// can order across pages; it is a single batch query regardless of size.
	starIDs := make([]int64, len(repos))
	for i, repo := range repos {
		starIDs[i] = repo.ID
	}
	starCounts := map[int64]int{}
	if len(starIDs) > 0 {
		if counts, cErr := h.Services.Star.CountByRepoIDs(ctx, starIDs); cErr != nil {
			slog.Warn("repos: failed to load star counts; showing 0", "error", cErr)
		} else {
			starCounts = counts
		}
	}

	switch sortBy {
	case "name":
		sort.Slice(repos, func(i, j int) bool {
			return strings.ToLower(repos[i].Name) < strings.ToLower(repos[j].Name)
		})
	case "created":
		sort.Slice(repos, func(i, j int) bool {
			return repos[i].CreatedAt.After(repos[j].CreatedAt)
		})
	case "stars":
		sort.Slice(repos, func(i, j int) bool {
			return starCounts[repos[i].ID] > starCounts[repos[j].ID]
		})
	}

	const pageSize = 10
	totalPages := (len(repos) + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}
	page := 1
	if p, perr := strconv.Atoi(r.URL.Query().Get("page")); perr == nil && p > 1 {
		page = p
	}
	if page > totalPages {
		page = totalPages
	}
	start := (page - 1) * pageSize
	end := start + pageSize
	if end > len(repos) {
		end = len(repos)
	}
	repos = repos[start:end]

	repoIDs := make([]int64, len(repos))
	for i, repo := range repos {
		repoIDs[i] = repo.ID
	}

	// Commit counts walk git history per repo, so only do it for the page.
	commitCounts := make(map[int64]int, len(repos))
	for _, repo := range repos {
		if n, cErr := h.Services.Code.CommitCount(ctx, repo.OwnerName, repo.Name, repo.DefaultBranch); cErr != nil {
			slog.Warn("repos: commit count failed", "repo_id", repo.ID, "error", cErr)
		} else {
			commitCounts[repo.ID] = n
		}
	}

	repoTopics := map[int64][]model.Topic{}
	if len(repoIDs) > 0 {
		if topics, tErr := h.Services.Topic.ListByRepoIDs(ctx, repoIDs); tErr != nil {
			slog.Warn("repos: failed to load topics", "error", tErr)
		} else {
			repoTopics = topics
		}
	}

	data := view.AccountReposData{
		BasePage:     withAccountSubnav(basePage(r, h.Services), "repositories", h.accountCounts(ctx, claims.UserID)),
		Repos:        repos,
		Filter:       filter,
		TypeCounts:   typeCounts,
		Language:     language,
		Languages:    languages,
		Sort:         sortBy,
		StarCounts:   starCounts,
		CommitCounts: commitCounts,
		Topics:       repoTopics,
		UserID:       claims.UserID,
		Total:        len(all),
		Page:         page,
		TotalPages:   totalPages,
	}
	if transfers, err := h.Services.Repo.ListIncomingTransfers(ctx, claims.UserID); err != nil {
		slog.Warn("repos: failed to load incoming transfers", "error", err)
	} else {
		data.IncomingTransfers = len(transfers)
	}
	h.render(w, r, pages.AccountRepos(data))
}

func (h *Handler) PageAccountPulls(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := middleware.ClaimsFromContext(ctx)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if redirectAccountList(w, r, "/pulls", accountPullScopes) {
		return
	}
	q, notices := accountListQuery(r.URL.Query(), false)
	state := q.State
	switch state {
	case "":
		state = "open"
	case "open":
		q = q.Without(listquery.KeyIs, "")
	}

	page := listPage(r)
	asked := page
	filter := accountStoreFilter(&claims, q, state, page)
	pulls, total, err := h.Services.Pull.ListInvolving(ctx, claims.UserID, filter)
	if err == nil && len(pulls) == 0 && total > 0 && page > 1 {
		page = listTotalPages(total)
		filter = accountStoreFilter(&claims, q, state, page)
		pulls, total, err = h.Services.Pull.ListInvolving(ctx, claims.UserID, filter)
	}
	if err != nil {
		slog.Error("pulls: failed to load pull requests", "query", q.String(), "error", err)
		h.ServerError(w, r)
		return
	}
	pullIDs := make([]int64, len(pulls))
	for i, p := range pulls {
		pullIDs[i] = p.ID
	}
	commentCounts, err := h.Services.Comment.CountByPullIDs(ctx, pullIDs)
	if err != nil {
		slog.Error("pulls: failed to load comment counts", "error", err)
		h.ServerError(w, r)
		return
	}
	pullLabels, err := h.Services.Label.BatchForPullIDs(ctx, pullIDs)
	if err != nil {
		slog.Error("pulls: failed to load labels", "error", err)
		h.ServerError(w, r)
		return
	}
	pullCI, err := h.Services.CommitStatus.CountsByPullIDs(ctx, pullIDs)
	if err != nil {
		slog.Warn("pulls: failed to load CI counts", "error", err)
		pullCI = nil
	}
	pullReviewers, err := h.Services.PullReview.ListReviewersByPullIDs(ctx, pullIDs)
	if err != nil {
		slog.Warn("pulls: failed to load reviewers", "error", err)
		pullReviewers = nil
	}
	reviewStates, err := h.Services.Pull.ReviewStatesByIDs(ctx, pullIDs)
	if err != nil {
		slog.Warn("pulls: failed to load review states", "error", err)
		reviewStates = nil
	}
	markers, err := h.Services.Pull.ListRowMarkers(ctx, pulls)
	if err != nil {
		slog.Warn("pulls: failed to load row markers", "error", err)
		markers = nil
	}

	tabCounts, err := h.Services.Pull.CountsForUser(ctx, claims.UserID)
	if err != nil {
		slog.Warn("pulls: failed to load tab counts; showing 0", "error", err)
		tabCounts = nil
	}
	authors := make([]string, len(pulls))
	for i, p := range pulls {
		authors[i] = p.AuthorName
	}
	people := accountListPeople(claims.Username, q, authors)
	nav := accountListNav("/pulls", "pull request", accountPullScopes, true, q, state, tabCounts, total, page, h.accountRepoNames(ctx, claims.UserID), people)
	nav.Filter.Notices = append(nav.Filter.Notices, notices...)
	nav.Filter = withPageNotice(nav.Filter, asked, page)
	h.render(w, r, pages.AccountPulls(view.AccountPullsData{
		BasePage:       withAccountSubnav(basePage(r, h.Services), "pulls", h.accountCounts(ctx, claims.UserID)),
		AccountListNav: nav,
		Rows:           accountPullRows(pulls, state, q.Sort, commentCounts, pullLabels, pullCI, pullReviewers, reviewStates, markers),
	}))
}

func (h *Handler) PageAccountIssues(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := middleware.ClaimsFromContext(ctx)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	if redirectAccountList(w, r, "/issues", accountIssueScopes) {
		return
	}
	q, notices := accountListQuery(r.URL.Query(), true)
	q, state := issueListState(q)

	page := listPage(r)
	asked := page
	filter := accountStoreFilter(&claims, q, state, page)
	issues, total, err := h.Services.Issue.ListInvolving(ctx, claims.UserID, filter)
	if err == nil && len(issues) == 0 && total > 0 && page > 1 {
		page = listTotalPages(total)
		filter = accountStoreFilter(&claims, q, state, page)
		issues, total, err = h.Services.Issue.ListInvolving(ctx, claims.UserID, filter)
	}
	if err != nil {
		slog.Error("issues: failed to load issues", "query", q.String(), "error", err)
		h.ServerError(w, r)
		return
	}
	issueIDs := make([]int64, len(issues))
	for i, is := range issues {
		issueIDs[i] = is.ID
	}
	commentCounts, err := h.Services.Comment.CountByIssueIDs(ctx, issueIDs)
	if err != nil {
		slog.Error("issues: failed to load comment counts", "error", err)
		h.ServerError(w, r)
		return
	}
	issueLabels, err := h.Services.Label.BatchForIssueIDs(ctx, issueIDs)
	if err != nil {
		slog.Error("issues: failed to load labels", "error", err)
		h.ServerError(w, r)
		return
	}
	tabCounts, err := h.Services.Issue.CountsForUser(ctx, claims.UserID)
	if err != nil {
		slog.Warn("issues: failed to load tab counts; showing 0", "error", err)
		tabCounts = nil
	}

	authors := make([]string, len(issues))
	for i, is := range issues {
		authors[i] = is.AuthorName
	}
	people := accountListPeople(claims.Username, q, authors)
	nav := accountListNav("/issues", "issue", accountIssueScopes, false, q, state, tabCounts, total, page, h.accountRepoNames(ctx, claims.UserID), people)
	nav.Filter.Notices = append(nav.Filter.Notices, notices...)
	nav.Filter = withPageNotice(nav.Filter, asked, page)
	h.render(w, r, pages.AccountIssues(view.AccountIssuesData{
		BasePage:       withAccountSubnav(basePage(r, h.Services), "issues", h.accountCounts(ctx, claims.UserID)),
		AccountListNav: nav,
		Issues:         issues,
		IssueComments:  commentCounts,
		IssueLabels:    issueLabels,
	}))
}

// accountRepoNames lists the "owner/name" of every repository the user can see, for the Repository menu.
func (h *Handler) accountRepoNames(ctx context.Context, userID int64) []string {
	repos, err := h.Services.Repo.ListForUser(ctx, userID, "all")
	if err != nil {
		slog.Warn("account lists: failed to load repositories for the menu", "error", err)
		return nil
	}
	names := make([]string, len(repos))
	for i, repo := range repos {
		names[i] = repo.OwnerName + "/" + repo.Name
	}
	sort.Strings(names)
	return names
}

const starsPerPage = 30

func (h *Handler) PageAccountStars(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	data, err := h.accountStarsData(r, claims.UserID, r.URL.Query())
	if err != nil {
		slog.Error("stars: failed to load starred repositories", "username", claims.Username, "error", err)
		h.ServerError(w, r)
		return
	}
	h.render(w, r, pages.AccountStars(data))
}

func (h *Handler) accountStarsData(r *http.Request, userID int64, q url.Values) (view.AccountStarsData, error) {
	ctx := r.Context()
	filter := model.StarFilter{
		Query:    strings.TrimSpace(q.Get("q")),
		Language: q.Get("language"),
		Sort:     model.ValidStarSort(q.Get("sort")),
	}
	page := 1
	if n, err := strconv.Atoi(q.Get("page")); err == nil {
		page = n
	}
	list, err := h.Services.Star.ListStarred(ctx, userID, filter, page, starsPerPage)
	if err != nil {
		return view.AccountStarsData{}, err
	}
	languages, err := h.Services.Star.StarredLanguages(ctx, userID)
	if err != nil {
		return view.AccountStarsData{}, err
	}
	return view.AccountStarsData{
		BasePage:  withAccountSubnav(basePage(r, h.Services), "stars", h.accountCounts(ctx, userID)),
		Filter:    filter,
		Stars:     list,
		Languages: languages,
	}, nil
}

func (h *Handler) PageAttention(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := middleware.ClaimsFromContext(ctx)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	all, err := h.Services.Attention.ForUser(ctx, claims.UserID)
	if err != nil {
		slog.Error("attention: failed to load items", "user_id", claims.UserID, "error", err)
		h.ServerError(w, r)
		return
	}

	kind := r.URL.Query().Get("kind")
	switch kind {
	case "mentions", "reviews", "assigned":
	default:
		kind = "all"
	}

	sortBy := r.URL.Query().Get("sort")
	switch sortBy {
	case "newest", "oldest":
	default:
		sortBy = "overdue"
	}

	counts := map[string]int{"all": len(all), "mentions": 0, "reviews": 0, "assigned": 0}
	for _, item := range all {
		switch item.Kind {
		case service.AttentionIssueAssigned, service.AttentionPRAssigned:
			counts["assigned"]++
		case service.AttentionPRReviewRequested:
			counts["reviews"]++
		case service.AttentionMention:
			counts["mentions"]++
		}
	}

	var items []service.AttentionItem
	if kind == "all" {
		items = all
	} else {
		for _, item := range all {
			switch kind {
			case "assigned":
				if item.Kind == service.AttentionIssueAssigned || item.Kind == service.AttentionPRAssigned {
					items = append(items, item)
				}
			case "reviews":
				if item.Kind == service.AttentionPRReviewRequested {
					items = append(items, item)
				}
			case "mentions":
				if item.Kind == service.AttentionMention {
					items = append(items, item)
				}
			}
		}
	}

	switch sortBy {
	case "newest":
		sort.Slice(items, func(i, j int) bool { return items[i].UpdatedAt.After(items[j].UpdatedAt) })
	case "oldest":
		sort.Slice(items, func(i, j int) bool { return items[i].UpdatedAt.Before(items[j].UpdatedAt) })
	default:
		sort.Slice(items, func(i, j int) bool { return items[i].WaitingSince.Before(items[j].WaitingSince) })
	}

	data := view.AttentionData{
		BasePage: withAccountSubnav(basePage(r, h.Services), "attention", h.accountCounts(ctx, claims.UserID)),
		Items:    items,
		Kind:     kind,
		Sort:     sortBy,
		Counts:   counts,
		Total:    len(all),
	}
	h.render(w, r, pages.AccountAttention(data))
}

// accountPullRows draws /pulls rows with the same component as a repository's list. "required" never appears as a review
// state here: it depends on each repository's branch rules, which a cross-repository list doesn't load.
func accountPullRows(pulls []store.PullListItem, stateFilter, sort string, comments map[int64]int, labels map[int64][]model.Label, ci map[int64]service.CIChecks, reviewers map[int64][]model.PullReview, reviewStates map[int64]string, markers map[int64]service.RowMarkers) []components.PRListRowData {
	rows := make([]components.PRListRowData, 0, len(pulls))
	for _, pr := range pulls {
		state := string(pr.State)
		if pr.IsDraft && pr.State == string(model.PRStateOpen) {
			state = "draft"
		}
		row := components.PRListRowData{
			OwnerName:    ownerOf(pr.RepoFullName),
			RepoName:     repoOf(pr.RepoFullName),
			ShowRepo:     true,
			Number:       pr.Number,
			Title:        pr.Title,
			Author:       pr.AuthorName,
			State:        state,
			HideState:    state == stateFilter || stateFilter == "ready" && state == "open",
			CommentCount: comments[pr.ID],
			Conflicts:    markers[pr.ID].HasConflicts,
			Unresolved:   markers[pr.ID].UnresolvedThreads,
			HeadBranch:   pr.HeadBranch,
			BaseBranch:   pr.BaseBranch,
			OpenedAt:     accountPullTime(sort, pr),
		}
		if rs := reviewStates[pr.ID]; state == "open" && (rs == "approved" || rs == "changes_requested") {
			row.ReviewState = rs
		}
		for _, l := range labels[pr.ID] {
			row.LabelChips = append(row.LabelChips, components.LabelChipData{Name: l.Name, Color: l.Color})
		}
		for _, rv := range reviewers[pr.ID] {
			if rv.AuthorName != "" {
				row.Reviewers = append(row.Reviewers, rv.AuthorName)
			}
		}
		if c, ok := ci[pr.ID]; ok && c.Required > 0 {
			row.CITotal, row.CIPassing, row.CIStatus = c.Required, c.Passing, "pending"
			if c.Passing == c.Required {
				row.CIStatus = "success"
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func ownerOf(full string) string { o, _, _ := strings.Cut(full, "/"); return o }

func repoOf(full string) string { _, r, _ := strings.Cut(full, "/"); return r }

// accountPullTime says which moment a row's time is: the update when the list is sorted by it, the opening otherwise.
func accountPullTime(sort string, pr store.PullListItem) string {
	if sort == "updated" {
		return "updated " + pullFormatRelative(pr.UpdatedAt)
	}
	return "opened " + pullFormatRelative(pr.CreatedAt)
}
