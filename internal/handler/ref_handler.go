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
	refPageSize        = 20
)

func refuseRefForm(w http.ResponseWriter, r *http.Request, slot string, status int, msg string) {
	if r.Header.Get("HX-Request") == "true" {
		renderFormError(w, slot, msg)
		return
	}
	writeError(w, status, msg)
}

func (h *Handler) branchList(r *http.Request, refs service.RefView, owner, repoName string, repo *model.Repository, canWrite bool) (view.BranchesFragData, error) {
	q := strings.TrimSpace(r.FormValue("q"))
	sort := ""
	if r.FormValue("sort") == service.BranchSortName {
		sort = service.BranchSortName
	}
	page, _ := strconv.Atoi(r.FormValue("page"))
	p, err := h.Services.Code.ListBranchPage(r.Context(), refs, repo.DefaultBranch, q, sort, page, refPageSize)
	if err != nil {
		return view.BranchesFragData{}, err
	}
	private, err := h.Services.InviteList.OfBranches(r.Context(), refs, repo)
	if err != nil {
		return view.BranchesFragData{}, err
	}
	var headPulls map[string]service.HeadPulls
	var mayHide map[string]bool
	if viewer := viewerOf(r); canWrite && viewer != nil {
		names := make([]string, len(p.Rows))
		for i, row := range p.Rows {
			names[i] = row.Name
		}
		headPulls, err = h.Services.Repo.OpenPullsByHead(r.Context(), repo, names, viewer)
		if err != nil {
			return view.BranchesFragData{}, err
		}
		if mayHide, err = h.Services.InviteList.MayMakePrivate(r.Context(), repo, *viewer, names); err != nil {
			return view.BranchesFragData{}, err
		}
	}
	return view.BranchesFragData{
		HeadPulls:     headPulls,
		Private:       private,
		MayHide:       mayHide,
		Owner:         owner,
		RepoName:      repoName,
		Rows:          p.Rows,
		AllCount:      p.All,
		Total:         p.Total,
		Page:          p.Page,
		PageSize:      refPageSize,
		Query:         q,
		Sort:          sort,
		CanWrite:      canWrite,
		DefaultBranch: repo.DefaultBranch,
	}, nil
}

func (h *Handler) tagsFrag(r *http.Request, repo *model.Repository, tags []service.TagInfo, canWrite bool) view.TagsFragData {
	releases := map[string]string{}
	list, err := h.Services.Release.ListByRepo(r.Context(), repo.OwnerName, repo.Name, false)
	if err != nil {
		slog.Warn("refs: list releases failed", "repo_id", repo.ID, "error", err)
	}
	for _, rel := range list {
		releases[rel.TagName] = cmp.Or(rel.Name, rel.TagName)
	}
	q := strings.TrimSpace(r.FormValue("q"))
	all := len(tags)
	if q != "" {
		tags = slices.DeleteFunc(slices.Clone(tags), func(t service.TagInfo) bool {
			return !strings.Contains(strings.ToLower(t.Name), strings.ToLower(q))
		})
	}
	total := len(tags)
	page, _ := strconv.Atoi(r.FormValue("page"))
	page = min(max(page, 1), max(1, (total+refPageSize-1)/refPageSize))
	rows := tags[(page-1)*refPageSize : min(page*refPageSize, total)]
	return view.TagsFragData{
		Owner: repo.OwnerName, RepoName: repo.Name, CanWrite: canWrite, Releases: releases,
		Tags: rows, Undeletable: h.undeletableTags(r, repo, rows, canWrite),
		AllCount: all, Total: total, Page: page, PageSize: refPageSize, Query: q,
	}
}

// Without the lookup every row keeps its Delete, which the rules still refuse.
func (h *Handler) undeletableTags(r *http.Request, repo *model.Repository, tags []service.TagInfo, canWrite bool) map[string]bool {
	viewer := viewerOf(r)
	if !canWrite || viewer == nil {
		return nil
	}
	names := make([]string, len(tags))
	for i, t := range tags {
		names[i] = t.Name
	}
	refused, err := h.Services.TagProtection.Undeletable(r.Context(), repo, *viewer, names)
	if err != nil {
		slog.Warn("refs: tag rules unavailable", "repo_id", repo.ID, "error", err)
	}
	return refused
}

func createRefStatus(err error) int {
	if errors.Is(err, gitref.ErrInvalidName) || service.IsRuleRefusal(err) {
		return http.StatusUnprocessableEntity
	}
	if errors.Is(err, service.ErrRuleCheckFailed) || errors.Is(err, service.ErrSecretCheckFailed) {
		return http.StatusInternalServerError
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
	refs, ok := h.refView(w, r, repo)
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
	private := false
	if v := r.FormValue("private"); v != "" {
		var err error
		if private, err = strconv.ParseBool(v); err != nil {
			writeError(w, http.StatusBadRequest, "private must be true or false")
			return
		}
	}
	ctx := r.Context()
	if private {
		ctx = service.WithPrivateRef(ctx)
	}
	at, err := h.Services.BranchProtection.CheckCreate(ctx, refs, repo, claims.UserID, name, from)
	if err != nil {
		if service.IsRuleRefusal(err) {
			refuseRefForm(w, r, newBranchErrorSlot, http.StatusUnprocessableEntity, err.Error())
			return
		}
		slog.Error("check branch protection", "repo_id", repo.ID, "ref", name, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	rules := h.pushRuleCheck(ctx, repo, name, claims.UserID, service.ByPerson)
	secrets := h.branchSecretScan(r.Context(), repo, name, claims.UserID)
	creating := refs
	if private {
		creating = refs.CreatingPrivate(0)
	}
	create := func() error {
		return h.Services.Code.CreateBranch(r.Context(), creating, name, from, rules, secrets.Check)
	}
	if !at.IsZero() {
		create = func() error {
			return h.Services.Code.CreateBranchAt(r.Context(), creating, name, at, rules, secrets.Check)
		}
	}
	if err := create(); err != nil {
		refuseRefForm(w, r, newBranchErrorSlot, createRefStatus(err), err.Error())
		return
	}
	secrets.Moved()
	h.dispatchRefEvent(r.Context(), repo, claims.Username, "create", plumbing.NewBranchReferenceName(name), "")

	// A branch made from private commits is private without being asked.
	lists, err := h.Services.RefAccess.ListsByBranch(r.Context(), refs)
	if err != nil {
		slog.Error("create branch: its invite list", "repo_id", repo.ID, "error", err)
	}
	if r.Header.Get("HX-Request") == "true" {
		list, err := h.branchList(r, refs, owner, repoName, repo, true)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list refs")
			return
		}
		list.OpenList = lists[name]
		h.render(w, r, fragments.BranchesListWithCount(list))
		return
	}
	created := map[string]any{"name": name, "private": lists[name] != 0}
	if id := lists[name]; id != 0 {
		created["invite_list_id"] = id
	}
	writeJSON(w, http.StatusCreated, created)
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
	refs, ok := h.refView(w, r, repo)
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

	deletedSHA := h.Services.Code.RefHash(r.Context(), refs, plumbing.NewBranchReferenceName(name))
	// Deleting a branch that isn't there succeeds, and a hidden one has to look like that.
	if deletedSHA != "" {
		stacked, err := h.Services.Stack.IsMemberBase(r.Context(), repo.ID, name)
		if err != nil {
			slog.Error("delete branch: checking stacks failed", "repo_id", repo.ID, "branch", name, "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if stacked {
			writeError(w, http.StatusUnprocessableEntity, stackedBaseMessage)
			return
		}
		wasPrivate, err := h.Services.Code.DeleteBranch(r.Context(), refs, name)
		if err != nil {
			slog.Error("operation failed", "error", err)
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		h.Services.Repo.CloseForkPullsOfBranch(r.Context(), repo, name, claims.UserID)
		if !wasPrivate {
			h.dispatchRefEvent(r.Context(), repo, claims.Username, "delete", plumbing.NewBranchReferenceName(name), deletedSHA)
		}
	}

	if r.Header.Get("HX-Request") == "true" {
		list, err := h.branchList(r, refs, owner, repoName, repo, true)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list refs")
			return
		}
		h.render(w, r, fragments.BranchesListWithCount(list))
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
	refs, ok := h.refView(w, r, repo)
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

	if err := h.Services.TagProtection.CheckCreate(r.Context(), repo.ID, claims.UserID, name); err != nil {
		if service.IsRuleRefusal(err) {
			refuseRefForm(w, r, newTagErrorSlot, http.StatusUnprocessableEntity, err.Error())
			return
		}
		slog.Error("check tag rules", "repo_id", repo.ID, "tag", name, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	rules := h.Services.PushRule.RefCheck(r.Context(), repo, claims.UserID, plumbing.NewTagReferenceName(name), service.ByPerson)
	secrets := h.Services.PushScan.ForRef(r.Context(), repo, claims.UserID, plumbing.NewTagReferenceName(name))
	if err := h.Services.Code.CreateTagAs(r.Context(), refs, name, from, claims.UserID, rules, secrets.Check); err != nil {
		refuseRefForm(w, r, newTagErrorSlot, createRefStatus(err), err.Error())
		return
	}
	secrets.Moved()
	h.dispatchRefEvent(r.Context(), repo, claims.Username, "create", plumbing.NewTagReferenceName(name), "")

	result, err := h.Services.Code.ListRefsPeeled(r.Context(), refs, repo.DefaultBranch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list refs")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.render(w, r, fragments.TagsListWithCount(h.tagsFrag(r, repo, result.Tags, true)))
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
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	name := r.URL.Query().Get("name")
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}

	if err := h.Services.TagProtection.CheckDelete(r.Context(), repo.ID, claims.UserID, name); err != nil {
		if service.IsRuleRefusal(err) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		slog.Error("check tag rules", "repo_id", repo.ID, "tag", name, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	deletedSHA := h.Services.Code.RefHash(r.Context(), refs, plumbing.NewTagReferenceName(name))
	if err := h.Services.Code.DeleteTag(r.Context(), refs, name); err != nil {
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	h.dispatchRefEvent(r.Context(), repo, claims.Username, "delete", plumbing.NewTagReferenceName(name), deletedSHA)

	result, err := h.Services.Code.ListRefsPeeled(r.Context(), refs, repo.DefaultBranch)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list refs")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.render(w, r, fragments.TagsListWithCount(h.tagsFrag(r, repo, result.Tags, true)))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": name})
}

// The caller must not announce the delete of a branch that was private: only the delete itself can tell.
func (h *Handler) dispatchRefEvent(ctx context.Context, repo *model.Repository, sender, event string, ref plumbing.ReferenceName, sha string) {
	if ref.IsBranch() && event != "delete" && h.Services.InviteList.IsPrivate(ctx, repo, ref.Short()) {
		return
	}
	if sha == "" {
		sha = h.Services.Code.RefHash(ctx, service.FullView(repo), ref)
	}
	refType := "branch"
	if ref.IsTag() {
		refType = "tag"
	}
	h.Services.Webhook.DispatchAsync(repo.ID, event, h.Services.Webhook.RefPayload(*repo, sender, refType, ref.Short(), sha))
	h.Services.PushMirror.OnRefsChangedAsync(repo.ID)
}
