package handler

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const pulseWeeks = 5

func (h *Handler) PagePulse(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	userID := viewerOf(r)

	// Totals start where the weekly charts do, so each card's figures cover its chart's dates.
	now := time.Now()
	since := service.WeekWindowStart(now, pulseWeeks)

	issuesOpened, err := h.Services.Issue.CountCreatedSince(r.Context(), repo.ID, since)
	if err != nil {
		slog.Warn("pulse: count issues created failed", "repo_id", repo.ID, "error", err)
	}
	issuesClosed, err := h.Services.Issue.CountClosedSince(r.Context(), repo.ID, since)
	if err != nil {
		slog.Warn("pulse: count issues closed failed", "repo_id", repo.ID, "error", err)
	}
	pullsOpened, err := h.Services.Pull.CountCreatedSince(r.Context(), repo.ID, since)
	if err != nil {
		slog.Warn("pulse: count pulls created failed", "repo_id", repo.ID, "error", err)
	}
	pullsMerged, err := h.Services.Pull.CountMergedSince(r.Context(), repo.ID, since)
	if err != nil {
		slog.Warn("pulse: count pulls merged failed", "repo_id", repo.ID, "error", err)
	}

	commitsWeekly, err := h.Services.Code.CommitsPerWeek(r.Context(), refs, repo.DefaultBranch, pulseWeeks)
	if err != nil {
		slog.Warn("pulse: weekly commits failed", "repo_id", repo.ID, "error", err)
	}
	issuesWeekly, err := h.Services.Issue.WeeklyCreated(r.Context(), repo.ID, pulseWeeks)
	if err != nil {
		slog.Warn("pulse: weekly issues failed", "repo_id", repo.ID, "error", err)
	}
	pullsWeekly, err := h.Services.Pull.WeeklyCreated(r.Context(), repo.ID, pulseWeeks)
	if err != nil {
		slog.Warn("pulse: weekly pulls failed", "repo_id", repo.ID, "error", err)
	}

	recentCommits := 0
	for _, n := range commitsWeekly {
		recentCommits += n
	}

	contributors, _, err := h.Services.Repo.Contributors(r.Context(), owner, repoName, repo.DefaultBranch, since, 0)
	if err != nil {
		slog.Warn("pulse: contributor stats failed", "repo_id", repo.ID, "error", err)
	}
	if len(contributors) > 10 {
		contributors = contributors[:10]
	}

	canManage := userID != nil && h.Services.Repo.CanManage(r.Context(), repo, *userID)

	h.render(w, h.withAvatars(r, contributorNames(contributors)...), pages.Pulse(view.PulseData{
		BasePage:      h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "insights", canManage),
		Repo:          *repo,
		Owner:         owner,
		RepoName:      repoName,
		Since:         since,
		Until:         now,
		IssuesOpened:  issuesOpened,
		IssuesClosed:  issuesClosed,
		PullsOpened:   pullsOpened,
		PullsMerged:   pullsMerged,
		RecentCommits: recentCommits,
		CommitsWeekly: commitsWeekly,
		IssuesWeekly:  issuesWeekly,
		PullsWeekly:   pullsWeekly,
		Contributors:  contributors,
	}))
}

const contributorLineBudget = 4 * time.Second

func (h *Handler) PageContributors(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	userID := viewerOf(r)

	poll := r.Header.Get("HX-Request") == "true" && r.URL.Query().Has("lines")
	budget := time.Duration(0)
	if poll {
		budget = contributorLineBudget
	}
	rows, counted, err := h.Services.Repo.Contributors(r.Context(), owner, repoName, repo.DefaultBranch, time.Time{}, budget)
	if err != nil {
		slog.Error("contributors: load failed", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
		return
	}

	data := view.ContributorsData{Repo: repo, Rows: rows, Counting: !counted}
	r = h.withAvatars(r, contributorNames(rows)...)
	if poll {
		h.render(w, r, pages.ContributorsTable(data))
		return
	}
	canManage := userID != nil && h.Services.Repo.CanManage(r.Context(), repo, *userID)
	data.BasePage = h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "insights", canManage)
	h.render(w, r, pages.Contributors(data))
}
