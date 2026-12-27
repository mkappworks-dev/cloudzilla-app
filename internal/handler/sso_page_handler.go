package handler

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageSSOSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	data, err := h.ssoSettingsData(r, claims.UserID)
	if err != nil {
		slog.Error("failed to load sso settings", "error", err)
		h.ServerError(w, r)
		return
	}
	h.render(w, r, pages.SSOSettings(data))
}

func (h *Handler) ssoSettingsData(r *http.Request, userID int64) (view.SSOSettingsData, error) {
	data := view.SSOSettingsData{
		BasePage:        basePage(r, h.Services),
		CanEncrypt:      h.Services.SSO.CanSealKeys(),
		SAMLCallbackURL: h.samlCallbackURL(),
		SCIMBaseURL:     h.Services.SCIM.BaseURL(),
		Confirm:         h.confirmFactors(r, userID),
	}
	var err error
	if data.LDAPConfig, err = h.Services.SSO.GetConfig(r.Context(), "ldap"); err != nil {
		return data, err
	}
	if data.SAMLConfig, err = h.Services.SSO.GetConfig(r.Context(), "saml"); err != nil {
		return data, err
	}
	scim, err := h.Services.SCIM.Settings(r.Context())
	if err != nil {
		return data, err
	}
	groups, err := h.Services.GroupSync.Page(r.Context())
	if err != nil {
		return data, err
	}
	data.SCIM, data.Groups = *scim, *groups
	return data, nil
}

func (h *Handler) samlCallbackURL() string {
	return strings.TrimRight(h.Cfg.Server.BaseURL, "/") + "/auth/saml/callback"
}
