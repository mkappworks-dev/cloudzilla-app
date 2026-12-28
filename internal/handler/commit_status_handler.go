package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

type createStatusRequest struct {
	State       model.CommitStatusState `json:"state"`
	Context     string                  `json:"context"`
	TargetURL   string                  `json:"target_url"`
	Description string                  `json:"description"`
}

func (h *Handler) CreateStatus(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	sha := chi.URLParam(r, "sha")

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	repo, ok := h.writableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	var req createStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	switch req.State {
	case model.CommitStatusPending, model.CommitStatusSuccess, model.CommitStatusFailure, model.CommitStatusError:
	default:
		writeError(w, http.StatusBadRequest, "state must be pending, success, failure, or error")
		return
	}

	if req.TargetURL != "" {
		u, err := url.Parse(req.TargetURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			writeError(w, http.StatusBadRequest, "target_url must be an http or https URL")
			return
		}
	}

	cs := &model.CommitStatus{
		State:       req.State,
		Context:     req.Context,
		TargetURL:   req.TargetURL,
		Description: req.Description,
		CreatorID:   claims.UserID,
	}

	err := h.Services.CommitStatus.Upsert(r.Context(), refs, sha, cs)
	if errors.Is(err, service.ErrStatusCommit) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		slog.Error("operation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	go func(owner, repoName, sha string) {
		ctx := context.Background()
		openPRs, err := h.Services.Pull.ListOpen(ctx, owner, repoName)
		if err != nil {
			return
		}
		for _, pr := range openPRs {
			if !pr.AutoMergeEnabled {
				continue
			}
			if h.mergesHead(ctx, owner, repoName, &pr, sha) {
				h.tryAutoMerge(owner, repoName, pr.ID)
			}
		}
	}(owner, repoName, sha)

	writeJSON(w, http.StatusCreated, cs)
}

func (h *Handler) ListStatuses(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	sha := chi.URLParam(r, "sha")

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	statuses, err := h.Services.CommitStatus.List(r.Context(), refs, sha)
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if statuses == nil {
		statuses = []model.CommitStatus{}
	}
	writeJSON(w, http.StatusOK, statuses)
}

func (h *Handler) GetCombinedStatus(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	sha := chi.URLParam(r, "sha")

	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	combined, statuses, err := h.Services.CommitStatus.GetCombined(r.Context(), refs, sha)
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if statuses == nil {
		statuses = []model.CommitStatus{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"state":    string(combined),
		"statuses": statuses,
	})
}
