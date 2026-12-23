package handler

import (
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/listquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

func (h *Handler) PagePulls(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	if redirectListForm(w, r, "/"+url.PathEscape(owner)+"/"+url.PathEscape(repoName)+"/pulls") {
		return
	}

	var callerID *int64
	canManage, canTriage := false, false
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		callerID = &claims.UserID
		canManage = h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
		canTriage = h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
	}

	allMilestones, err := h.Services.Milestone.ListByRepo(r.Context(), owner, repoName, callerID)
	if err != nil {
		slog.Warn("pulls: milestone list failed", "owner", owner, "repo", repoName, "error", err)
	}
	allLabels, err := h.Services.Label.ListByRepo(r.Context(), owner, repoName)
	if err != nil {
		slog.Warn("pulls: label list failed", "owner", owner, "repo", repoName, "error", err)
	}
	people, err := h.Services.Issue.Participants(r.Context(), owner, repoName, callerID)
	if err != nil {
		slog.Warn("pulls: participants failed", "owner", owner, "repo", repoName, "error", err)
	}

	q := listMilestoneTitle(listquery.FromValues(r.URL.Query()), allMilestones).Without(listquery.KeyRepo, "")
	q, foreign := foreignQualifiers(q, false)
	q = q.OnlyStates("open", "ready", "draft", "merged", "closed")
	stateFilter := q.State
	if stateFilter == "" {
		stateFilter = "open"
	}
	if q.State == "open" {
		q = q.Without(listquery.KeyIs, "")
	}

	page := listPage(r)
	asked := page
	serviceRows, total, err := h.Services.Pull.ListWithCIStatus(r.Context(), owner, repoName, listStoreFilter(listViewer(r), q, stateFilter, page))
	if err == nil && len(serviceRows) == 0 && total > 0 && page > 1 {
		page = listTotalPages(total)
		serviceRows, total, err = h.Services.Pull.ListWithCIStatus(r.Context(), owner, repoName, listStoreFilter(listViewer(r), q, stateFilter, page))
	}
	if err != nil {
		slog.Error("pulls: list failed", "owner", owner, "repo", repoName, "error", err)
		h.ServerError(w, r)
		return
	}
	counts, countErr := h.Services.Pull.CountByState(r.Context(), owner, repoName)
	if countErr != nil {
		slog.Warn("pulls: tab counts failed; showing 0", "owner", owner, "repo", repoName, "error", countErr)
	}
	repoEmpty := countErr == nil && counts.Open+counts.Merged+counts.Closed == 0
	if q.HasFilters() {
		tabs, err := filteredTabCounts([]string{"open", "merged", "closed"}, stateFilter, total, func(s string) (int, error) {
			f := listStoreFilter(listViewer(r), q, s, 1)
			f.Limit = 1
			_, n, err := h.Services.Pull.ListWithCIStatus(r.Context(), owner, repoName, f)
			return n, err
		})
		if err != nil {
			slog.Warn("pulls: filtered tab counts failed", "owner", owner, "repo", repoName, "error", err)
		}
		counts = store.PullStateCounts{Open: tabs["open"], Merged: tabs["merged"], Closed: tabs["closed"]}
	}

	ids := make([]int64, len(serviceRows))
	for i, sr := range serviceRows {
		ids[i] = sr.ID
	}
	places := h.stackPlaces(r.Context(), ids)
	rows := make([]components.PRListRowData, 0, len(serviceRows))
	for _, sr := range serviceRows {
		rowState := string(sr.State)
		if sr.IsDraft && sr.State == model.PRStateOpen {
			rowState = "draft"
		}

		labelChips := make([]components.LabelChipData, 0, len(sr.LabelChips))
		for _, l := range sr.LabelChips {
			labelChips = append(labelChips, components.LabelChipData{Name: l.Name, Color: l.Color})
		}

		reviewers := make([]string, 0, len(sr.Reviewers))
		for _, rv := range sr.Reviewers {
			if rv.AuthorName != "" {
				reviewers = append(reviewers, rv.AuthorName)
			}
		}

		row := components.PRListRowData{
			OwnerName:    owner,
			RepoName:     repoName,
			Number:       sr.Number,
			Title:        sr.Title,
			Author:       sr.AuthorName,
			State:        rowState,
			HideState:    rowState == stateFilter || stateFilter == "ready" && rowState == "open",
			CIStatus:     sr.CIStatus,
			CIPassing:    sr.CIPassing,
			CITotal:      sr.CITotal,
			CommentCount: sr.CommentCount,
			Conflicts:    sr.HasConflicts,
			Unresolved:   sr.UnresolvedThreads,
			ReviewState:  sr.ReviewState,
			HeadBranch:   sr.HeadBranch,
			BaseBranch:   sr.BaseBranch,
			LabelChips:   labelChips,
			Reviewers:    reviewers,
			OpenedAt:     pullFormatRelative(sr.CreatedAt),
			Stack:        places[sr.ID],
		}
		if canTriage {
			row.SelectID = sr.ID
			for _, l := range sr.LabelChips {
				row.Bulk.LabelIDs = append(row.Bulk.LabelIDs, l.ID)
			}
			for _, u := range sr.AssigneeChips {
				row.Bulk.Assignees = append(row.Bulk.Assignees, u.Username)
			}
		}
		rows = append(rows, row)
	}

	base := "/" + owner + "/" + repoName + "/pulls"
	totalPages := listTotalPages(total)
	var prevURL, nextURL string
	if page > 1 {
		prevURL = listURL(base, q, page-1)
	}
	if page < totalPages {
		nextURL = listURL(base, q, page+1)
	}
	_, signedIn := middleware.ClaimsFromContext(r.Context())
	tab := func(state string) string {
		if state == "open" {
			return listURL(base, q.Without(listquery.KeyIs, ""), 1)
		}
		return listURL(base, q.With(listquery.KeyIs, state), 1)
	}

	filter := listFilterData(base, "pull request", true, q, total, people, signedIn, allLabels, allMilestones)
	// Drafts count under Open, so ready for review and draft narrow that tab rather than having tabs of their own.
	if stateFilter == "ready" || stateFilter == "draft" {
		filter.Chips = withPullStatusChip(filter.Chips, q, func(q listquery.Query) string { return listURL(base, q, 1) })
	}
	filter.Menus = slices.Insert(filter.Menus, len(filter.Menus)-1, pullStatusMenu(q))

	h.render(w, r, pages.Pulls(view.PullsData{
		BasePage:    h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "pull_requests", canManage),
		Repo:        *repo,
		Owner:       owner,
		RepoName:    repoName,
		StateFilter: stateFilter,
		OpenURL:     tab("open"),
		MergedURL:   tab("merged"),
		ClosedURL:   tab("closed"),
		Filter:      withPageNotice(withNotices(filter, foreign), asked, page),
		ClearURL:    listURL(base, listquery.Query{State: q.State}, 1),
		Page:        page,
		TotalPages:  totalPages,
		PrevURL:     prevURL,
		NextURL:     nextURL,
		RepoEmpty:   repoEmpty,
		OpenCount:   counts.Open,
		MergedCount: counts.Merged,
		ClosedCount: counts.Closed,
		Rows:        rows,
		Bulk:        bulkSelect(canTriage, r, base+"/bulk", "pull requests", map[string]string{"open": "close", "ready": "close", "draft": "close", "closed": "reopen"}[stateFilter], allLabels, allMilestones, people),
	}))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func collaboratorUsernames(perms []model.Permission) []string {
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		if p.Username != "" {
			out = append(out, p.Username)
		}
	}
	return out
}

func pullFormatRelative(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		m := int(d / time.Minute)
		if m == 1 {
			return "1 minute ago"
		}
		return strconv.Itoa(m) + " minutes ago"
	case d < 24*time.Hour:
		h := int(d / time.Hour)
		if h == 1 {
			return "1 hour ago"
		}
		return strconv.Itoa(h) + " hours ago"
	case d < 7*24*time.Hour:
		days := int(d / (24 * time.Hour))
		if days == 1 {
			return "1 day ago"
		}
		return strconv.Itoa(days) + " days ago"
	default:
		return timefmt.Date(t)
	}
}
