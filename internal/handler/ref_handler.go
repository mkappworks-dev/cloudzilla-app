package handler

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

const (
	newBranchErrorSlot = "#new-branch-error"
	newTagErrorSlot    = "#new-tag-error"
	branchPageSize     = 20
)

// refuseRefForm shows a refused create inside its dialog for HTMX, and as JSON otherwise.
func refuseRefForm(w http.ResponseWriter, r *http.Request, slot string, status int, msg string) {
	if r.Header.Get("HX-Request") == "true" {
		renderFormError(w, slot, msg)
		return
	}
	writeError(w, status, msg)
}

// branchList reads the page of branch rows for the q, sort and page the request carries, in its query string or form.
func (h *Handler) branchList(r *http.Request, owner, repoName string, repo *model.Repository, canWrite bool) (view.BranchesFragData, error) {
	q := strings.TrimSpace(r.FormValue("q"))
	sort := ""
	if r.FormValue("sort") == service.BranchSortName {
		sort = service.BranchSortName
	}
	page, _ := strconv.Atoi(r.FormValue("page"))
	p, err := h.Services.Code.ListBranchPage(r.Context(), owner, repoName, repo.DefaultBranch, q, sort, page, branchPageSize)
	if err != nil {
		return view.BranchesFragData{}, err
	}
	var headPulls map[string]service.HeadPulls
	if canWrite {
		names := make([]string, len(p.Rows))
		for i, row := range p.Rows {
			names[i] = row.Name
		}
		headPulls, err = h.Services.Repo.OpenPullsByHead(r.Context(), repo, names, viewerOf(r))
		if err != nil {
			return view.BranchesFragData{}, err
		}
	}
	return view.BranchesFragData{
		HeadPulls:     headPulls,
		Owner:         owner,
		RepoName:      repoName,
		Rows:          p.Rows,
		Total:         p.Total,
		Page:          p.Page,
		PageSize:      branchPageSize,
		Query:         q,
		Sort:          sort,
		TagQuery:      strings.TrimSpace(r.FormValue("tq")),
		CanWrite:      canWrite,
		DefaultBranch: repo.DefaultBranch,
	}, nil
}

// tagsFrag filters tags by the request's tq, a case-insensitive substring as in the branch search.
func (h *Handler) tagsFrag(r *http.Request, repo *model.Repository, tags []service.TagInfo, canWrite bool) view.TagsFragData {
	releases := map[string]string{}
	list, err := h.Services.Release.ListByRepo(r.Context(), repo.OwnerName, repo.Name, false)
	if err != nil {
		slog.Warn("refs: list releases failed", "repo_id", repo.ID, "error", err)
	}
	for _, rel := range list {
		releases[rel.TagName] = cmp.Or(rel.Name, rel.TagName)
	}
	q := strings.TrimSpace(r.FormValue("tq"))
	total := len(tags)
	if q != "" {
		tags = slices.DeleteFunc(slices.Clone(tags), func(t service.TagInfo) bool {
			return !strings.Contains(strings.ToLower(t.Name), strings.ToLower(q))
		})
	}
	return view.TagsFragData{
		Owner: repo.OwnerName, RepoName: repo.Name, Tags: tags, Total: total, CanWrite: canWrite, Releases: releases,
		Query: q, BranchQuery: strings.TrimSpace(r.FormValue("q")), BranchSort: r.FormValue("sort"),
	}
}

func createRefStatus(err error) int {
	if errors.Is(err, gitref.ErrInvalidName) {
		return http.StatusUnprocessableEntity
	}
	return http.StatusBadRequest
}

func (h *Handler) CreateBranch(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	name := r.FormValue("name")
	from := r.FormValue("from")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if from == "" {
		from = repo.DefaultBranch
	}
	at, err := h.Services.BranchProtection.CheckCreate(r.Context(), repo, claims.UserID, name, from)
	if err != nil {
		if service.IsRuleRefusal(err) {
			refuseRefForm(w, r, newBranchErrorSlot, http.StatusUnprocessableEntity, err.Error())
			return
		}
		slog.Error("check branch protection", "repo_id", repo.ID, "ref", name, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	create := func() error { return h.Services.Code.CreateBranch(r.Context(), owner, repoName, name, from) }
	if !at.IsZero() {
		create = func() error { return h.Services.Code.CreateBranchAt(r.Context(), owner, repoName, name, at) }
	}
	if err := create(); err != nil {
		refuseRefForm(w, r, newBranchErrorSlot, createRefStatus(err), err.Error())
		return
	}
	h.dispatchRefEvent(r.Context(), repo, claims.Username, "create", plumbing.NewBranchReferenceName(name), "")

	if r.Header.Get("HX-Request") == "true" {
		list, err := h.branchList(r, owner, repoName, repo, true)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list refs")
			return
		}
		h.render(w, r, fragments.BranchesList(list))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"name": name})
}

func (h *Handler) DeleteBranch(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	name := r.URL.Query().Get("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if name == repo.DefaultBranch {
		writeError(w, http.StatusBadRequest, "cannot delete the default branch")
		return
	}
	if err := h.Services.BranchProtection.CheckDelete(r.Context(), repo.ID, claims.UserID, name); err != nil {
		if errors.Is(err, service.ErrForcePushBlocked) {
			writeError(w, http.StatusUnprocessableEntity, "cannot delete a branch whose protection rule blocks force pushes")
			return
		}
		if service.IsRuleRefusal(err) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		slog.Error("check branch protection", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	deletedSHA := h.Services.Code.RefHash(r.Context(), owner, repoName, plumbing.NewBranchReferenceName(name))
	if err := h.Services.Code.DeleteBranch(r.Context(), owner, repoName, name); err != nil {
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	h.Services.Repo.CloseForkPullsOfBranch(r.Context(), repo, name)
	h.dispatchRefEvent(r.Context(), repo, claims.Username, "delete", plumbing.NewBranchReferenceName(name), deletedSHA)

	if r.Header.Get("HX-Request") == "true" {
		list, err := h.branchList(r, owner, repoName, repo, true)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list refs")
			return
		}
		h.render(w, r, fragments.BranchesList(list))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": name})
}

func (h *Handler) CreateTag(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	name := r.FormValue("name")
	from := r.FormValue("from")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if from == "" {
		from = repo.DefaultBranch
	}

	if err := h.Services.Code.CreateTag(r.Context(), owner, repoName, name, from); err != nil {
		refuseRefForm(w, r, newTagErrorSlot, createRefStatus(err), err.Error())
		return
	}
	h.dispatchRefEvent(r.Context(), repo, claims.Username, "create", plumbing.NewTagReferenceName(name), "")

	result, err := h.Services.Code.ListRefsPeeled(r.Context(), owner, repoName, repo.DefaultBranch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list refs")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.render(w, r, fragments.TagsList(h.tagsFrag(r, repo, result.Tags, true)))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"name": name})
}

func (h *Handler) DeleteTag(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	name := r.URL.Query().Get("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	deletedSHA := h.Services.Code.RefHash(r.Context(), owner, repoName, plumbing.NewTagReferenceName(name))
	if err := h.Services.Code.DeleteTag(r.Context(), owner, repoName, name); err != nil {
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	h.dispatchRefEvent(r.Context(), repo, claims.Username, "delete", plumbing.NewTagReferenceName(name), deletedSHA)

	result, err := h.Services.Code.ListRefsPeeled(r.Context(), owner, repoName, repo.DefaultBranch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list refs")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.render(w, r, fragments.TagsList(h.tagsFrag(r, repo, result.Tags, true)))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": name})
}

// dispatchRefEvent sends the create or delete webhook for a ref changed in the browser and queues the repository's push
// mirrors; sha "" reads the ref's new target.
func (h *Handler) dispatchRefEvent(ctx context.Context, repo *model.Repository, sender, event string, ref plumbing.ReferenceName, sha string) {
	if sha == "" {
		sha = h.Services.Code.RefHash(ctx, repo.OwnerName, repo.Name, ref)
	}
	refType := "branch"
	if ref.IsTag() {
		refType = "tag"
	}
	go h.Services.Webhook.Dispatch(repo.ID, event, h.Services.Webhook.RefPayload(*repo, sender, refType, ref.Short(), sha))
	h.Services.PushMirror.OnRefsChangedAsync(repo.ID)
}
