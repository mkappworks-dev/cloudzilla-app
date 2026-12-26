package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

const (
	secretModeField = "mode_"
	requirePrefix   = "require_"

	adminSecretScanningURL = "/admin/secret-scanning"

	secretModesError = "#secret-modes-error"
	secretPathsError = "#secret-paths-error"
	secretRuleError  = "#secret-rule-error"
	secretRuleTrial  = "#secret-rule-results"
)

// secretRuleScope is where a settings change applies: a repository, or the instance.
type secretRuleScope struct {
	repoID      int64
	repo        *model.Repository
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
		repoID: repo.ID, repo: repo, claims: claims,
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
		h.refuseSecretChange(w, r, secretModesError, err)
		return
	}
	h.finishSecretChange(w, r, scope, model.AuditActionSecretScanMode, changes)
}

func (h *Handler) SaveRepoSecretRule(w http.ResponseWriter, r *http.Request) {
	if scope, ok := h.repoSecretScope(w, r); ok {
		h.saveSecretRule(w, r, scope)
	}
}

func (h *Handler) TryRepoSecretRule(w http.ResponseWriter, r *http.Request) {
	if scope, ok := h.repoSecretScope(w, r); ok {
		h.trySecretRule(w, r, scope, scope.repo, "this repository's default branch")
	}
}

func (h *Handler) DeleteRepoSecretRule(w http.ResponseWriter, r *http.Request) {
	if scope, ok := h.repoSecretScope(w, r); ok {
		h.deleteSecretRule(w, r, scope)
	}
}

func (h *Handler) SaveAdminSecretRule(w http.ResponseWriter, r *http.Request) {
	if scope, ok := h.instanceSecretScope(w, r); ok {
		h.saveSecretRule(w, r, scope)
	}
}

func (h *Handler) TryAdminSecretRule(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.instanceSecretScope(w, r)
	if !ok {
		return
	}
	owner, name, _ := strings.Cut(strings.TrimSpace(r.PostFormValue("repository")), "/")
	if owner == "" || name == "" {
		h.refuseSecretChange(w, r, secretRuleTrial, &service.SecretRuleInputError{Reason: "Name a repository to try it on, as owner/repository."})
		return
	}
	repo, err := h.Services.Repo.Get(r.Context(), owner, name)
	// Outside admin mode a superadmin reads other people's private repositories no more than anyone else does.
	if err != nil || !h.Services.Repo.CanRead(r.Context(), repo, &scope.claims.UserID) {
		h.refuseSecretChange(w, r, secretRuleTrial, &service.SecretRuleInputError{Reason: "There is no repository with this name that you can read."})
		return
	}
	h.trySecretRule(w, r, scope, repo, "the default branch of "+repo.OwnerName+"/"+repo.Name)
}

func (h *Handler) DeleteAdminSecretRule(w http.ResponseWriter, r *http.Request) {
	if scope, ok := h.instanceSecretScope(w, r); ok {
		h.deleteSecretRule(w, r, scope)
	}
}

func (h *Handler) saveSecretRule(w http.ResponseWriter, r *http.Request, scope secretRuleScope) {
	choice, ok := parseModeChoice(r.PostFormValue("mode"))
	if !ok || choice.Mode == nil || *choice.Mode == secretscan.Off {
		settingsError(w, r, http.StatusBadRequest, "unknown mode")
		return
	}
	in := service.SecretRuleInput{
		Name: r.PostFormValue("name"), Description: r.PostFormValue("description"), Expression: r.PostFormValue("pattern"),
		Mode: *choice.Mode, Required: choice.Required,
	}
	action := model.AuditActionSecretScanRuleCreate
	var changes []service.SecretSettingChange
	var err error
	if r.PostFormValue("rule_id") == "" {
		changes, err = h.Services.SecretRule.CreateRule(r.Context(), scope.repoID, scope.claims.UserID, in)
	} else {
		id, ok := secretRuleID(w, r)
		if !ok {
			return
		}
		action = model.AuditActionSecretScanRuleUpdate
		if changes, err = h.Services.SecretRule.UpdateRule(r.Context(), scope.repoID, id, in); len(changes) > 0 {
			changes = append(changes, service.SecretSettingChange{Name: "rule", New: strconv.FormatInt(id, 10)})
		}
	}
	if err != nil {
		h.refuseSecretChange(w, r, secretRuleError, err)
		return
	}
	h.finishSecretChange(w, r, scope, action, changes)
}

func (h *Handler) trySecretRule(w http.ResponseWriter, r *http.Request, scope secretRuleScope, repo *model.Repository, where string) {
	pattern := strings.TrimSpace(r.PostFormValue("pattern"))
	trial, err := h.Services.SecretRule.Try(r.Context(), scope.repoID, repo, pattern)
	if err != nil {
		h.refuseSecretChange(w, r, secretRuleTrial, err)
		return
	}
	data := view.SecretRuleTrialData{Pattern: pattern, Where: where, Matches: trial.Matches, Files: trial.Files, Incomplete: trial.Incomplete}
	for _, m := range trial.First {
		data.First = append(data.First, view.SecretRuleTrialMatch{Location: m.Path + ":" + strconv.Itoa(m.Line), Hint: m.Hint})
	}
	h.render(w, r, fragments.SecretRuleTrial(data))
}

func (h *Handler) deleteSecretRule(w http.ResponseWriter, r *http.Request, scope secretRuleScope) {
	id, ok := secretRuleID(w, r)
	if !ok {
		return
	}
	name, err := h.Services.SecretRule.DeleteRule(r.Context(), scope.repoID, id)
	if err != nil {
		h.refuseSecretChange(w, r, secretRuleError, err)
		return
	}
	h.finishSecretChange(w, r, scope, model.AuditActionSecretScanRuleDelete, []service.SecretSettingChange{{Name: "name", New: name}})
}

func secretRuleID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PostFormValue("rule_id"), 10, 64)
	if err != nil {
		settingsError(w, r, http.StatusBadRequest, "invalid rule")
		return 0, false
	}
	return id, true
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
		h.refuseSecretChange(w, r, secretPathsError, err)
		return
	}
	h.finishSecretChange(w, r, scope, model.AuditActionSecretScanPaths, changes)
}

func (h *Handler) refuseSecretChange(w http.ResponseWriter, r *http.Request, slot string, err error) {
	var input *service.SecretRuleInputError
	switch {
	case errors.As(err, &input):
		if input.Expression && slot == secretRuleError {
			slot = secretRuleTrial
		}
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
			if c.Old == "" {
				meta[c.Name] = c.New
			} else {
				meta[c.Name] = c.Old + " → " + c.New
			}
		}
		h.Services.AuditLog.Record(r.Context(), r, scope.claims.UserID, scope.claims.Username, action,
			scope.auditTarget, scope.repoID, scope.auditName, meta)
	}
	redirectAfterSave(w, r, scope.settingsURL)
}
