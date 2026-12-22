package handler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

type submitStackRequest struct {
	Pulls []int `json:"pulls"`
}

type stackResponse struct {
	ID      int64                 `json:"id"`
	Members []stackMemberResponse `json:"members"`
}

type stackMemberResponse struct {
	Number        int           `json:"number"`
	Title         string        `json:"title"`
	State         model.PRState `json:"state"`
	Draft         bool          `json:"draft"`
	Head          string        `json:"head"`
	Base          string        `json:"base"`
	NeedsRestack  bool          `json:"needs_restack"`
	RestackReason string        `json:"restack_reason"`
}

func newStackResponse(st *model.Stack) stackResponse {
	out := stackResponse{ID: st.ID, Members: make([]stackMemberResponse, 0, len(st.Members))}
	for _, m := range st.Members {
		out.Members = append(out.Members, stackMemberResponse{
			Number: m.Number, Title: m.Title, State: m.State, Draft: m.IsDraft,
			Head: m.HeadBranch, Base: m.BaseBranch,
			NeedsRestack: m.NeedsRestack, RestackReason: m.RestackReason,
		})
	}
	return out
}

// GetPullStack returns the Stack a pull request is in, Bottom first.
func (h *Handler) GetPullStack(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.readableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pull number")
		return
	}
	st, err := h.Services.Stack.ForPull(r.Context(), repo.ID, number)
	switch {
	case errors.Is(err, service.ErrNotStacked):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "pull request not found")
	case err != nil:
		slog.Error("get stack failed", "repo_id", repo.ID, "number", number, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	default:
		writeJSON(w, http.StatusOK, newStackResponse(st))
	}
}

// SubmitStack creates a Stack from an ordered list of pull requests, or extends one at the top.
func (h *Handler) SubmitStack(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.writableRepoJSON(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	if !ok {
		return
	}
	var req submitStackRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	st, created, err := h.Services.Stack.Submit(r.Context(), repo.ID, req.Pulls)
	var broken *service.StackChainError
	switch {
	case errors.As(err, &broken), errors.Is(err, service.ErrStackTooFew):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, service.ErrStackChanged):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		slog.Error("submit stack failed", "repo_id", repo.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	case created:
		writeJSON(w, http.StatusCreated, newStackResponse(st))
	default:
		writeJSON(w, http.StatusOK, newStackResponse(st))
	}
}
