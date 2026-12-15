package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func (h *Handler) releaseStatus(ctx context.Context, owner, repoName string, release model.Release) string {
	if !release.IsDraft && !release.IsPrerelease {
		if latest, err := h.Services.Release.GetLatest(ctx, owner, repoName); err == nil && latest != nil && latest.ID == release.ID {
			return "latest"
		}
	}
	switch {
	case release.IsPrerelease:
		return "prerelease"
	case release.IsDraft:
		return "draft"
	}
	return ""
}

func (h *Handler) releaseWriteContext(w http.ResponseWriter, r *http.Request) (owner, repoName string, release *model.Release, canWrite bool, ok bool) {
	owner = chi.URLParam(r, "owner")
	repoName = chi.URLParam(r, "repo")
	claims, found := middleware.ClaimsFromContext(r.Context())
	if !found {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if _, found = h.writableRepoJSON(w, r, owner, repoName, claims.UserID); !found {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid release id")
		return
	}
	release, err = h.Services.Release.GetByID(r.Context(), owner, repoName, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "release not found")
		return
	}
	return owner, repoName, release, true, true
}

func (h *Handler) ReleaseTitleSection(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid release id")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	canWrite := false
	if claims, found := middleware.ClaimsFromContext(r.Context()); found {
		canWrite = h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
	}
	release, err := h.Services.Release.GetByID(r.Context(), owner, repoName, id)
	if err != nil || h.hiddenDraft(r, repo, release) {
		writeError(w, http.StatusNotFound, "release not found")
		return
	}
	status := h.releaseStatus(r.Context(), owner, repoName, *release)
	editing := r.URL.Query().Get("mode") == "edit"
	h.render(w, r, fragments.ReleaseTitleSection(owner, repoName, release.ID, release.Name, release.TagName, status, canWrite, editing, false))
}

func (h *Handler) EditReleaseTitle(w http.ResponseWriter, r *http.Request) {
	owner, repoName, release, canWrite, ok := h.releaseWriteContext(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	updated, err := h.Services.Release.EditName(r.Context(), owner, repoName, release.ID, r.FormValue("name"))
	if err != nil {
		slog.Error("edit release title failed", "owner", owner, "repo", repoName, "id", release.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	status := h.releaseStatus(r.Context(), owner, repoName, *updated)
	h.render(w, r, fragments.ReleaseTitleSection(owner, repoName, updated.ID, updated.Name, updated.TagName, status, canWrite, false, false))
}

func (h *Handler) ReleaseBodySection(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid release id")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	canWrite := false
	if claims, found := middleware.ClaimsFromContext(r.Context()); found {
		canWrite = h.Services.Repo.CanWrite(r.Context(), repo, claims.UserID)
	}
	release, err := h.Services.Release.GetByID(r.Context(), owner, repoName, id)
	if err != nil || h.hiddenDraft(r, repo, release) {
		writeError(w, http.StatusNotFound, "release not found")
		return
	}
	h.render(w, r, fragments.ReleaseBodyCard(view.ReleaseBodyCardData{
		Owner:     owner,
		RepoName:  repoName,
		ReleaseID: release.ID,
		Body:      release.Body,
		BodyHTML:  h.renderMentionsHTML(r, markdown.RenderCtx(r.Context(), release.Body)),
		CanWrite:  canWrite,
		Editing:   r.URL.Query().Get("mode") == "edit",
	}))
}

func (h *Handler) PublishRelease(w http.ResponseWriter, r *http.Request) {
	owner, repoName, release, _, ok := h.releaseWriteContext(w, r)
	if !ok {
		return
	}
	claims, _ := middleware.ClaimsFromContext(r.Context())
	updated, err := h.Services.Release.Publish(r.Context(), owner, repoName, release.ID)
	if err != nil {
		if errors.Is(err, service.ErrReleaseAlreadyPublished) {
			msg := "This release is already published."
			if r.Header.Get("HX-Request") == "true" {
				toast(w, "error", msg)
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			writeError(w, http.StatusUnprocessableEntity, msg)
			return
		}
		slog.Error("publish release failed", "owner", owner, "repo", repoName, "id", release.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	repoID := updated.RepoID
	releaseSideEffects(h, "publish release", owner, repoName, updated.ID, func() {
		h.Services.Webhook.Dispatch(updated.RepoID, "release", h.Services.Webhook.ReleasePayload("published", owner, repoName, *updated))
	})
	releaseSideEffects(h, "publish release event", owner, repoName, updated.ID, func() {
		h.Services.Event.Record(context.Background(), claims.UserID, claims.Username, &repoID, repoName, owner, model.EventReleasePublished, map[string]any{"tag": updated.TagName, "name": updated.Name})
	})

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

// releaseSideEffects fires fn in a goroutine wrapped in panic recovery. The
// outcome of the side-effect must never propagate to the request response, but
// a panic in a hot release goroutine would crash the whole server — so we log
// and contain it instead.
func releaseSideEffects(h *Handler, label, owner, repoName string, releaseID int64, fn func()) {
	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("release side-effect panic",
					"label", label, "owner", owner, "repo", repoName, "release_id", releaseID, "panic", rec)
			}
		}()
		fn()
	}()
}

func (h *Handler) EditReleasePrerelease(w http.ResponseWriter, r *http.Request) {
	owner, repoName, release, _, ok := h.releaseWriteContext(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	isPrerelease := r.FormValue("is_prerelease") == "true"
	if _, err := h.Services.Release.EditPrerelease(r.Context(), owner, repoName, release.ID, isPrerelease); err != nil {
		slog.Error("edit release prerelease failed", "owner", owner, "repo", repoName, "id", release.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) EditReleaseBody(w http.ResponseWriter, r *http.Request) {
	owner, repoName, release, canWrite, ok := h.releaseWriteContext(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	renamed := r.Form.Has("name")
	if renamed {
		if _, err := h.Services.Release.EditName(r.Context(), owner, repoName, release.ID, r.FormValue("name")); err != nil {
			slog.Error("edit release title failed", "owner", owner, "repo", repoName, "id", release.ID, "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
	}
	updated, err := h.Services.Release.EditBody(r.Context(), owner, repoName, release.ID, r.FormValue("body"))
	if err != nil {
		slog.Error("edit release body failed", "owner", owner, "repo", repoName, "id", release.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	card := fragments.ReleaseBodyCard(view.ReleaseBodyCardData{
		Owner:     owner,
		RepoName:  repoName,
		ReleaseID: updated.ID,
		Body:      updated.Body,
		BodyHTML:  h.renderMentionsHTML(r, markdown.RenderCtx(r.Context(), updated.Body)),
		CanWrite:  true,
		Editing:   false,
	})
	if !renamed {
		h.render(w, r, card)
		return
	}
	status := h.releaseStatus(r.Context(), owner, repoName, *updated)
	h.render(w, r, templ.Join(card, fragments.ReleaseTitleSection(owner, repoName, updated.ID, updated.Name, updated.TagName, status, canWrite, false, true)))
}

func (h *Handler) ListReleases(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}

	releases, err := h.Services.Release.ListByRepo(r.Context(), owner, repoName, h.viewerCanWrite(r, repo))
	if err != nil {
		writeError(w, http.StatusNotFound, "repo not found")
		return
	}
	out, err := h.releasesWithAssets(r, repo, releases)
	if err != nil {
		slog.Error("list release assets failed", "owner", owner, "repo", repoName, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// releaseJSON is a release with its assets, as the read endpoints return it.
type releaseJSON struct {
	model.Release
	Assets []model.ReleaseAsset `json:"assets"`
}

// releasesWithAssets attaches assets in one query. The caller has already dropped hidden drafts.
func (h *Handler) releasesWithAssets(r *http.Request, repo *model.Repository, releases []model.Release) ([]releaseJSON, error) {
	ids := make([]int64, len(releases))
	for i, rel := range releases {
		ids[i] = rel.ID
	}
	byRelease, err := h.Services.ReleaseAsset.ListByReleases(r.Context(), ids)
	if err != nil {
		return nil, err
	}
	out := make([]releaseJSON, len(releases))
	for i, rel := range releases {
		out[i] = releaseJSON{Release: rel, Assets: releaseAssetsWithURLs(repo.OwnerName, repo.Name, rel.TagName, byRelease[rel.ID])}
	}
	return out, nil
}

func (h *Handler) writeReleaseJSON(w http.ResponseWriter, r *http.Request, repo *model.Repository, release *model.Release) {
	out, err := h.releasesWithAssets(r, repo, []model.Release{*release})
	if err != nil {
		slog.Error("list release assets failed", "release_id", release.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	writeJSON(w, http.StatusOK, out[0])
}

func (h *Handler) GetRelease(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid release id")
		return
	}

	release, err := h.Services.Release.GetByID(r.Context(), owner, repoName, id)
	if err != nil || h.hiddenDraft(r, repo, release) {
		writeError(w, http.StatusNotFound, "release not found")
		return
	}
	h.writeReleaseJSON(w, r, repo, release)
}

func (h *Handler) GetLatestRelease(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}

	release, err := h.Services.Release.GetLatest(r.Context(), owner, repoName)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "no release found")
		return
	}
	if err != nil {
		slog.Error("latest release lookup failed", "owner", owner, "repo", repoName, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	h.writeReleaseJSON(w, r, repo, release)
}

type createReleaseRequest struct {
	TagName      string `json:"tag_name"`
	Target       string `json:"target"`
	Name         string `json:"name"`
	Body         string `json:"body"`
	IsPrerelease bool   `json:"is_prerelease"`
	IsDraft      bool   `json:"is_draft"`
}

func (h *Handler) CreateRelease(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	if _, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID); !ok {
		return
	}

	var tagName, target, name, body string
	var isPrerelease, isDraft bool

	if r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		tagName = r.FormValue("tag_name")
		target = r.FormValue("target")
		name = r.FormValue("name")
		body = r.FormValue("body")
		isPrerelease = r.FormValue("is_prerelease") == "true"
		isDraft = r.FormValue("is_draft") == "true"
	} else {
		var req createReleaseRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		tagName, target, name, body = req.TagName, req.Target, req.Name, req.Body
		isPrerelease, isDraft = req.IsPrerelease, req.IsDraft
	}

	release, err := h.Services.Release.Create(r.Context(), owner, repoName, tagName, target, name, body, isPrerelease, isDraft, claims.UserID)
	if err != nil {
		msg := releaseCreateErrorMessage(err, tagName)
		if msg != "" && r.Header.Get("HX-Request") != "true" {
			writeFieldError(w, http.StatusUnprocessableEntity, "tag_name", msg)
			return
		}
		if msg == "" {
			slog.Error("create release failed", "owner", owner, "repo", repoName, "tag", tagName, "error", err)
			if r.Header.Get("HX-Request") == "true" {
				toast(w, "error", "Could not create release.")
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			writeError(w, http.StatusInternalServerError, "could not create release")
			return
		}
		if r.Header.Get("HX-Request") == "true" {
			toast(w, "error", msg)
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		writeError(w, http.StatusUnprocessableEntity, msg)
		return
	}

	// Skip the "published" webhook + audit event when the release is created as
	// a draft; PublishRelease fires them at the moment the draft is promoted.
	// Otherwise consumers would see two `published` events per release.
	if !release.IsDraft {
		repoID := release.RepoID
		releaseSideEffects(h, "create release", owner, repoName, release.ID, func() {
			h.Services.Webhook.Dispatch(release.RepoID, "release", h.Services.Webhook.ReleasePayload("published", owner, repoName, *release))
		})
		releaseSideEffects(h, "create release event", owner, repoName, release.ID, func() {
			h.Services.Event.Record(context.Background(), claims.UserID, claims.Username, &repoID, repoName, owner, model.EventReleasePublished, map[string]any{"tag": release.TagName, "name": release.Name})
		})
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/"+owner+"/"+repoName+"/releases")
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusCreated, release)
}

// releaseCreateErrorMessage maps known service-level errors to a user-safe
// string. Returns "" when err is not a known sentinel; callers should log the
// raw error server-side and emit a generic 500 instead of leaking err.Error()
// (which can contain CZ_GIT_REPOS_ROOT path fragments via go-git wraps).
func releaseCreateErrorMessage(err error, tagName string) string {
	switch {
	case errors.Is(err, service.ErrReleaseTagInUse):
		return "A release for tag " + tagName + " already exists."
	case errors.Is(err, service.ErrInvalidTagName):
		return "Tag name must use letters, digits, '.', '_', '/', or '-' (max 255 chars), and can't end in '.' or '.lock' or start a part with '.'."
	}
	return ""
}

type updateReleaseRequest struct {
	TagName      string `json:"tag_name"`
	Name         string `json:"name"`
	Body         string `json:"body"`
	IsPrerelease bool   `json:"is_prerelease"`
	IsDraft      bool   `json:"is_draft"`
}

func (h *Handler) UpdateRelease(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid release id")
		return
	}

	if _, ok := h.writableRepoJSON(w, r, owner, repoName, claims.UserID); !ok {
		return
	}

	var tagName, name, body string
	var isPrerelease, isDraft bool

	if r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid form")
			return
		}
		tagName = r.FormValue("tag_name")
		name = r.FormValue("name")
		body = r.FormValue("body")
		isPrerelease = r.FormValue("is_prerelease") == "true"
		isDraft = r.FormValue("is_draft") == "true"
	} else {
		var req updateReleaseRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		tagName, name, body = req.TagName, req.Name, req.Body
		isPrerelease, isDraft = req.IsPrerelease, req.IsDraft
	}

	release, err := h.Services.Release.Update(r.Context(), owner, repoName, id, tagName, name, body, isPrerelease, isDraft)
	if err != nil {
		if msg := releaseCreateErrorMessage(err, tagName); msg != "" {
			writeError(w, http.StatusUnprocessableEntity, msg)
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "release not found")
			return
		}
		slog.Error("update release failed", "owner", owner, "repo", repoName, "id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "could not update release")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/"+owner+"/"+repoName+"/releases/tag/"+url.PathEscape(release.TagName))
		w.WriteHeader(http.StatusOK)
		return
	}
	writeJSON(w, http.StatusOK, release)
}

func (h *Handler) DeleteRelease(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid release id")
		return
	}

	if _, ok := h.writableRepoJSON(w, r, owner, repoName, claims.UserID); !ok {
		return
	}

	if err := h.Services.Release.Delete(r.Context(), owner, repoName, id); err != nil {
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/"+owner+"/"+repoName+"/releases")
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
