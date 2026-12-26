package handler

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const (
	usernameFormError    = "#username-form-error"
	formerNamesFormError = "#former-names-error"

	accountRenamedMessage = "The account was renamed meanwhile. Reload the page and try again."
)

func userRenameError(err error) (int, string) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return http.StatusNotFound, "No such user."
	case errors.Is(err, service.ErrAdminSelf):
		return http.StatusForbidden, "Change your own username under Account settings."
	case errors.Is(err, service.ErrUsernameUnchanged):
		return http.StatusUnprocessableEntity, "That is already the username."
	case errors.Is(err, service.ErrInvalidOwnerName):
		return http.StatusUnprocessableEntity, invalidUsernameMessage
	case errors.Is(err, service.ErrUsernameTaken):
		return http.StatusConflict, "That username is taken."
	case errors.Is(err, service.ErrTooManyHeldNames):
		return http.StatusConflict, "Too many former usernames are still held. Release one, or wait for a hold to end."
	case errors.Is(err, service.ErrUserSyncing):
		return http.StatusConflict, "A mirror of this account is syncing. Try again when it finishes."
	case errors.Is(err, service.ErrUserImporting):
		return http.StatusConflict, "An import into this account is running. Try again when it finishes."
	case errors.Is(err, service.ErrUserCreating):
		return http.StatusConflict, "A repository of this account is still being created. Try again when it's ready."
	case errors.Is(err, service.ErrOwnerMoveInterrupted):
		return http.StatusConflict, "The server restarted during the change. Please try again."
	case errors.Is(err, service.ErrUserRenamed):
		return http.StatusConflict, accountRenamedMessage
	case errors.Is(err, service.ErrNameNotHeld):
		return http.StatusNotFound, "No such former username."
	}
	return http.StatusInternalServerError, "Couldn't change the username. Please try again."
}

func (h *Handler) refuseUserRename(w http.ResponseWriter, r *http.Request, err error, slot string) {
	status, msg := userRenameError(err)
	if status == http.StatusInternalServerError {
		slog.Error("change username", "path", r.URL.Path, "error", err)
	}
	if r.Header.Get("HX-Request") == "true" {
		renderFormError(w, slot, msg)
		return
	}
	writeError(w, status, msg)
}

func (h *Handler) RenameUser(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), usernameFormError) {
		return
	}
	u, err := h.Services.User.Rename(r.Context(), claims.UserID, r.FormValue("username"), service.RenameOptions{})
	if err != nil {
		h.refuseUserRename(w, r, err, usernameFormError)
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionUserRename, model.AuditTargetUser, u.ID, u.Username,
		map[string]any{"from": claims.Username, "to": u.Username})
	redirectAfterSave(w, r, "/settings#username")
}

// StopUsernameRedirect asks for no confirmation: it gives nobody anything.
func (h *Handler) StopUsernameRedirect(w http.ResponseWriter, r *http.Request) {
	h.changeFormerName(w, r, model.AuditActionNameRedirectStop, h.Services.User.StopNameRedirect)
}

func (h *Handler) ReleaseUsername(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), formerNamesFormError) {
		return
	}
	h.changeFormerName(w, r, model.AuditActionNameRelease, h.Services.User.ReleaseName)
}

func (h *Handler) changeFormerName(w http.ResponseWriter, r *http.Request, action string, change func(ctx context.Context, userID int64, name string) error) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	name := chi.URLParam(r, "name")
	if err := change(r.Context(), claims.UserID, name); err != nil {
		h.refuseUserRename(w, r, err, formerNamesFormError)
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, action, model.AuditTargetUser, claims.UserID, claims.Username,
		map[string]any{"name": name})
	redirectAfterSave(w, r, "/settings#username")
}
