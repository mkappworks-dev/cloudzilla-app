package handler

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// The card clamps the visible lines; this only bounds how much text each card sends.
const releaseExcerptRunes = 300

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

	rawReleases, err := h.Services.Release.ListByRepo(r.Context(), owner, repoName)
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

	// Not canWrite: that is false on a read-only repo, whose writers can still download a draft's assets.
	seesDrafts := h.viewerCanWrite(r, repo)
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

	releaseViews := make([]view.ReleaseView, len(rawReleases))
	for i, rel := range rawReleases {
		rv := view.ReleaseView{Release: rel, Excerpt: markdown.ExcerptLines(rel.Body, releaseExcerptRunes)}
		if latest != nil && rel.ID == latest.ID {
			rv.IsLatest = true
		}
		if !rel.IsDraft || seesDrafts {
			rv.Assets = releaseAssetsWithURLs(owner, repoName, rel.TagName, assets[rel.ID])
		}
		releaseViews[i] = rv
	}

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
	if refs, refsErr := h.Services.Code.ListRefs(owner, repoName, repo.DefaultBranch); refsErr != nil {
		slog.Warn("release new: list refs failed", "owner", owner, "repo", repoName, "error", refsErr)
	} else {
		branches = refs.Branches
	}

	h.render(w, r, pages.ReleaseNew(view.ReleaseNewData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "releases", canManage),
		Repo:     *repo,
		Owner:    owner,
		RepoName: repoName,
		Branches: branches,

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
	if err != nil {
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
	if commit, _, rErr := h.Services.Code.ResolveRef(owner, repoName, release.TagName); rErr == nil && commit != nil {
		commitSHA = commit.Hash.String()
	} else if rErr != nil {
		slog.Warn("release: resolve tag failed", "owner", owner, "repo", repoName, "tag", release.TagName, "error", rErr)
	}

	var assets []model.ReleaseAsset
	if !release.IsDraft || canWrite {
		list, aErr := h.Services.ReleaseAsset.ListByRelease(r.Context(), release.ID)
		if aErr != nil {
			slog.Error("release: list assets failed", "release_id", release.ID, "error", aErr)
			h.ServerError(w, r)
			return
		}
		assets = releaseAssetsWithURLs(owner, repoName, release.TagName, list)
	}

	h.render(w, h.withAvatars(r, authorName), pages.ReleaseDetail(view.ReleaseDetailData{
		BasePage:   h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "releases", canManage),
		Repo:       *repo,
		Owner:      owner,
		RepoName:   repoName,
		Release:    *release,
		BodyHTML:   markdown.RenderCtx(r.Context(), release.Body),
		CanWrite:   canWrite,
		AuthorName: authorName,
		IsLatest:   isLatest,
		CommitSHA:  commitSHA,
		Assets:     assets,

		MaxAssetBytes: h.Cfg.Release.MaxAssetBytes,
		MaxAssets:     h.Cfg.Release.MaxAssets,
	}))
}
