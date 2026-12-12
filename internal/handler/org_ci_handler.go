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

const orgRunnersDesc = "Machines that run Jobs of this organization's repositories only. Instance runners and a repository's own runners also pick up its Jobs."

func orgSettingsBase(org *model.Organization) string { return "/orgs/" + org.Name + "/settings" }

// ownedOrgCI resolves {org} for a CI settings action: 404 while ci.enabled is off or for an unknown org, 403 for
// anyone but an owner, since a secret is readable by whoever can push a workflow to the org's repos.
func (h *Handler) ownedOrgCI(w http.ResponseWriter, r *http.Request) (*model.Organization, int64, bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return nil, 0, false
	}
	if !h.Cfg.CI.Enabled {
		http.NotFound(w, r)
		return nil, 0, false
	}
	org, err := h.Services.Org.Get(r.Context(), chi.URLParam(r, "org"))
	if err != nil {
		http.NotFound(w, r)
		return nil, 0, false
	}
	if !h.Services.Org.IsOwner(r.Context(), org.ID, claims.UserID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, 0, false
	}
	return org, claims.UserID, true
}

// orgSettingsCI is nil when ci.enabled is off, which hides the CI/CD section.
func (h *Handler) orgSettingsCI(ctx context.Context, org *model.Organization) *view.CISettings {
	if !h.Cfg.CI.Enabled {
		return nil
	}
	secrets, err := h.Services.CISecret.ListOrg(ctx, org.ID)
	if err != nil {
		slog.Warn("org settings: secrets unavailable", "org_id", org.ID, "error", err)
	}
	return &view.CISettings{Secrets: secrets, HasKey: h.Services.CISecret.HasKey(), Base: orgSettingsBase(org), OrgName: org.Name}
}

func (h *Handler) orgRunnersFrag(ctx context.Context, org *model.Organization) (view.RunnersFragData, error) {
	runners, err := h.Services.CIRunner.ListOrgRunners(ctx, org.ID)
	if err != nil {
		return view.RunnersFragData{}, err
	}
	return h.runnersFrag(ctx, runners, orgSettingsBase(org)+"/runners", orgRunnersDesc, false), nil
}

func (h *Handler) orgSettingsRunners(ctx context.Context, org *model.Organization) *view.RunnersFragData {
	if !h.Cfg.CI.Enabled {
		return nil
	}
	frag, err := h.orgRunnersFrag(ctx, org)
	if err != nil {
		slog.Warn("org settings: runners unavailable", "org_id", org.ID, "error", err)
		return nil
	}
	return &frag
}

func (h *Handler) orgSecretsCard(w http.ResponseWriter, r *http.Request, org *model.Organization) {
	h.render(w, r, fragments.CISecretsCard(*h.orgSettingsCI(r.Context(), org)))
}

// SaveOrgCISecret handles POST /orgs/{org}/settings/secrets. The value is never sent back, not even on an error.
func (h *Handler) SaveOrgCISecret(w http.ResponseWriter, r *http.Request) {
	org, userID, ok := h.ownedOrgCI(w, r)
	if !ok {
		return
	}
	switch err := h.Services.CISecret.SaveOrg(r.Context(), org.ID, userID, r.FormValue("name"), r.FormValue("value")); {
	case err == nil:
		h.orgSecretsCard(w, r, org)
	case errors.Is(err, service.ErrCISecretNoKey), errors.Is(err, service.ErrCISecretName), errors.Is(err, service.ErrCISecretValue),
		errors.Is(err, service.ErrCISecretLimit):
		renderFormError(w, secretFormError, err.Error())
	default:
		slog.Error("org settings: save ci secret failed", "org_id", org.ID, "error", err)
		renderFormError(w, secretFormError, "That did not work. Try again.")
	}
}

// DeleteOrgCISecret handles POST /orgs/{org}/settings/secrets/{name}/delete.
func (h *Handler) DeleteOrgCISecret(w http.ResponseWriter, r *http.Request) {
	org, _, ok := h.ownedOrgCI(w, r)
	if !ok {
		return
	}
	switch err := h.Services.CISecret.DeleteOrg(r.Context(), org.ID, chi.URLParam(r, "name")); {
	case err == nil:
		h.orgSecretsCard(w, r, org)
	case errors.Is(err, service.ErrCISecretNotFound):
		http.NotFound(w, r)
	default:
		slog.Error("org settings: delete ci secret failed", "org_id", org.ID, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to delete the secret")
	}
}

// CreateOrgRunnerToken handles POST /orgs/{org}/settings/runners/tokens: a one-time token for a runner that serves
// this organization's repositories only.
func (h *Handler) CreateOrgRunnerToken(w http.ResponseWriter, r *http.Request) {
	org, userID, ok := h.ownedOrgCI(w, r)
	if !ok {
		return
	}
	h.registerRunnerToken(w, r, false, org.Name, func() (string, error) {
		return h.Services.CIRunner.CreateOrgRegistrationToken(r.Context(), org.ID, userID)
	})
}

// RevokeOrgRunner handles POST /orgs/{org}/settings/runners/{id}/revoke.
func (h *Handler) RevokeOrgRunner(w http.ResponseWriter, r *http.Request) {
	org, _, ok := h.ownedOrgCI(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	runner, err := h.Services.CIRunner.GetRunner(r.Context(), id)
	if err != nil || runner.OrgID == nil || *runner.OrgID != org.ID {
		http.NotFound(w, r)
		return
	}
	if err := h.Services.CIRunner.Revoke(r.Context(), runner.ID); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	frag, err := h.orgRunnersFrag(r.Context(), org)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	h.render(w, r, fragments.RunnersCard(frag))
}
