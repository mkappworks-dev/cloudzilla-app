package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

type createIssueRequest struct {
	Title      string `json:"title"`
	Body       string `json:"body"`
	Visibility string `json:"visibility"`
}

type updateIssueRequest struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
}

func (h *Handler) ListIssues(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repo := chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repo); !ok {
		return
	}
	state, ok := listStateParam(w, r, "open", "closed")
	if !ok {
		return
	}
	paging, msg := parsePageParams(r.URL.Query())
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	var callerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		callerID = &claims.UserID
	}
	issues, total, err := h.Services.Issue.ListPage(r.Context(), owner, repo, callerID, state, paging.perPage, paging.offset())
	if err != nil {
		slog.Error("list issues failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	setPageHeaders(w, r, paging, total, false)
	writeJSON(w, http.StatusOK, issues)
}

// listStateParam reads ?state, which is one of allowed or "all" (the default, returned as ""). It answers a 400 itself
// for anything else.
func listStateParam(w http.ResponseWriter, r *http.Request, allowed ...string) (string, bool) {
	state := r.URL.Query().Get("state")
	if state == "" || state == "all" {
		return "", true
	}
	if !slices.Contains(allowed, state) {
		writeError(w, http.StatusBadRequest, "state must be one of "+strings.Join(append(allowed, "all"), ", "))
		return "", false
	}
	return state, true
}

func (h *Handler) GetIssue(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repo := chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repo); !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid issue number")
		return
	}
	var callerID *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		callerID = &claims.UserID
	}
	issue, err := h.Services.Issue.Get(r.Context(), owner, repo, number, callerID)
	if err != nil {
		writeError(w, http.StatusNotFound, "issue not found")
		return
	}
	writeJSON(w, http.StatusOK, issue)
}

func (h *Handler) CreateIssue(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	if !repo.AllowIssues {
		writeError(w, http.StatusNotFound, "not found")
		return
	}

	var req createIssueRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	vis := req.Visibility
	if vis != "private" {
		vis = "public"
	}
	issue, err := h.Services.Issue.Create(r.Context(), owner, repoName, claims.UserID, req.Title, req.Body, vis)
	switch {
	case errors.Is(err, service.ErrTitleRequired):
		writeError(w, http.StatusUnprocessableEntity, "title is required")
		return
	case errors.Is(err, service.ErrTitleTooLong):
		writeError(w, http.StatusUnprocessableEntity, titleTooLongMessage())
		return
	case errors.Is(err, service.ErrPrivateIssueForbidden):
		writeError(w, http.StatusForbidden, "only collaborators with write access can create private issues")
		return
	case err != nil:
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.announceIssueOpened(claims, repo, owner, repoName, issue)

	writeJSON(w, http.StatusCreated, issue)
}

// announceIssueOpened fires the "issues" webhook and records the activity event, both off the request path.
func (h *Handler) announceIssueOpened(claims middleware.Claims, repo *model.Repository, owner, repoName string, issue *model.Issue) {
	go h.Services.Webhook.Dispatch(repo.ID, "issues", h.Services.Webhook.IssuePayload("opened", *repo, *issue))
	repoID := repo.ID
	go h.Services.Event.Record(context.Background(), claims.UserID, claims.Username, &repoID, repoName, owner, model.EventIssueOpened, map[string]any{"number": issue.Number, "title": issue.Title})
}

func (h *Handler) UpdateIssue(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid issue number")
		return
	}

	repo, ok := h.writableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}

	var state, reason string
	if r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		state, reason = r.FormValue("state"), r.FormValue("reason")
	} else {
		var req updateIssueRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		state, reason = req.State, req.Reason
	}

	if state != "open" && state != "closed" {
		writeError(w, http.StatusBadRequest, "state must be 'open' or 'closed'")
		return
	}

	issue, err := h.Services.Issue.SetStateWithReason(r.Context(), owner, repoName, number, model.IssueState(state), reason, claims.UserID, claims.Username)
	if err != nil {
		if errors.Is(err, service.ErrInvalidCloseReason) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "issue not found")
			return
		}
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	h.Services.StateEffects.IssueStateChanged(r.Context(), repo, claims.UserID, claims.Username, issue)

	if r.Header.Get("HX-Request") == "true" {
		h.render(w, r, fragments.IssueDetail(view.IssueDetailFragData{
			Issue: *issue, Owner: owner, Repo: repoName,
			BodyHTML: h.renderMentionsHTML(r, markdown.RenderCtx(r.Context(), issue.Body)),
		}))
		return
	}
	writeJSON(w, http.StatusOK, issue)
}

// SubmitIssueState handles POST /api/repos/{owner}/{repo}/issues/{number}/state, the composer's Close and Reopen with
// JavaScript off, and answers with the issue page at the new timeline event.
func (h *Handler) SubmitIssueState(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid issue number")
		return
	}
	repo, ok := h.writableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	state, reason := r.PostFormValue("state"), r.PostFormValue("reason")
	if state != "open" && state != "closed" {
		writeError(w, http.StatusBadRequest, "state must be 'open' or 'closed'")
		return
	}

	issue, eventID, err := h.Services.Issue.SetStateWithEvent(r.Context(), owner, repoName, number, model.IssueState(state), reason, claims.UserID, claims.Username)
	if err != nil {
		if errors.Is(err, service.ErrInvalidCloseReason) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "issue not found")
			return
		}
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	h.Services.StateEffects.IssueStateChanged(r.Context(), repo, claims.UserID, claims.Username, issue)

	anchor := "#comments"
	if eventID != 0 {
		anchor = "#event-" + strconv.FormatInt(eventID, 10)
	}
	http.Redirect(w, r, "/"+owner+"/"+repoName+"/issues/"+strconv.Itoa(issue.Number)+anchor, http.StatusSeeOther)
}

// PinIssue handles PATCH /api/repos/{owner}/{repo}/issues/{number}/pin
func (h *Handler) PinIssue(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid issue number")
		return
	}

	var action string
	if r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		action = r.FormValue("action")
	} else {
		var req struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		action = req.Action
	}

	if action == "unpin" {
		err = h.Services.Issue.UnpinIssue(r.Context(), owner, repoName, number, claims.UserID)
	} else {
		err = h.Services.Issue.PinIssue(r.Context(), owner, repoName, number, claims.UserID)
	}
	if err != nil {
		if err.Error() == "forbidden" {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "issue not found")
			return
		}
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		issue, gerr := h.Services.Issue.Get(r.Context(), owner, repoName, number, &claims.UserID)
		if gerr != nil {
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if issue.IsPinned {
			toast(w, "success", "Issue pinned")
		} else {
			toast(w, "success", "Issue unpinned")
		}
		h.render(w, r, pages.MaintainerFragment(owner, repoName, number, issue.IsPinned, issue.IsLocked))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// LockIssue handles PATCH /api/repos/{owner}/{repo}/issues/{number}/lock
func (h *Handler) LockIssue(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	if _, ok := h.readableRepoJSON(w, r, owner, repoName); !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid issue number")
		return
	}

	var action string
	if r.Header.Get("HX-Request") == "true" {
		if err := r.ParseForm(); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		action = r.FormValue("action")
	} else {
		var req struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		action = req.Action
	}

	if action == "unlock" {
		err = h.Services.Issue.UnlockIssue(r.Context(), owner, repoName, number, claims.UserID)
	} else {
		err = h.Services.Issue.LockIssue(r.Context(), owner, repoName, number, claims.UserID)
	}
	if err != nil {
		if err.Error() == "forbidden" {
			writeError(w, http.StatusForbidden, "forbidden")
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "issue not found")
			return
		}
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		issue, gerr := h.Services.Issue.Get(r.Context(), owner, repoName, number, &claims.UserID)
		if gerr != nil {
			writeError(w, http.StatusInternalServerError, "internal server error")
			return
		}
		if issue.IsLocked {
			toast(w, "success", "Conversation locked")
		} else {
			toast(w, "success", "Conversation unlocked")
		}
		h.render(w, r, pages.MaintainerFragment(owner, repoName, number, issue.IsPinned, issue.IsLocked))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
