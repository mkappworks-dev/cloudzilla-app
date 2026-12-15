package handler

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// A release body past either limit is cut off on the list, which then links to the full notes.
const (
	releaseListLines = 12
	releaseListBytes = 1200
)

// leadingWhatsChanged matches the "What's changed" heading generated release notes open with.
var leadingWhatsChanged = regexp.MustCompile(`(?i)\A\s*#{1,6}[ \t]*what(?:'|’)?s changed:?[ \t]*\r?\n+`)

// releaseListBody drops that heading on the list, where each card's own title already says what the notes are.
func releaseListBody(body string) string {
	return leadingWhatsChanged.ReplaceAllString(body, "")
}

func (h *Handler) PageReleases(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}

	canWrite := false
	canManage := false
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		canWrite = !repo.ContentReadOnly() && h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
		canManage = h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	}

	// Not canWrite: that is false on a read-only repo, whose writers still see drafts.
	rawReleases, err := h.Services.Release.ListByRepo(r.Context(), owner, repoName, h.viewerCanWrite(r, repo))
	if err != nil {
		slog.Error("releases: list failed", "owner", owner, "repo", repoName, "error", err)
		h.ServerError(w, r)
		return
	}
	if rawReleases == nil {
		rawReleases = []model.Release{}
	}

	latest, latestErr := h.Services.Release.GetLatest(r.Context(), owner, repoName)
	if latestErr != nil && !errors.Is(latestErr, sql.ErrNoRows) {
		slog.Warn("releases: latest lookup failed", "owner", owner, "repo", repoName, "error", latestErr)
	}

	ids := make([]int64, len(rawReleases))
	for i, rel := range rawReleases {
		ids[i] = rel.ID
	}
	assets, err := h.Services.ReleaseAsset.ListByReleases(r.Context(), ids)
	if err != nil {
		slog.Error("releases: list assets failed", "owner", owner, "repo", repoName, "error", err)
		h.ServerError(w, r)
		return
	}

	authors := map[int64]string{}
	releaseViews := make([]view.ReleaseView, len(rawReleases))
	for i, rel := range rawReleases {
		name, seen := authors[rel.AuthorID]
		if !seen {
			if u, uErr := h.Services.User.GetByID(r.Context(), rel.AuthorID); uErr == nil {
				name = u.Username
			}
			authors[rel.AuthorID] = name
		}
		rv := view.ReleaseView{
			Release:    rel,
			AuthorName: name,
			BodyHTML:   h.renderMentionsHTML(r, markdown.RenderCtx(r.Context(), releaseListBody(rel.Body))),
			Long:       strings.Count(rel.Body, "\n") >= releaseListLines || len(rel.Body) > releaseListBytes,
		}
		if latest != nil && rel.ID == latest.ID {
			rv.IsLatest = true
		}
		rv.Assets = releaseAssetsWithURLs(owner, repoName, rel.TagName, assets[rel.ID])
		for _, a := range rv.Assets {
			rv.TotalDownloads += a.DownloadCount
		}
		releaseViews[i] = rv
	}

	view.ExpandRecentReleases(releaseViews)

	h.render(w, r, pages.Releases(view.ReleasesData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "releases", canManage),
		Repo:     *repo,
		Owner:    owner,
		RepoName: repoName,
		Releases: releaseViews,
		CanWrite: canWrite,
	}))
}

func (h *Handler) PageReleaseLatest(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	if _, ok := h.readableRepoPage(w, r, owner, repoName); !ok {
		return
	}
	latest, err := h.Services.Release.GetLatest(r.Context(), owner, repoName)
	if errors.Is(err, sql.ErrNoRows) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("releases: latest lookup failed", "owner", owner, "repo", repoName, "error", err)
		h.ServerError(w, r)
		return
	}
	http.Redirect(w, r, "/"+owner+"/"+repoName+"/releases/tag/"+url.PathEscape(latest.TagName), http.StatusFound)
}

func (h *Handler) PageReleaseNew(w http.ResponseWriter, r *http.Request) {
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
	if !h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := service.CheckContentWritable(repo); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)

	var branches []service.BranchInfo
	var tags []string
	if refs, refsErr := h.Services.Code.ListRefs(r.Context(), owner, repoName, repo.DefaultBranch); refsErr != nil {
		slog.Warn("release new: list refs failed", "owner", owner, "repo", repoName, "error", refsErr)
	} else {
		branches = refs.Branches
		for _, t := range refs.Tags {
			tags = append(tags, t.Name)
		}
	}

	h.render(w, r, pages.ReleaseNew(view.ReleaseNewData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "releases", canManage),
		Repo:     *repo,
		Owner:    owner,
		RepoName: repoName,
		Branches: branches,
		Tags:     tags,

		MaxAssetBytes: h.Cfg.Release.MaxAssetBytes,
		MaxAssets:     h.Cfg.Release.MaxAssets,
	}))
}

func (h *Handler) PageReleaseDetail(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	tagName := unescapeRouted(r, chi.URLParam(r, "tagName"))

	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}

	canWrite := false
	canManage := false
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		canWrite = h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
		canManage = h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	}

	release, err := h.Services.Release.GetByTag(r.Context(), owner, repoName, tagName)
	if err != nil || h.hiddenDraft(r, repo, release) {
		http.Error(w, "release not found", http.StatusNotFound)
		return
	}

	authorName := ""
	if u, uErr := h.Services.User.GetByID(r.Context(), release.AuthorID); uErr == nil {
		authorName = u.Username
	} else {
		slog.Warn("release: author lookup failed", "author_id", release.AuthorID, "release_id", release.ID, "error", uErr)
	}

	isLatest := false
	if latest, lErr := h.Services.Release.GetLatest(r.Context(), owner, repoName); lErr == nil && latest != nil {
		isLatest = latest.ID == release.ID
	}

	var commitSHA string
	if commit, _, rErr := h.Services.Code.ResolveRef(r.Context(), owner, repoName, release.TagName); rErr == nil && commit != nil {
		commitSHA = commit.Hash.String()
	} else if rErr != nil {
		slog.Warn("release: resolve tag failed", "owner", owner, "repo", repoName, "tag", release.TagName, "error", rErr)
	}

	list, err := h.Services.ReleaseAsset.ListByRelease(r.Context(), release.ID)
	if err != nil {
		slog.Error("release: list assets failed", "release_id", release.ID, "error", err)
		h.ServerError(w, r)
		return
	}

	h.render(w, h.withAvatars(r, authorName), pages.ReleaseDetail(view.ReleaseDetailData{
		BasePage:   h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "releases", canManage),
		Repo:       *repo,
		Owner:      owner,
		RepoName:   repoName,
		Release:    *release,
		BodyHTML:   h.renderMentionsHTML(r, markdown.RenderCtx(r.Context(), release.Body)),
		CanWrite:   canWrite,
		AuthorName: authorName,
		IsLatest:   isLatest,
		CommitSHA:  commitSHA,
		Assets:     releaseAssetsWithURLs(owner, repoName, release.TagName, list),

		MaxAssetBytes: h.Cfg.Release.MaxAssetBytes,
		MaxAssets:     h.Cfg.Release.MaxAssets,
	}))
}
