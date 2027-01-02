package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

const (
	homePublicRepoLimit = 8
	homeRecentRepoLimit = 5
	homeWorkRowLimit    = 4
	// Enough to put what needs action first; past it, the order and detail line cover only the newest.
	homeWorkScanLimit = 50
	homeBranchLimit   = 3
	homeBranchWindow  = 14 * 24 * time.Hour
	// Each candidate opens its repository, so a user with many stale pushes can't slow the page down.
	homeBranchScanLimit = 10
	homeActivityEvents  = 20
)

func (h *Handler) PageHome(w http.ResponseWriter, r *http.Request) {
	data := view.HomeData{BasePage: basePage(r, h.Services)}
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		h.loadPublicHome(r.Context(), &data)
		h.render(w, r, pages.Home(data))
		return
	}
	h.loadSignedInHome(r, claims, &data)
	actors := make([]string, len(data.Activity))
	for i, e := range data.Activity {
		actors[i] = e.ActorName
	}
	h.render(w, h.withAvatars(r, actors...), pages.Home(data))
}

func (h *Handler) loadPublicHome(ctx context.Context, data *view.HomeData) {
	repos, err := h.Services.Repo.ListVisibleTo(ctx, nil)
	if err != nil {
		slog.Error("home: public repository list failed", "error", err)
		data.LoadWarnings = append(data.LoadWarnings, "We couldn't load the repositories right now. Refresh to try again.")
		return
	}
	sort.SliceStable(repos, func(i, j int) bool { return repos[i].UpdatedAt.After(repos[j].UpdatedAt) })
	data.TotalPublic = len(repos)
	data.PublicRepos = repos[:min(len(repos), homePublicRepoLimit)]
	ids := make([]int64, len(data.PublicRepos))
	for i, repo := range data.PublicRepos {
		ids[i] = repo.ID
	}
	if data.OpenPRs, err = h.Services.Pull.CountOpenByRepoIDs(ctx, ids, nil); err != nil {
		slog.Warn("home: open PR counts failed", "error", err)
	}
}

func (h *Handler) loadSignedInHome(r *http.Request, claims middleware.Claims, data *view.HomeData) {
	ctx, userID := r.Context(), claims.UserID
	failed := func(what string, err error) {
		slog.Error("home: "+what+" failed", "user_id", userID, "error", err)
		if len(data.LoadWarnings) == 0 {
			data.LoadWarnings = append(data.LoadWarnings, "Some of your overview couldn't be loaded right now. Refresh to try again.")
		}
	}
	data.BasePage = withAccountSubnav(data.BasePage, "overview", h.accountCounts(ctx, userID))

	items, err := h.Services.Attention.ForUser(ctx, userID)
	if err != nil {
		failed("attention list", err)
	}
	pulls, pullsErr := h.homePullsTab(ctx, claims)
	if pullsErr != nil {
		failed("pull request list", pullsErr)
	}
	issues, issuesErr := h.homeIssuesTab(ctx, claims)
	if issuesErr != nil {
		failed("issue list", issuesErr)
	}
	data.Work = []view.HomeWorkTab{h.homeReviewTab(ctx, items), pulls, issues, homeMentionsTab(items, time.Now())}
	data.Work[0].Unavailable = err != nil
	data.Work[1].Unavailable = pullsErr != nil
	data.Work[2].Unavailable = issuesErr != nil
	data.Work[3].Unavailable = err != nil

	if data.Branches, err = h.homeBranches(ctx, userID); err != nil {
		failed("branch list", err)
	}

	if repos, err := h.Services.Repo.ListForUser(ctx, userID, "all"); err != nil {
		failed("repository list", err)
	} else {
		sort.SliceStable(repos, func(i, j int) bool { return repos[i].UpdatedAt.After(repos[j].UpdatedAt) })
		data.Recent = repos[:min(len(repos), homeRecentRepoLimit)]
	}

	if data.Activity, err = h.Services.Event.Feed(ctx, int(userID), "all", 1, homeActivityEvents); err != nil {
		failed("activity feed", err)
	}

	thisYear := time.Now().UTC().Year()
	data.HeatmapYear = thisYear
	if y, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil && y >= 2000 && y <= thisYear {
		data.HeatmapYear = y
	}
	if data.Heatmap, data.HeatmapTotal, err = h.Services.CommitStats.HeatmapForYear(ctx, userID, data.HeatmapYear); err != nil {
		failed("heatmap", err)
	}
	if data.CommitsLast7, err = h.Services.CommitStats.CommitsForUserSince(ctx, userID, 7); err != nil {
		failed("commits in the last 7 days", err)
	}
	if data.CommitRepos7, err = h.Services.CommitStats.DistinctReposForUserSince(ctx, userID, 7); err != nil {
		failed("repositories in the last 7 days", err)
	}
	years, err := h.Services.CommitStats.CommitYearsForUser(ctx, userID)
	if err != nil {
		failed("commit years", err)
	}
	years = append(slices.Clone(years), thisYear, data.HeatmapYear)
	slices.Sort(years)
	years = slices.Compact(years)
	slices.Reverse(years)
	data.HeatmapYears = years
}

func (h *Handler) homeReviewTab(ctx context.Context, items []service.AttentionItem) view.HomeWorkTab {
	tab := view.HomeWorkTab{
		ID: "review", Label: "To review", Empty: "No one is waiting for your review.",
		AllURL: "/attention?kind=reviews", AllLabel: "All review requests",
	}
	waiting := attentionOfKind(items, service.AttentionPRReviewRequested)
	tab.Count = len(waiting)
	if len(waiting) == 0 {
		return tab
	}
	tab.Detail = "oldest waiting " + timefmt.Elapsed(waiting[0].WaitingSince)
	shown := waiting[:min(len(waiting), homeWorkRowLimit)]
	ids := make([]int64, len(shown))
	for i, item := range shown {
		ids[i] = item.RefID
	}
	ci, err := h.Services.CommitStatus.CIByPullIDs(ctx, ids)
	if err != nil {
		slog.Warn("home: failed to load checks", "error", err)
	}
	for _, item := range shown {
		row := homeAttentionRow(item, "requested")
		if components.AttentionOverdue(item) {
			row.Badge, row.BadgeVariant = "Waiting "+timefmt.Elapsed(item.WaitingSince), components.BadgeWarning
		} else if c, ok := ci[item.RefID]; ok && c.Total > 0 {
			row.Badge, row.BadgeVariant = homeChecksLabel(string(c.State)), components.BadgeNeutral
		}
		tab.Rows = append(tab.Rows, row)
	}
	return tab
}

func homeChecksLabel(state string) string {
	switch state {
	case "success":
		return "Checks passed"
	case "failure", "error":
		return "Checks failed"
	default:
		return "Checks running"
	}
}

func homeMentionsTab(items []service.AttentionItem, now time.Time) view.HomeWorkTab {
	tab := view.HomeWorkTab{
		ID: "mentions", Label: "Mentions", Empty: "No one has mentioned you in an open thread.",
		AllURL: "/attention?kind=mentions", AllLabel: "All mentions",
	}
	mentions := attentionOfKind(items, service.AttentionMention)
	slices.Reverse(mentions)
	tab.Count = len(mentions)
	recent := 0
	for _, m := range mentions {
		if now.Sub(m.WaitingSince) < 24*time.Hour {
			recent++
		}
	}
	if recent > 0 {
		tab.Detail = strconv.Itoa(recent) + " new today"
	} else {
		tab.Detail = "none new today"
	}
	for _, item := range mentions[:min(len(mentions), homeWorkRowLimit)] {
		row := homeAttentionRow(item, "mentioned")
		row.BadgeVariant = components.BadgeNeutral
		if row.Badge = "Issue"; item.IsPull {
			row.Badge = "Pull request"
		}
		tab.Rows = append(tab.Rows, row)
	}
	return tab
}

// ForUser returns the longest waiting first, and this keeps that order.
func attentionOfKind(items []service.AttentionItem, kind service.AttentionKind) []service.AttentionItem {
	var out []service.AttentionItem
	for _, item := range items {
		if item.Kind == kind {
			out = append(out, item)
		}
	}
	return out
}

func homeAttentionRow(item service.AttentionItem, verb string) view.HomeWorkRow {
	return view.HomeWorkRow{
		URL: item.URL, IsPull: item.IsPull, Title: item.Title, Repo: item.RepoName, Number: item.Number,
		Verb: verb, At: item.WaitingSince,
	}
}

func (h *Handler) homePullsTab(ctx context.Context, claims middleware.Claims) (view.HomeWorkTab, error) {
	tab := view.HomeWorkTab{
		ID: "pulls", Label: "Your pull requests", Empty: "You have no open pull requests.",
		AllURL: "/pulls", AllLabel: "All your pull requests",
	}
	pulls, total, err := h.Services.Pull.ListInvolving(ctx, claims.UserID,
		store.ListFilter{Author: claims.Username, State: "open", Sort: "updated", Limit: homeWorkScanLimit})
	if err != nil {
		return tab, err
	}
	tab.Count = total
	ids := make([]int64, len(pulls))
	for i, p := range pulls {
		ids[i] = p.ID
	}
	ci, err := h.Services.CommitStatus.CIByPullIDs(ctx, ids)
	if err != nil {
		return tab, err
	}
	reviewStates, err := h.Services.Pull.ReviewStatesByIDs(ctx, ids)
	if err != nil {
		return tab, err
	}
	markers, err := h.Services.Pull.ListRowMarkers(ctx, pulls)
	if err != nil {
		return tab, err
	}
	blocked, approved := 0, 0
	for _, p := range accountPullRows(pulls, "updated", nil, nil, ci, nil, reviewStates, markers, h.queuePlaces(ctx, ids, &claims.UserID)) {
		status := components.PullRowStatusOf(p)
		switch status.Variant {
		case components.BadgeDestructive:
			blocked++
		case components.BadgeSuccess:
			approved++
		}
		repo := p.OwnerName + "/" + p.RepoName
		tab.Rows = append(tab.Rows, view.HomeWorkRow{
			URL: "/" + repo + "/pulls/" + strconv.Itoa(p.Number), IsPull: true, Draft: p.State == "draft",
			Title: p.Title, Repo: repo, Number: p.Number, Verb: p.AtVerb, At: p.At,
			Badge: status.Label, BadgeVariant: status.Variant,
		})
	}
	rank := map[components.BadgeVariant]int{components.BadgeDestructive: 0, components.BadgeSuccess: 1}
	order := func(row view.HomeWorkRow) int {
		if n, ok := rank[row.BadgeVariant]; ok {
			return n
		}
		return len(rank)
	}
	sort.SliceStable(tab.Rows, func(i, j int) bool { return order(tab.Rows[i]) < order(tab.Rows[j]) })
	tab.Rows = tab.Rows[:min(len(tab.Rows), homeWorkRowLimit)]

	var parts []string
	if blocked > 0 {
		parts = append(parts, components.Count(blocked, "needs", "need")+" changes")
	}
	if approved > 0 {
		parts = append(parts, strconv.Itoa(approved)+" approved")
	}
	if tab.Detail = strings.Join(parts, ", "); tab.Detail == "" {
		tab.Detail = "waiting on others"
	}
	return tab, nil
}

func (h *Handler) homeIssuesTab(ctx context.Context, claims middleware.Claims) (view.HomeWorkTab, error) {
	tab := view.HomeWorkTab{
		ID: "issues", Label: "Assigned issues", Empty: "No open issues are assigned to you.",
		AllURL: "/issues", AllLabel: "All your issues", Detail: "none due this week",
	}
	issues, total, err := h.Services.Issue.ListInvolving(ctx, claims.UserID,
		store.ListFilter{Assignee: claims.Username, State: "open", Sort: "updated", Limit: homeWorkScanLimit})
	if err != nil {
		return tab, err
	}
	tab.Count = total
	soon := 0
	for _, is := range issues {
		if is.MilestoneDue != nil && timefmt.DueSoon(*is.MilestoneDue) {
			soon++
		}
	}
	if soon > 0 {
		tab.Detail = strconv.Itoa(soon) + " due this week"
	}
	sort.SliceStable(issues, func(i, j int) bool {
		a, b := issues[i].MilestoneDue, issues[j].MilestoneDue
		return a != nil && (b == nil || a.Before(*b))
	})
	for _, is := range issues[:min(len(issues), homeWorkRowLimit)] {
		row := view.HomeWorkRow{
			URL:   "/" + is.RepoFullName + "/issues/" + strconv.Itoa(is.Number),
			Title: is.Title, Repo: is.RepoFullName, Number: is.Number, Verb: "updated", At: is.UpdatedAt,
			Badge: is.Milestone, BadgeVariant: components.BadgeNeutral,
		}
		if is.MilestoneDue != nil && timefmt.DueSoon(*is.MilestoneDue) {
			due := timefmt.Due(*is.MilestoneDue)
			row.Badge, row.BadgeVariant = strings.ToUpper(due[:1])+due[1:], components.BadgeWarning
		}
		tab.Rows = append(tab.Rows, row)
	}
	return tab, nil
}

func (h *Handler) homeBranches(ctx context.Context, userID int64) ([]view.HomeBranch, error) {
	pushed, err := h.Services.Event.UnproposedPushes(ctx, userID, time.Now().Add(-homeBranchWindow), homeBranchScanLimit)
	if err != nil {
		return nil, err
	}
	repoIDs := make([]int64, len(pushed))
	for i, p := range pushed {
		repoIDs[i] = p.RepoID
	}
	open, err := h.Services.Contribution.MayOpenPulls(ctx, userID, repoIDs)
	if err != nil {
		return nil, err
	}
	var out []view.HomeBranch
	for _, p := range pushed {
		if len(out) == homeBranchLimit {
			break
		}
		if !slices.Contains(open, p.RepoID) {
			continue
		}
		repo, err := h.Services.Repo.Get(ctx, p.OwnerName, p.RepoName)
		if err != nil {
			slog.Warn("home: loading a pushed repository failed", "repo", p.OwnerName+"/"+p.RepoName, "error", err)
			continue
		}
		ahead, err := h.Services.Code.CommitsAhead(ctx, h.embeddedRefs(ctx, repo, &userID), p.DefaultBranch, p.Branch)
		if err != nil {
			if !errors.Is(err, plumbing.ErrReferenceNotFound) {
				slog.Warn("home: comparing a pushed branch failed", "repo", p.OwnerName+"/"+p.RepoName, "branch", p.Branch, "error", err)
			}
			continue
		}
		if ahead == 0 {
			continue
		}
		out = append(out, view.HomeBranch{
			Repo: p.OwnerName + "/" + p.RepoName, Branch: p.Branch, Base: p.DefaultBranch, Ahead: ahead, PushedAt: p.PushedAt,
		})
	}
	return out, nil
}
