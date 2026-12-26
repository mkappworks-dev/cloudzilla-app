package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const (
	secretModeField = "mode_"
	requirePrefix   = "require_"

	adminSecretScanningURL = "/admin/secret-scanning"

	secretModesError = "#secret-modes-error"
	secretPathsError = "#secret-paths-error"
)

// secretRuleScope is where a settings change applies: a repository, or the instance.
type secretRuleScope struct {
	repoID      int64
	claims      middleware.Claims
	settingsURL string
	auditTarget string
	auditName   string
}

func (h *Handler) repoSecretScope(w http.ResponseWriter, r *http.Request) (secretRuleScope, bool) {
	claims, ok := h.browserSession(w, r)
	if !ok {
		return secretRuleScope{}, false
	}
	repo, _, ok := h.manageableRepo(w, r)
	if !ok {
		return secretRuleScope{}, false
	}
	return secretRuleScope{
		repoID: repo.ID, claims: claims,
		settingsURL: "/" + repo.OwnerName + "/" + repo.Name + "/settings" + secretRulesAnchor,
		auditTarget: model.AuditTargetRepo, auditName: repo.OwnerName + "/" + repo.Name,
	}, true
}

// browserSession refuses every token, so a leaked one cannot switch off the scan of its own pushes.
func (h *Handler) browserSession(w http.ResponseWriter, r *http.Request) (middleware.Claims, bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || claims.Scoped || !middleware.CameByCookie(r, h.Cfg.Auth.CookieName) {
		writeError(w, http.StatusForbidden, "forbidden")
		return claims, false
	}
	return claims, true
}

func (h *Handler) SaveRepoSecretModes(w http.ResponseWriter, r *http.Request) {
	if scope, ok := h.repoSecretScope(w, r); ok {
		h.saveSecretModes(w, r, scope)
	}
}

func (h *Handler) SaveRepoSecretPaths(w http.ResponseWriter, r *http.Request) {
	if scope, ok := h.repoSecretScope(w, r); ok {
		h.saveSecretPaths(w, r, scope)
	}
}

func (h *Handler) instanceSecretScope(w http.ResponseWriter, r *http.Request) (secretRuleScope, bool) {
	claims, ok := h.browserSession(w, r)
	return secretRuleScope{
		repoID: service.InstanceSecretRules, claims: claims,
		settingsURL: adminSecretScanningURL,
		auditTarget: model.AuditTargetInstance, auditName: "secret scanning",
	}, ok
}

func (h *Handler) SaveAdminSecretModes(w http.ResponseWriter, r *http.Request) {
	if scope, ok := h.instanceSecretScope(w, r); ok {
		h.saveSecretModes(w, r, scope)
	}
}

func (h *Handler) SaveAdminSecretPaths(w http.ResponseWriter, r *http.Request) {
	if scope, ok := h.instanceSecretScope(w, r); ok {
		h.saveSecretPaths(w, r, scope)
	}
}

func (h *Handler) saveSecretModes(w http.ResponseWriter, r *http.Request, scope secretRuleScope) {
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "invalid form data")
		return
	}
	choices := map[string]service.SecretModeChoice{}
	for field := range r.PostForm {
		key, ok := strings.CutPrefix(field, secretModeField)
		if !ok {
			continue
		}
		choice, ok := parseModeChoice(r.PostForm.Get(field))
		if !ok {
			settingsError(w, r, http.StatusBadRequest, "unknown mode")
			return
		}
		choices[key] = choice
	}
	changes, err := h.Services.SecretRule.SetModes(r.Context(), scope.repoID, choices)
	if err != nil {
		h.secretRuleError(w, r, secretModesError, err)
		return
	}
	h.finishSecretChange(w, r, scope, model.AuditActionSecretScanMode, changes)
}

func parseModeChoice(value string) (service.SecretModeChoice, bool) {
	if value == "" {
		return service.SecretModeChoice{}, true
	}
	name, required := strings.CutPrefix(value, requirePrefix)
	mode, ok := secretscan.ParseMode(name)
	return service.SecretModeChoice{Mode: &mode, Required: required}, ok
}

func (h *Handler) saveSecretPaths(w http.ResponseWriter, r *http.Request, scope secretRuleScope) {
	if err := r.ParseForm(); err != nil {
		settingsError(w, r, http.StatusBadRequest, "invalid form data")
		return
	}
	changes, err := h.Services.SecretRule.SetPaths(r.Context(), scope.repoID, service.SecretPathsInput{
		Alert:            strings.Split(r.PostForm.Get("alert"), "\n"),
		Off:              strings.Split(r.PostForm.Get("off"), "\n"),
		UseInstancePaths: r.PostForm.Get("use_instance_paths") != "",
	})
	if err != nil {
		h.secretRuleError(w, r, secretPathsError, err)
		return
	}
	h.finishSecretChange(w, r, scope, model.AuditActionSecretScanPaths, changes)
}

func (h *Handler) secretRuleError(w http.ResponseWriter, r *http.Request, slot string, err error) {
	var input *service.SecretRuleInputError
	switch {
	case errors.As(err, &input):
		if r.Header.Get("HX-Request") == "true" {
			renderFormError(w, slot, input.Reason)
			return
		}
		writeError(w, http.StatusUnprocessableEntity, input.Reason)
	case errors.Is(err, service.ErrSecretRuleNotFound):
		settingsError(w, r, http.StatusNotFound, "That rule no longer exists. Reload the page.")
	default:
		slog.Error("secret rules: save failed", "error", err)
		settingsError(w, r, http.StatusInternalServerError, "could not save the secret scanning settings")
	}
}

func (h *Handler) finishSecretChange(w http.ResponseWriter, r *http.Request, scope secretRuleScope, action string, changes []service.SecretSettingChange) {
	if len(changes) > 0 {
		meta := map[string]any{}
		for _, c := range changes {
			meta[c.Name] = c.Old + " → " + c.New
		}
		h.Services.AuditLog.Record(r.Context(), r, scope.claims.UserID, scope.claims.Username, action,
			scope.auditTarget, scope.repoID, scope.auditName, meta)
	}
	redirectAfterSave(w, r, scope.settingsURL)
}
