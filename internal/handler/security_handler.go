package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (h *Handler) CloseSecretAlert(w http.ResponseWriter, r *http.Request) {
	h.secretAlertAction(w, r, model.AuditActionSecretScanClose, func(r *http.Request, _ *model.Repository, alert *model.SecretScanAlert, actorID int64) (string, error) {
		resolution := r.FormValue("resolution")
		return resolution, h.Services.SecretAlert.Close(r.Context(), alert.ID, actorID, resolution)
	})
}

func (h *Handler) ReopenSecretAlert(w http.ResponseWriter, r *http.Request) {
	h.secretAlertAction(w, r, model.AuditActionSecretScanReopen, func(r *http.Request, _ *model.Repository, alert *model.SecretScanAlert, actorID int64) (string, error) {
		return "", h.Services.SecretAlert.Reopen(r.Context(), alert.ID, actorID)
	})
}

func (h *Handler) AllowSecretAlert(w http.ResponseWriter, r *http.Request) {
	h.secretAlertAction(w, r, model.AuditActionSecretScanAllow, func(r *http.Request, repo *model.Repository, alert *model.SecretScanAlert, actorID int64) (string, error) {
		resolution := r.FormValue("resolution")
		if err := h.Services.SecretAlert.Allow(r.Context(), alert.ID, actorID, resolution); err != nil {
			return resolution, err
		}
		if actor, err := h.Services.User.GetByID(r.Context(), actorID); err != nil {
			slog.Error("security: load allowing user", "user_id", actorID, "error", err)
		} else {
			h.Services.Notification.NotifySecretAllowed(r.Context(), *repo, alert, *actor)
		}
		return resolution, nil
	})
}

// ScanSecretsAgain answers the same whether it queued a scan or one was under way already.
func (h *Handler) ScanSecretsAgain(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.repoSecretScope(w, r)
	if !ok {
		return
	}
	queued, err := h.Services.SecretScan.ScanAgain(r.Context(), scope.repoID)
	if err != nil {
		slog.Error("security: scan again failed", "repo_id", scope.repoID, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to queue the scan")
		return
	}
	if queued {
		h.Services.AuditLog.Record(r.Context(), r, scope.claims.UserID, scope.claims.Username, model.AuditActionSecretScanAgain,
			scope.auditTarget, scope.repoID, scope.auditName, map[string]any{"repo_id": scope.repoID})
	}
	redirectAfterSave(w, r, "/"+scope.auditName+"/security/secrets")
}

// apply returns the resolution to put in the audit metadata.
func (h *Handler) secretAlertAction(w http.ResponseWriter, r *http.Request, auditAction string,
	apply func(*http.Request, *model.Repository, *model.SecretScanAlert, int64) (string, error),
) {
	repo, refs, actorID, ok := h.securityRepo(w, r)
	if !ok {
		return
	}
	alert, ok := h.securityAlert(w, r, repo, refs)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "invalid form data")
		return
	}

	resolution, err := apply(r, repo, alert, actorID)
	switch {
	case errors.Is(err, service.ErrSecretResolution):
		settingsError(w, r, http.StatusBadRequest, "choose a resolution: revoked, false positive or used in tests")
		return
	case errors.Is(err, service.ErrSecretAllowRefused):
		settingsError(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	case errors.Is(err, service.ErrSecretAlertState):
		settingsError(w, r, http.StatusConflict, "the alert is not in a state that allows this; reload the page")
		return
	case errors.Is(err, service.ErrSecretAlertNotFound):
		h.NotFound(w, r)
		return
	case err != nil:
		slog.Error("security: alert action failed", "action", auditAction, "alert_id", alert.ID, "error", err)
		h.ServerError(w, r)
		return
	}

	meta := map[string]any{"repo_id": repo.ID, "number": alert.Number, "secret_type": alert.SecretType}
	if resolution != "" {
		meta["resolution"] = resolution
	}
	claims, _ := middleware.ClaimsFromContext(r.Context())
	h.Services.AuditLog.Record(r.Context(), r, actorID, claims.Username, auditAction, model.AuditTargetSecretAlert, alert.ID,
		repo.OwnerName+"/"+repo.Name+"#"+strconv.Itoa(alert.Number), meta)

	redirectAfterSave(w, r, "/"+repo.OwnerName+"/"+repo.Name+"/security/secrets/"+strconv.Itoa(alert.Number))
}
