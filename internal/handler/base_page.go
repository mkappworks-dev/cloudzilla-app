package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/adminmode"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

// Best-effort: each optional field degrades to zero value on failure rather than 500ing the whole layout.
func basePage(r *http.Request, services *service.Services) BasePage {
	allowLogin := services.SiteSetting.AllowLogin(r.Context())
	allowRegistration := services.SiteSetting.AllowRegistration(r.Context())
	ciEnabled := services.WorkflowRun.Enabled()
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		return BasePage{AllowLogin: allowLogin, AllowRegistration: allowRegistration, CIEnabled: ciEnabled, Path: r.URL.Path}
	}
	count, err := services.Notification.CountUnread(r.Context(), claims.UserID)
	if err != nil {
		slog.Error("basePage: unread notification count failed; rendering 0",
			"error", err, "user_id", claims.UserID, "path", r.URL.Path)
		count = 0
	}
	page := BasePage{CurrentUser: &claims, UnreadNotifCount: count, AllowLogin: allowLogin, AllowRegistration: allowRegistration, CIEnabled: ciEnabled}
	if st := adminmode.FromContext(r.Context()); st != nil && st.UserID() == claims.UserID {
		page.AdminMode = &view.AdminModeInfo{ExpiresAt: st.ExpiresAt()}
	}
	if prefs, err := services.User.LayoutPrefs(r.Context(), claims.UserID); err != nil {
		slog.Error("basePage: layout prefs lookup failed; rendering defaults",
			"error", err, "user_id", claims.UserID, "path", r.URL.Path)
	} else {
		page.CodeLight, page.CodeDark, page.AvatarKey = prefs.CodeLight, prefs.CodeDark, prefs.AvatarKey
		page.ShortcutsOff = !prefs.KeyboardShortcuts
	}
	memberships, err := services.Org.ListMembershipsForUser(r.Context(), claims.UserID)
	if err != nil {
		slog.Error("basePage: workspace switcher org list failed; degrading to personal-only",
			"error", err, "user_id", claims.UserID, "path", r.URL.Path)
	} else {
		entries := make([]view.OrgEntry, 0, len(memberships))
		for _, m := range memberships {
			entries = append(entries, view.OrgEntry{Org: m.Org, Role: m.Role})
		}
		page.UserOrgs = entries
	}
	return page
}

// readableRepo loads a repo for a signed-in viewer. A repo the viewer can't read
// gets the same 404 as a missing one, so callers must run it before any
// CanWrite/CanManage 403, or that 403 would confirm a private repo exists.
func (h *Handler) readableRepo(w http.ResponseWriter, r *http.Request, owner, repoName string, viewerID int64) (*model.Repository, bool) {
	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil || !h.Services.Repo.CanRead(r.Context(), repo, &viewerID) {
		h.NotFound(w, r)
		return nil, false
	}
	return repo, true
}

// readableRepoPage is readableRepo for pages an anonymous viewer can open.
func (h *Handler) readableRepoPage(w http.ResponseWriter, r *http.Request, owner, repoName string) (*model.Repository, bool) {
	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil || !h.Services.Repo.CanRead(r.Context(), repo, viewerOf(r)) {
		h.NotFound(w, r)
		return nil, false
	}
	return repo, true
}

// The repo-switcher list is best-effort: a failed lookup leaves it empty.
func (h *Handler) withRepoSubnav(ctx context.Context, base BasePage, repo *model.Repository, active string, canManage bool) BasePage {
	var viewerID *int64
	if base.CurrentUser != nil {
		viewerID = &base.CurrentUser.UserID
	}
	base.OwnerContext = repo.OwnerName
	canWrite := viewerID != nil && h.Services.Repo.CanWrite(ctx, repo, *viewerID)
	base.RepoSubnav = &view.RepoSubnavInfo{
		CanWrite:         canWrite,
		OwnerName:        repo.OwnerName,
		RepoName:         repo.Name,
		Active:           active,
		CanManage:        canManage,
		Private:          repo.Private,
		DefaultBranch:    repo.DefaultBranch,
		ContentReadOnly:  repo.ContentReadOnly(),
		IsMirror:         repo.IsMirror,
		ShowActions:      h.Services.WorkflowRun.ActionsVisible(ctx, repo.ID),
		AllowIssues:      repo.AllowIssues,
		AllowDiscussions: repo.AllowDiscussions,
		AllowProjects:    repo.AllowProjects,
		AllowWiki:        repo.AllowWiki,
		Counts:           h.repoSubnavCounts(ctx, repo, viewerID),
	}
	if canWrite {
		if n, err := h.Services.SecretAlert.OpenCount(ctx, repo.ID); err == nil {
			base.RepoSubnav.Counts["security"] = n
		} else {
			slog.Warn("repo subnav counts: security query failed; hiding count", "repo_id", repo.ID, "error", err)
		}
	}
	if names, total, err := h.Services.Repo.ListSwitcherNames(ctx, repo.OwnerName, viewerID, view.SwitcherRenderCap); err == nil {
		refs := make([]view.RepoRef, 0, len(names))
		for _, name := range names {
			refs = append(refs, view.RepoRef{Name: name, Path: "/" + repo.OwnerName + "/" + name})
		}
		base.RepoSwitcher = refs
		base.RepoSwitcherTotal = total
	} else {
		slog.Error("withRepoSubnav: repo switcher list failed", "owner", repo.OwnerName, "error", err)
	}
	return base
}

// Best-effort: a failed query drops that tab's count rather than failing the page.
func (h *Handler) repoSubnavCounts(ctx context.Context, repo *model.Repository, viewerID *int64) map[string]int {
	counts := map[string]int{}
	logFail := func(tab string, err error) {
		slog.Warn("repo subnav counts: tab query failed; hiding count",
			"tab", tab, "repo_id", repo.ID, "error", err)
	}
	if n, err := h.Services.Pull.CountOpen(ctx, repo.ID); err == nil {
		counts["pull_requests"] = n
	} else {
		logFail("pull_requests", err)
	}
	if repo.AllowIssues {
		if n, err := h.Services.Issue.CountOpen(ctx, repo.ID, viewerID); err == nil {
			counts["issues"] = n
		} else {
			logFail("issues", err)
		}
	}
	if repo.AllowDiscussions {
		if n, err := h.Services.Discussion.CountByRepo(ctx, repo.ID); err == nil {
			counts["discussions"] = n
		} else {
			logFail("discussions", err)
		}
	}
	if n, err := h.Services.Release.CountPublished(ctx, repo.ID); err == nil {
		counts["releases"] = n
	} else {
		logFail("releases", err)
	}
	if n, err := h.Services.Package.CountByRepo(ctx, repo.ID); err == nil {
		counts["packages"] = n
	} else {
		logFail("packages", err)
	}
	return counts
}

func withAccountSubnav(base BasePage, active string, counts map[string]int) BasePage {
	info := &view.AccountSubnavInfo{Active: active, Counts: counts}
	if base.CurrentUser != nil {
		info.Username = base.CurrentUser.Username
	}
	base.AccountSubnav = info
	return base
}

func withOrgSubnav(base BasePage, org, active string, isMember, canManage bool) BasePage {
	base.OrgSubnav = &view.OrgSubnavInfo{Active: active, OrgName: org, ShowTeams: isMember, CanManage: canManage}
	return base
}

func withExploreSubnav(base BasePage, active string) BasePage {
	base.ExploreSubnav = &view.ExploreSubnavInfo{Active: active}
	return base
}

// Best-effort: any failed query degrades that badge to 0 rather than failing the page.
func (h *Handler) accountCounts(ctx context.Context, userID int64) map[string]int {
	counts := map[string]int{}
	logFail := func(badge string, err error) {
		slog.Warn("account counts: badge query failed; showing 0",
			"badge", badge, "user_id", userID, "error", err)
	}
	if n, err := h.Services.Repo.CountListedForUser(ctx, userID); err == nil {
		counts["repositories"] = n
	} else {
		logFail("repositories", err)
	}
	if n, err := h.Services.Gist.CountByUser(ctx, userID); err == nil {
		counts["gists"] = n
	} else {
		logFail("gists", err)
	}
	if n, err := h.Services.Star.CountByUser(ctx, userID); err == nil {
		counts["stars"] = n
	} else {
		logFail("stars", err)
	}
	// The tab opens on "Created by you", so its badge counts that list, not the assigned one.
	if n, err := h.Services.Pull.CountOpenAuthoredBy(ctx, userID); err == nil {
		counts["pulls"] = n
	} else {
		logFail("pulls", err)
	}
	if n, err := h.Services.Issue.CountOpenAssignedTo(ctx, userID); err == nil {
		counts["issues"] = n
	} else {
		logFail("issues", err)
	}
	if n, err := h.Services.Attention.CountForUser(ctx, userID); err == nil {
		counts["attention"] = n
	} else {
		logFail("attention", err)
	}
	return counts
}
