package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

const deletionRequestFormError = "#deletion-request-error"

func (h *Handler) deletionStanding(r *http.Request, repo *model.Repository, canManage bool, kind string, number int, authorID int64) view.DeletionStanding {
	viewer := viewerOf(r)
	st, err := h.Services.Deletion.Standing(r.Context(), repo, viewer, canManage, kind, number, authorID)
	if err != nil {
		slog.Error("deletion request lookup failed", "repo_id", repo.ID, "kind", kind, "number", number, "error", err)
	}
	return view.DeletionStanding{
		DeletionStanding: st, Noun: itemKinds[kind].noun, URL: itemURL(repo, kind, number),
		Own: viewer != nil && *viewer == authorID && !canManage,
	}
}

func itemURL(repo *model.Repository, kind string, number int) string {
	return service.ItemURL(repo.OwnerName, repo.Name, kind, number)
}

func (h *Handler) refuseDeletionRequest(w http.ResponseWriter, r *http.Request, repo *model.Repository, kind, slot string, err error) {
	var problem service.DeletionProblem
	switch {
	case errors.Is(err, service.ErrItemNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "only the author of this "+itemKinds[kind].noun+" can do this")
	case errors.Is(err, service.ErrBanned):
		writeError(w, http.StatusForbidden, service.ContributionRefusal(err))
	case errors.As(err, &problem) && slot != "" && r.Header.Get("HX-Request") == "true":
		renderFormRefusal(w, r, http.StatusUnprocessableEntity, slot, problem.Error())
	case errors.As(err, &problem):
		writeError(w, http.StatusUnprocessableEntity, problem.Error())
	default:
		slog.Error("deletion request failed", "repo_id", repo.ID, "kind", kind, "error", err)
		writeError(w, http.StatusInternalServerError, "something went wrong")
	}
}

type deletionRequestChange func(ctx context.Context, repo *model.Repository, claims middleware.Claims, number int) (*model.DeletableConversation, error)

func (h *Handler) changeDeletionRequest(w http.ResponseWriter, r *http.Request, kind, action, slot string, manages bool, change deletionRequestChange) {
	enter := h.browserRepo
	if manages {
		enter = h.deletingRepo
	}
	repo, claims, ok := enter(w, r)
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	item, err := change(r.Context(), repo, claims, number)
	if err != nil {
		h.refuseDeletionRequest(w, r, repo, kind, slot, err)
		return
	}
	h.auditItem(r, claims, repo, item, action)
	redirectAfterSave(w, r, afterDeletionForm(r, repo, itemURL(repo, kind, number)))
}

func afterDeletionForm(r *http.Request, repo *model.Repository, to string) string {
	if r.FormValue("from") == view.DeletionFromSettings {
		return "/" + repo.OwnerName + "/" + repo.Name + "/settings#contributions"
	}
	return to
}

func (h *Handler) AskForDeletion(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.changeDeletionRequest(w, r, kind, model.AuditActionDeletionRequest, deletionRequestFormError, false, func(ctx context.Context, repo *model.Repository, claims middleware.Claims, number int) (*model.DeletableConversation, error) {
			return h.Services.Deletion.Ask(ctx, repo, claims.UserID, claims.Username, kind, number, r.FormValue("reason"))
		})
	}
}

func (h *Handler) WithdrawDeletionRequest(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.changeDeletionRequest(w, r, kind, model.AuditActionDeletionWithdraw, "", false, func(ctx context.Context, repo *model.Repository, claims middleware.Claims, number int) (*model.DeletableConversation, error) {
			return h.Services.Deletion.Withdraw(ctx, repo, claims.UserID, kind, number)
		})
	}
}

func (h *Handler) DeclineDeletionRequest(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h.changeDeletionRequest(w, r, kind, model.AuditActionDeletionDecline, deletionRequestFormError, true, func(ctx context.Context, repo *model.Repository, claims middleware.Claims, number int) (*model.DeletableConversation, error) {
			return h.Services.Deletion.Decline(ctx, repo, claims.UserID, kind, number, r.FormValue("answer"))
		})
	}
}

func (h *Handler) AskForDeletionDialog(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		repo, claims, ok := h.browserRepo(w, r)
		if !ok {
			return
		}
		number, err := strconv.Atoi(chi.URLParam(r, "number"))
		if err != nil {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		if _, err := h.Services.Deletion.Askable(r.Context(), repo, claims.UserID, kind, number); err != nil {
			h.refuseDeletionRequest(w, r, repo, kind, "", err)
			return
		}
		h.render(w, r, fragments.AskForDeletionDialog(itemURL(repo, kind, number), itemKinds[kind].noun))
	}
}

func (h *Handler) DeclineDeletionDialog(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		repo, _, ok := h.deletingRepo(w, r)
		if !ok {
			return
		}
		number, err := strconv.Atoi(chi.URLParam(r, "number"))
		if err != nil {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		q, err := h.Services.Deletion.WaitingRequest(r.Context(), repo, kind, number)
		if err != nil {
			h.refuseDeletionRequest(w, r, repo, kind, "", err)
			return
		}
		h.render(w, r, fragments.DeclineDeletionDialog(itemURL(repo, kind, number), number, q.RequesterName, r.URL.Query().Get("from")))
	}
}
