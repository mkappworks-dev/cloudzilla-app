package handler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/url"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/commitquery"
	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) cloneURLs(r *http.Request, owner, repoName string) (httpURL, sshURL string) {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if hostWithoutPort, _, err := net.SplitHostPort(host); err == nil {
		host = hostWithoutPort
	}
	return fmt.Sprintf("%s://%s/%s/%s.git", scheme, r.Host, owner, repoName),
		fmt.Sprintf("ssh://git@%s:%d/%s/%s.git", host, h.Cfg.Git.SSHPort, owner, repoName)
}

// Git asks a public repository for its refs without credentials first, and that answer leaves private branches out.
func (h *Handler) cloneHidesPrivate(ctx context.Context, refs service.RefView, repo *model.Repository) bool {
	if repo.Private {
		return false
	}
	lists, err := h.Services.RefAccess.ListsByBranch(ctx, refs)
	if err != nil {
		slog.Warn("clone hint: private branches", "repo_id", repo.ID, "error", err)
	}
	return len(lists) > 0
}

func (h *Handler) PageRepo(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	var viewerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		viewerID = &claims.UserID
	}
	if !h.Services.Repo.CanRead(r.Context(), repo, viewerID) {
		h.NotFound(w, r)
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	cloneHTTP, cloneSSH := h.cloneURLs(r, owner, repoName)

	canWrite := false
	var currentUserID int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		canWrite = h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
		currentUserID = claims.UserID
	}

	readmeHTML, readmeName := h.Services.Code.RepoReadme(r.Context(), refs, repo.DefaultBranch)

	starCount, starErr := h.Services.Star.GetStarCount(r.Context(), repo.ID)
	if starErr != nil {
		slog.Warn("repo: star count failed", "owner", owner, "repo", repoName, "error", starErr)
	}
	isStarred := false
	if currentUserID != 0 {
		var isStarredErr error
		isStarred, isStarredErr = h.Services.Star.IsStarred(r.Context(), repo.ID, currentUserID)
		if isStarredErr != nil {
			slog.Warn("repo: is-starred lookup failed", "owner", owner, "repo", repoName, "user_id", currentUserID, "error", isStarredErr)
		}
	}

	forkOfPath := ""
	if repo.IsFork && repo.ForkOfOwner != "" {
		forkOfPath = repo.ForkOfOwner + "/" + repo.ForkOfName
	}

	latestRelease, releaseErr := h.Services.Release.GetLatest(r.Context(), owner, repoName)
	if releaseErr != nil {
		slog.Warn("repo: latest release lookup failed", "owner", owner, "repo", repoName, "error", releaseErr)
	}

	watchLevel := ""
	if currentUserID != 0 {
		watchLevel = h.Services.Watch.GetLevel(r.Context(), currentUserID, repo.ID)
	}

	topics, topicsErr := h.Services.Topic.ListByRepo(r.Context(), repo.ID)
	if topicsErr != nil {
		slog.Warn("repo: topics list failed", "owner", owner, "repo", repoName, "error", topicsErr)
	}
	if topics == nil {
		topics = []model.Topic{}
	}

	canManage := false
	if currentUserID != 0 {
		canManage = h.Services.Repo.CanManage(r.Context(), repo, currentUserID)
	}

	var languages []components.LangBarItem
	if percents, langErr := h.Services.Language.Percentages(r.Context(), repo, repo.DefaultBranch); langErr != nil {
		slog.Warn("repo: language percentages failed", "owner", owner, "repo", repoName, "error", langErr)
	} else {
		languages = make([]components.LangBarItem, 0, len(percents))
		for _, p := range percents {
			languages = append(languages, components.LangBarItem{
				Name:    p.Name,
				Percent: p.Percent,
				Color:   components.LangColor(p.Name),
			})
		}
	}
	contribs, contribErr := h.Services.Repo.TopContributors(r.Context(), owner, repoName, repo.DefaultBranch, 0)
	if contribErr != nil {
		slog.Warn("repo: top contributors failed", "owner", owner, "repo", repoName, "error", contribErr)
	}
	releases, recentReleasesErr := h.Services.Release.ListByRepo(r.Context(), owner, repoName, h.viewerCanWrite(r, repo))
	if recentReleasesErr != nil {
		slog.Warn("repo: recent releases failed", "owner", owner, "repo", repoName, "error", recentReleasesErr)
	}
	packages, packagesErr := h.Services.Package.ListByRepo(r.Context(), repo, viewerOf(r))
	if packagesErr != nil {
		slog.Warn("repo: packages list failed", "owner", owner, "repo", repoName, "error", packagesErr)
	}
	heatmap, heatmapErr := h.Services.Code.CommitsPerDay(r.Context(), refs, repo.DefaultBranch, 90)
	if heatmapErr != nil {
		slog.Warn("repo: heatmap failed", "owner", owner, "repo", repoName, "error", heatmapErr)
	}

	var repoEntries []service.TreeEntryWithLastCommit
	var repoLatestCommit view.TreeLatestCommit
	if entries, lcErr := h.Services.Code.ListEntriesWithLastCommit(r.Context(), refs, repo.DefaultBranch, ""); lcErr == nil {
		repoEntries = entries
		repoLatestCommit = h.treeLatestCommit(r, refs, repo, repo.DefaultBranch, "", false)
	} else if !errors.Is(lcErr, service.ErrEmptyRepo) {
		slog.Warn("repo: entries lookup failed", "owner", owner, "repo", repoName, "error", lcErr)
	}

	branches, tags := h.pickerRefs(r.Context(), refs, owner, repoName, repo.DefaultBranch)

	commitCount := 0
	if n, ccErr := h.Services.Code.CommitCount(r.Context(), refs, repo.DefaultBranch); ccErr != nil {
		slog.Warn("repo: commit count failed", "owner", owner, "repo", repoName, "error", ccErr)
	} else {
		commitCount = n
	}

	var allFiles []string
	filesTruncated := false
	if files, truncated, afErr := h.Services.Code.ListAllFiles(r.Context(), refs, repo.DefaultBranch); afErr != nil {
		slog.Warn("repo: list all files failed", "owner", owner, "repo", repoName, "error", afErr)
	} else {
		allFiles, filesTruncated = files, truncated
	}

	importing, importedFrom := h.importOf(r.Context(), repo, viewerID, canManage)
	h.render(w, r, pages.Repo(view.RepoData{
		BasePage:          h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Repo:              *repo,
		Owner:             owner,
		RepoName:          repoName,
		CloneHTTP:         cloneHTTP,
		CloneSSH:          cloneSSH,
		CloneHidesPrivate: h.cloneHidesPrivate(r.Context(), refs, repo),
		Symbols:           h.folderSymbols(r.Context(), refs, repo, repo.DefaultBranch, ""),
		CanWrite:          canWrite,
		CanManage:         canManage,
		ReadmeHTML:        string(readmeHTML),
		StarCount:         starCount,
		IsStarred:         isStarred,
		WatchLevel:        watchLevel,
		ForkCount:         repo.ForkCount,
		IsFork:            repo.IsFork,
		ForkOfPath:        forkOfPath,
		LatestRelease:     latestRelease,
		Topics:            topics,
		IsArchived:        repo.IsArchived,
		Importing:         importing,
		ImportedFrom:      importedFrom,
		Mirror:            h.mirrorBanner(r.Context(), repo, canWrite, canManage),
		ForkSync:          h.forkSyncStrip(r, refs, repo, viewerID, canWrite),
		Languages:         languages,
		TopContribs:       contribs[:min(len(contribs), 10)],
		ContribCount:      len(contribs),
		Releases:          releases[:min(len(releases), 5)],
		ReleaseCount:      len(releases),
		Packages:          packages[:min(len(packages), 3)],
		PackageCount:      len(packages),
		Heatmap:           heatmap,
		Entries:           repoEntries,
		LatestCommit:      repoLatestCommit,
		ReadmeName:        readmeName,
		Branches:          branches,
		Tags:              tags,
		BranchCount:       len(branches),
		TagCount:          len(tags),
		CommitCount:       commitCount,
		AllFiles:          allFiles,
		FilesTruncated:    filesTruncated,
	}))
}

func (h *Handler) PageRepoSettings(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	if !canManage {
		h.forbiddenSettings(w, r, claims.IsSuperadmin)
		return
	}

	webhooks, _ := h.Services.Webhook.ListByRepo(r.Context(), repo.ID)
	if webhooks == nil {
		webhooks = []model.Webhook{}
	}

	orgWebhooks := false
	if repo.OrgID != 0 {
		n, _ := h.Services.Webhook.CountByOrg(r.Context(), repo.OrgID)
		orgWebhooks = n > 0
	}

	collabs, _ := h.Services.Repo.ListCollaborators(r.Context(), repo.ID)
	if collabs == nil {
		collabs = []model.Permission{}
	}

	labels, _ := h.Services.Label.ListByRepo(r.Context(), owner, repoName)
	if labels == nil {
		labels = []model.Label{}
	}

	deployKeys, _ := h.Services.DeployKey.List(r.Context(), repo.ID)
	if deployKeys == nil {
		deployKeys = []model.DeployKey{}
	}

	branchProtections, _ := h.Services.BranchProtection.List(r.Context(), repo.ID)
	if branchProtections == nil {
		branchProtections = []*model.BranchProtection{}
	}

	tagProtections, err := h.Services.TagProtection.List(r.Context(), repo.ID)
	if err != nil {
		slog.Error("settings: load tag rules failed", "owner", owner, "repo", repoName, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	pushRules, err := h.Services.PushRule.Get(r.Context(), repo.ID)
	if err != nil {
		slog.Error("settings: load push rules failed", "owner", owner, "repo", repoName, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	private, err := h.Services.RefAccess.ListsByBranch(r.Context(), refs)
	if err != nil {
		slog.Error("settings: load private branches failed", "owner", owner, "repo", repoName, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	var branches []string
	if refs, err := h.Services.Code.ListRefs(r.Context(), refs, repo.DefaultBranch); err != nil {
		slog.Warn("settings: branch list unavailable; default branch falls back to free text", "owner", owner, "repo", repoName, "error", err)
	} else {
		for _, b := range refs.Branches {
			if _, hidden := private[b.Name]; !hidden || b.Name == repo.DefaultBranch {
				branches = append(branches, b.Name)
			}
		}
	}

	// DECISION(owner-only): only the repo owner or an org owner may transfer or delete, not admin collaborators. Remove
	// only if admin collaborators get those rights.
	isOwner := h.Services.Repo.IsOwner(r.Context(), repo, claims.UserID)
	var pendingTransfer *model.RepoTransfer
	if isOwner {
		pendingTransfer, _ = h.Services.Repo.PendingTransfer(r.Context(), repo.ID)
	}

	pullSettings, err := h.Services.Repo.PullSettings(r.Context(), repo.ID)
	if err != nil {
		slog.Error("settings: load pull settings failed", "owner", owner, "repo", repoName, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	contributions, err := h.contributionSettings(r.Context(), repo)
	if err != nil {
		slog.Error("settings: load contributions failed", "owner", owner, "repo", repoName, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	h.render(w, r, pages.RepoSettings(view.RepoSettingsData{
		BasePage:          h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "settings", canManage),
		Repo:              *repo,
		CodeNavigation:    h.Services.Symbol.Enabled(r.Context()),
		Owner:             owner,
		RepoName:          repoName,
		Webhooks:          webhooks,
		OrgWebhooks:       orgWebhooks,
		Collabs:           collabs,
		TeamGrants:        h.teamGrantsOf(r.Context(), repo),
		Labels:            labels,
		DeployKeys:        deployKeys,
		BranchProtections: branchProtections,
		TagProtections:    tagProtections,
		PushRules:         *pushRules,
		Branches:          branches,
		CanManage:         canManage,
		IsOwner:           isOwner,
		PendingTransfer:   pendingTransfer,
		Mirror:            h.mirrorSettings(r.Context(), repo),
		PushMirrors:       h.pushMirrorSettings(r.Context(), repo, canManage),
		SecretRules:       h.secretRuleSettings(r.Context(), repo, viewerOf(r)),
		Runners:           h.settingsRunners(r.Context(), repo),
		CI:                h.settingsCI(r.Context(), repo),
		CICaches:          h.settingsCICaches(r.Context(), repo),
		Confirm:           h.confirmFactors(r, claims.UserID),
		PullSettings:      pullSettings,
		Contributions:     contributions,
	}))
}

func (h *Handler) UpdateRepoGeneral(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		settingsError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "bad request")
		return
	}
	if err := h.Services.Repo.UpdateGeneral(r.Context(), repo.ID, claims.UserID,
		r.FormValue("description"), r.FormValue("website"), r.FormValue("default_branch")); err != nil {
		if errors.Is(err, service.ErrForbidden) {
			settingsError(w, r, http.StatusForbidden, "you do not have permission to change these settings")
			return
		}
		if errors.Is(err, service.ErrRepoArchived) || errors.Is(err, service.ErrRepoMirror) {
			settingsError(w, r, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, service.ErrInvalidDefaultBranch) || errors.Is(err, service.ErrDefaultPrivate) {
			if r.Header.Get("HX-Request") == "true" {
				renderFormError(w, repoGeneralFormError, err.Error())
				return
			}
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		slog.Error("settings: update general failed", "owner", owner, "repo", repoName, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to update settings")
		return
	}
	redirectToRepoSettings(w, r, owner, repoName)
}

const repoGeneralFormError = "#repo-general-form-error"

func (h *Handler) UpdateRepoFeatures(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		settingsError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "bad request")
		return
	}
	if err := h.Services.Repo.UpdateFeatureToggles(r.Context(), repo.ID, claims.UserID,
		model.FeatureSettings{
			Issues:         r.FormValue("allow_issues") == "on",
			Discussions:    r.FormValue("allow_discussions") == "on",
			Projects:       r.FormValue("allow_projects") == "on",
			Wiki:           r.FormValue("allow_wiki") == "on",
			CodeNavigation: r.FormValue("allow_code_navigation") == "on",
		}); err != nil {
		if errors.Is(err, service.ErrForbidden) {
			settingsError(w, r, http.StatusForbidden, "you do not have permission to change these settings")
			return
		}
		slog.Error("settings: update feature toggles failed", "owner", owner, "repo", repoName, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to update settings")
		return
	}
	redirectToRepoSettings(w, r, owner, repoName)
}

func (h *Handler) UpdateRepoPulls(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		settingsError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "bad request")
		return
	}
	settings := model.PullSettings{
		AllowFastForward:    r.FormValue("allow_fast_forward") == "on",
		AllowMergeCommit:    r.FormValue("allow_merge_commit") == "on",
		AllowSquashMerge:    r.FormValue("allow_squash_merge") == "on",
		AllowRebaseMerge:    r.FormValue("allow_rebase_merge") == "on",
		DeleteBranchOnMerge: r.FormValue("delete_branch_on_merge") == "on",
	}
	err := h.Services.Repo.UpdatePullSettings(r.Context(), repo.ID, claims.UserID, settings)
	if err == nil {
		if derr := h.Services.Pull.DisarmDisallowedAutoMerge(r.Context(), repo.ID, settings, claims.UserID, claims.Username); derr != nil {
			slog.Error("settings: disarm auto-merge failed", "owner", owner, "repo", repoName, "error", derr)
		}
	}
	switch {
	case errors.Is(err, service.ErrForbidden):
		settingsError(w, r, http.StatusForbidden, "you do not have permission to change these settings")
	case errors.Is(err, service.ErrNoMergeMethod):
		settingsError(w, r, http.StatusUnprocessableEntity, err.Error())
	case err != nil:
		slog.Error("settings: update pull settings failed", "owner", owner, "repo", repoName, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to update settings")
	default:
		redirectToRepoSettings(w, r, owner, repoName)
	}
}

func (h *Handler) UpdateRepoVisibility(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		settingsError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "bad request")
		return
	}
	private := r.FormValue("private") == "true"
	if !h.Services.Repo.CanManage(r.Context(), repo, claims.UserID) {
		settingsError(w, r, http.StatusForbidden, "you do not have permission to change these settings")
		return
	}
	if !confirmRepoName(w, r, repo.Name, visibilityFormError) {
		return
	}
	// DECISION(going-public): going public asks for an extra confirmation, because it gives the code to everyone, for
	// good. Remove only if a repository can no longer be made public.
	if repo.Private && !private {
		if !h.confirmGrant(w, r, claims.UserID, confirmationFrom(r), visibilityFormError) {
			return
		}
	}
	if err := h.Services.Repo.UpdateVisibility(r.Context(), repo.ID, claims.UserID, private); err != nil {
		if errors.Is(err, service.ErrForbidden) {
			settingsError(w, r, http.StatusForbidden, "you do not have permission to change these settings")
			return
		}
		slog.Error("settings: update visibility failed", "owner", owner, "repo", repoName, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to update settings")
		return
	}
	redirectToRepoSettings(w, r, owner, repoName)
}

// Reloads the page so that the repo nav shows the features just turned on or off.
func redirectToRepoSettings(w http.ResponseWriter, r *http.Request, owner, repoName string) {
	redirectAfterSave(w, r, "/"+owner+"/"+repoName+"/settings")
}

const visibilityFormError = "#visibility-form-error"

func (h *Handler) PageRefs(w http.ResponseWriter, r *http.Request) {
	h.pageRefs(w, r, false)
}

func (h *Handler) PageRefTags(w http.ResponseWriter, r *http.Request) {
	h.pageRefs(w, r, true)
}

func (h *Handler) pageRefs(w http.ResponseWriter, r *http.Request, showTags bool) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	// Tags shared the Branches page until they got their own tab, so old links carry their search as tq.
	if tq := r.URL.Query().Get("tq"); tq != "" && !showTags {
		http.Redirect(w, r, "/"+repo.OwnerName+"/"+repo.Name+"/refs/tags?"+url.Values{"q": {tq}}.Encode(), http.StatusFound)
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	userID := viewerOf(r)

	result, err := h.Services.Code.ListRefsPeeled(r.Context(), refs, repo.DefaultBranch)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	canWrite := userID != nil && !repo.ContentReadOnly() && h.Services.Repo.CanWrite(r.Context(), repo, *userID)
	canManage := userID != nil && h.Services.Repo.CanManage(r.Context(), repo, *userID)
	data := view.RefsData{
		BasePage:         h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Repo:             *repo,
		Owner:            owner,
		RepoName:         repoName,
		ShowTags:         showTags,
		NewBranchSources: result.Branches,
		NewBranchTags:    result.Tags,
		CanWrite:         canWrite,
	}
	if showTags {
		data.Tags = h.tagsFrag(r, repo, result.Tags, canWrite)
	} else if data.BranchList, err = h.branchList(r, refs, owner, repoName, repo, canWrite); err != nil {
		h.NotFound(w, r)
		return
	}
	h.render(w, r, pages.Refs(data))
}

func (h *Handler) PageTree(w http.ResponseWriter, r *http.Request) {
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

	ref, path := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
	// GetTree's Entries go unused: they are read again below with each one's last commit.
	result, treeErr := h.Services.Code.GetTree(r.Context(), refs, ref, path)

	// A file path fails GetTree. 302, not 301: a later push can make it a directory.
	if treeErr != nil && !errors.Is(treeErr, service.ErrEmptyRepo) && path != "" {
		if _, blobErr := h.Services.Code.GetBlob(r.Context(), refs, ref, path); blobErr == nil {
			http.Redirect(w, r, codeurl.Path(owner, repoName, "blob", ref, path), http.StatusFound)
			return
		}
	}

	if treeErr != nil {
		if errors.Is(treeErr, service.ErrEmptyRepo) {
			result = &service.TreeResult{Ref: ref, Path: path}
		} else {
			slog.Warn("tree: GetTree failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", treeErr)
			h.NotFound(w, r)
			return
		}
	}

	entries, err := h.Services.Code.ListEntriesWithLastCommit(r.Context(), refs, result.Ref, result.Path)
	if err != nil {
		if errors.Is(err, service.ErrEmptyRepo) {
			entries = nil
		} else {
			slog.Warn("tree: ListEntriesWithLastCommit failed", "owner", owner, "repo", repoName, "ref", result.Ref, "path", result.Path, "error", err)
			h.NotFound(w, r)
			return
		}
	}

	var latestCommit view.TreeLatestCommit
	if len(entries) > 0 {
		latestCommit = h.treeLatestCommit(r, refs, repo, result.Ref, result.Path, true)
	}

	canManage := userID != nil && h.Services.Repo.CanManage(r.Context(), repo, *userID)
	branches, tags := h.pickerRefs(r.Context(), refs, owner, repoName, repo.DefaultBranch)

	// A tag or SHA can't take a commit, so Add file falls back to the default branch there.
	addRef := repo.DefaultBranch
	for _, b := range branches {
		if b.Name == result.Ref {
			addRef = result.Ref
			break
		}
	}
	canAddFile := false
	if userID != nil && !repo.ContentReadOnly() {
		_, canAddFile = h.editBranch(r, repo, addRef, *userID)
	}
	cloneHTTP, cloneSSH := h.cloneURLs(r, owner, repoName)
	var allFiles []string
	filesTruncated := false
	if files, truncated, afErr := h.Services.Code.ListAllFiles(r.Context(), refs, result.Ref); afErr != nil {
		if !errors.Is(afErr, service.ErrEmptyRepo) {
			slog.Warn("tree: list all files failed", "owner", owner, "repo", repoName, "ref", result.Ref, "error", afErr)
		}
	} else {
		allFiles, filesTruncated = files, truncated
	}

	h.render(w, r, pages.Tree(view.TreeData{
		BasePage:          h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Repo:              *repo,
		Owner:             owner,
		RepoName:          repoName,
		Ref:               result.Ref,
		Path:              result.Path,
		Breadcrumbs:       result.Breadcrumbs,
		Symbols:           h.folderSymbols(r.Context(), refs, repo, result.Ref, result.Path),
		Entries:           entries,
		RefsURL:           "/" + owner + "/" + repoName + "/refs",
		Branches:          branches,
		Tags:              tags,
		CanManage:         canManage,
		Sidebar:           h.buildSidebarTree(r.Context(), refs, owner, repoName, ref, result.Path, openTreeFolders(r)),
		SidebarHidden:     treeHidden(r, false),
		ExpandAllURL:      expandAllURL(owner, repoName, ref, result.Path),
		LatestCommit:      latestCommit,
		CanAddFile:        canAddFile,
		AddRef:            addRef,
		CloneHTTP:         cloneHTTP,
		CloneSSH:          cloneSSH,
		CloneHidesPrivate: h.cloneHidesPrivate(r.Context(), refs, repo),
		AllFiles:          allFiles,
		FilesTruncated:    filesTruncated,
	}))
}

func (h *Handler) PageBlob(w http.ResponseWriter, r *http.Request) {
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

	ref, path := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
	result, err := h.Services.Code.GetBlob(r.Context(), refs, ref, path)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	var canWrite, canManage bool
	if userID != nil {
		canWrite = h.Services.Repo.CanWrite(r.Context(), repo, *userID)
		canManage = h.Services.Repo.CanManage(r.Context(), repo, *userID)
	}
	if !canWrite && userID != nil && result.IsBranch {
		_, canWrite = h.editBranch(r, repo, result.Ref, *userID)
	}
	canDelete := canWrite && !repo.ContentReadOnly() && result.IsBranch
	canEdit := canDelete && !result.IsBinary && !result.IsSymlink && result.Size <= maxEditFileBytes && result.EditableText &&
		result.LFS == nil
	var lfsOID string
	size := result.Size
	if result.LFS != nil {
		if n, ok := h.lfsObjectSize(r.Context(), repo, result.LFS.OID); ok {
			lfsOID, size = result.LFS.OID, n
		}
	}

	var latestCommit view.TreeLatestCommit
	last, lcErr := h.Services.Code.LastCommitForPath(r.Context(), refs, result.Ref, result.Path)
	if lcErr != nil {
		slog.Warn("blob: LastCommitForPath failed", "owner", owner, "repo", repoName, "ref", result.Ref, "path", result.Path, "error", lcErr)
	}
	if lcErr == nil && last != nil {
		full := last.Hash.String()
		short := full
		if len(short) > 7 {
			short = short[:7]
		}
		latestCommit = view.TreeLatestCommit{
			SHA:       short,
			Message:   service.FirstLine(last.Message),
			Author:    last.Author.Name,
			AuthorURL: "/" + last.Author.Name,
			CommitURL: "/" + owner + "/" + repoName + "/commit/" + full,
			Timestamp: last.Author.When,
		}
	}

	var markdownHTML string
	if isMarkdownPath(result.Path) && !result.IsBinary && result.LFS == nil {
		base := "/" + owner + "/" + repoName
		markdownHTML = markdown.RenderRepoFile(r.Context(), blobText(result.Lines), markdown.RepoLinks{
			Blob: base + "/blob/" + result.Ref,
			Raw:  base + "/raw/" + result.Ref,
			Dir:  pathpkg.Dir("/" + result.Path),
		})
	}

	isSVG := strings.EqualFold(pathpkg.Ext(result.Path), ".svg")
	isImage := isImagePath(result.Path) && !result.IsSymlink && size <= maxRawBlobBytes &&
		(result.IsBinary || lfsOID != "" || (isSVG && result.LFS == nil))

	branches, tags := h.pickerRefs(r.Context(), refs, owner, repoName, repo.DefaultBranch)
	symbolSource := h.fileSymbols(r.Context(), repo, result.Commit, result.Ref, result.Path, components.SymbolsOnBlob)
	var outline components.OutlineSource
	if !result.IsBinary && !result.IsSymlink && result.LFS == nil {
		outline = fileOutline(r, symbolSource, repo, result.Commit, markdownHTML)
	}
	base := h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage)
	base.Wide = cookieOn(r, wideCookie)
	h.render(w, r, pages.Blob(view.BlobData{
		BasePage:      base,
		Repo:          *repo,
		Owner:         owner,
		RepoName:      repoName,
		Ref:           result.Ref,
		Path:          result.Path,
		Breadcrumbs:   result.Breadcrumbs,
		Branches:      branches,
		Tags:          tags,
		Lines:         result.Lines,
		IsBinary:      result.IsBinary,
		IsImage:       isImage,
		Size:          size,
		LFSOID:        lfsOID,
		BlameURL:      result.BlameURL,
		RawURL:        codeurl.Path(owner, repoName, "raw", result.Ref, result.Path),
		EditURL:       codeurl.Path(owner, repoName, "edit", result.Ref, result.Path),
		DeleteURL:     codeurl.Path(owner, repoName, "delete", result.Ref, result.Path),
		BlobSHA:       result.SHA,
		CanEdit:       canEdit,
		CanDelete:     canDelete,
		CanManage:     canManage,
		Sidebar:       h.buildSidebarTree(r.Context(), refs, owner, repoName, ref, result.Path, openTreeFolders(r)),
		SidebarHidden: treeHidden(r, false),
		ExpandAllURL:  expandAllURL(owner, repoName, ref, result.Path),
		LatestCommit:  latestCommit,
		MarkdownHTML:  markdownHTML,
		Plain:         r.URL.Query().Get("plain") == "1",
		Symbols:       symbolSource,
		Outline:       outline,
	}))
}

func isMarkdownPath(p string) bool {
	switch strings.ToLower(pathpkg.Ext(p)) {
	case ".md", ".markdown", ".mdown", ".mkd":
		return true
	}
	return false
}

func blobText(lines []service.CodeLine) string {
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

func (h *Handler) PageCommitsRedirect(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	http.Redirect(w, r, codeurl.Path(owner, repoName, "commits", repo.DefaultBranch, ""), http.StatusFound)
}

func (h *Handler) PageCommits(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	userID := viewerOf(r)

	ref, filePath := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
	base := codeurl.Path(owner, repoName, "commits", ref, filePath)
	if redirectHistoryForm(w, r, base) {
		return
	}
	q := commitquery.Parse(r.URL.Query().Get("q"))

	var log *service.CommitLog
	var truncated bool
	var scanned int
	var err error
	if q.IsZero() {
		log, err = h.Services.Code.GetCommits(r.Context(), refs, ref, page, commitsPageSize)
	} else {
		var filtered *service.FilteredCommitLog
		if filtered, err = h.Services.Code.FilterCommits(r.Context(), refs, ref, q, page, commitsPageSize); err == nil {
			log, truncated, scanned = &filtered.CommitLog, filtered.Truncated, filtered.Scanned
		}
	}
	if err != nil {
		switch {
		case errors.Is(err, service.ErrEmptyRepo):
			log = &service.CommitLog{Ref: ref, Page: page}
		case errors.Is(err, service.ErrRefNotFound):
			h.NotFound(w, r)
			return
		default:
			slog.Error("PageCommits: reading the log failed",
				"owner", owner, "repo", repoName, "ref", ref, "page", page, "error", err)
			h.ServerError(w, r)
			return
		}
	}

	canManage := userID != nil && h.Services.Repo.CanManage(r.Context(), repo, *userID)

	shas := make([]string, len(log.Commits))
	for i, c := range log.Commits {
		shas[i] = c.FullHash
	}

	data := view.CommitsData{
		BasePage:  h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Repo:      *repo,
		Owner:     owner,
		RepoName:  repoName,
		Log:       log,
		RefsURL:   "/" + owner + "/" + repoName + "/refs",
		CI:        h.ciBadges(r.Context(), refs, repo, shas),
		Filter:    historyFilterData(base, q, log, truncated),
		Truncated: truncated,
		Scanned:   scanned,
	}
	if log.PrevPage > 0 {
		data.PrevURL = historyURL(base, q, log.PrevPage)
	}
	if log.HasMore {
		data.NextURL = historyURL(base, q, log.NextPage)
	}
	h.render(w, r, pages.Commits(data))
}

func (h *Handler) PageCommit(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	sha := chi.URLParam(r, "sha")

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	userID := viewerOf(r)

	r, free := holdDiffSlot(r)
	defer free()
	commit, err := h.Services.Code.GetVerifiedCommit(r.Context(), refs, sha)
	if err != nil {
		h.NotFound(w, r)
		return
	}
	h.Services.Code.HighlightDiffs(r.Context(), refs, commit.Files)

	statuses, _ := h.Services.CommitStatus.List(r.Context(), refs, sha)
	if statuses == nil {
		statuses = []model.CommitStatus{}
	}

	canManage := userID != nil && h.Services.Repo.CanManage(r.Context(), repo, *userID)

	usernames := h.commitAuthorUsernames(r.Context(), commit.AuthorEmail)
	authorUsername := usernames[commit.AuthorEmail]

	h.render(w, h.withAvatars(r, slices.Collect(maps.Values(usernames))...), pages.Commit(view.CommitData{
		BasePage:       h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Repo:           *repo,
		Owner:          owner,
		RepoName:       repoName,
		Commit:         commit,
		AuthorUsername: authorUsername,
		Statuses:       statuses,
		Symbols:        h.diffSymbols(r.Context(), repo, 0),
		CanApply: len(commit.ParentHashes) > 0 && !repo.ContentReadOnly() &&
			userID != nil && h.Services.Repo.CanWrite(r.Context(), repo, *userID),
	}))
}

func (h *Handler) PageBlame(w http.ResponseWriter, r *http.Request) {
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

	ref, path := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
	result, err := h.Services.Code.GetBlame(r.Context(), refs, ref, path)
	if err != nil {
		h.NotFound(w, r)
		return
	}

	authors := make(map[string]struct{}, len(result.Lines))
	var emails []string
	for _, l := range result.Lines {
		if _, seen := authors[l.Author]; !seen {
			emails = append(emails, l.Author)
		}
		authors[l.Author] = struct{}{}
	}
	usernames := h.commitAuthorUsernames(r.Context(), emails...)

	var canManage bool
	if userID != nil {
		canManage = h.Services.Repo.CanManage(r.Context(), repo, *userID)
	}

	branches, tags := h.pickerRefs(r.Context(), refs, owner, repoName, repo.DefaultBranch)
	h.render(w, h.withAvatars(r, slices.Collect(maps.Values(usernames))...), pages.Blame(view.BlameData{
		BasePage:     h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Repo:         *repo,
		Owner:        owner,
		RepoName:     repoName,
		Ref:          result.Ref,
		Path:         result.Path,
		Breadcrumbs:  result.Breadcrumbs,
		Branches:     branches,
		Tags:         tags,
		Lines:        result.Lines,
		Usernames:    usernames,
		BlobURL:      result.BlobURL,
		Contributors: len(authors),
		CanManage:    canManage,
		Symbols:      h.fileSymbols(r.Context(), repo, result.Commit, result.Ref, result.Path, components.SymbolsOnBlame),
	}))
}

func (h *Handler) commitAuthorUsernames(ctx context.Context, emails ...string) map[string]string {
	usernames, err := h.Services.User.ResolveCommitAuthors(ctx, emails)
	if err != nil {
		slog.Warn("resolve commit authors failed", "error", err)
		return nil
	}
	return usernames
}

// A ref like feature/x spans both params of a "{ref}/*" route.
func routeRefPath(r *http.Request) string {
	refPath := chi.URLParam(r, "ref")
	if rest := chi.URLParam(r, "*"); rest != "" {
		refPath += "/" + rest
	}
	return unescapeRouted(r, refPath)
}

// chi routes on RawPath when it's set, so only then are its params still escaped.
func unescapeRouted(r *http.Request, param string) string {
	if r.URL.RawPath == "" {
		return param
	}
	if decoded, err := url.PathUnescape(param); err == nil {
		return decoded
	}
	return param
}

func (h *Handler) pickerRefs(ctx context.Context, refs service.RefView, owner, repoName, defaultBranch string) ([]service.BranchInfo, []service.TagInfo) {
	listed, err := h.Services.Code.ListRefs(ctx, refs, defaultBranch)
	if err != nil {
		slog.Warn("list refs failed", "owner", owner, "repo", repoName, "error", err)
		return nil, nil
	}
	return listed.Branches, listed.Tags
}

func (h *Handler) PageNewRepo(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	ctx := r.Context()
	orgs, err := h.Services.Org.ListOwnedByUser(ctx, claims.UserID)
	if err != nil {
		slog.Error("list owned orgs", "error", err)
		orgs = []model.Organization{}
	}
	q := r.URL.Query()
	initReadme := q.Get("init_readme") == "1" || q.Get("init_readme") == "true"

	// DECISION(owner-param): ?owner= is honored only when it matches the viewer or an org they own, so a crafted link
	// can't trick users into creating a repo under the wrong namespace. Remove only together with ?owner=.
	var defaultOwner string
	var ownerOrg *model.Organization
	if reqOwner := q.Get("owner"); reqOwner != "" {
		if reqOwner == claims.Username {
			defaultOwner = reqOwner
		} else {
			for i, o := range orgs {
				if o.Name == reqOwner {
					defaultOwner = reqOwner
					ownerOrg = &orgs[i]
					break
				}
			}
		}
	}

	var defaultPrivate bool
	switch q.Get("visibility") {
	case "private":
		defaultPrivate = true
	case "public":
	default:
		defaultPrivate = ownerOrg != nil && ownerOrg.DefaultRepoVisibility != "public"
	}

	h.render(w, r, pages.RepoNew(view.RepoNewData{
		BasePage:           withAccountSubnav(basePage(r, h.Services), "repositories", h.accountCounts(ctx, claims.UserID)),
		OwnedOrgs:          orgs,
		GitignoreTemplates: h.Services.Repo.ListGitignoreTemplates(),
		LicenseTemplates:   h.Services.Repo.ListLicenseTemplates(),
		DefaultName:        q.Get("name"),
		DefaultPrivate:     defaultPrivate,
		DefaultInitReadme:  initReadme,
		DefaultOwner:       defaultOwner,
	}))
}

// Returns ref's commit at the root, else the last commit touching dir. Taking the newest entry instead picks arbitrarily
// among commits made in the same second.
func (h *Handler) treeLatestCommit(r *http.Request, refs service.RefView, repo *model.Repository, ref, dir string, withStatus bool) view.TreeLatestCommit {
	owner, repoName := repo.OwnerName, repo.Name
	c, err := h.Services.Code.LastCommitForPath(r.Context(), refs, ref, dir)
	if err != nil || c == nil {
		if err != nil && !errors.Is(err, service.ErrEmptyRepo) {
			slog.Warn("tree: LastCommitForPath failed", "owner", owner, "repo", repoName, "ref", ref, "path", dir, "error", err)
		}
		return view.TreeLatestCommit{}
	}
	full := c.Hash.String()
	lc := view.TreeLatestCommit{
		SHA:       full[:7],
		Message:   service.FirstLine(c.Message),
		Author:    c.Author.Name,
		AuthorURL: "/" + c.Author.Name,
		CommitURL: "/" + owner + "/" + repoName + "/commit/" + full,
		Timestamp: c.Author.When,
	}
	if withStatus {
		// Outside the entries cache so a key added later takes effect on the next view.
		lc.Signature = h.Services.Code.SignatureForCommit(r.Context(), refs, full)
		lc.CI = h.ciBadge(r.Context(), refs, repo, full)
	}
	return lc
}
