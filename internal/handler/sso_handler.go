package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// renderSSOSettings re-renders the settings page after a save, with the outcome.
func (h *Handler) renderSSOSettings(w http.ResponseWriter, r *http.Request, userID int64, errMsg, success string) {
	ldapCfg, ldapErr := h.Services.SSO.GetConfig(r.Context(), "ldap")
	if ldapErr != nil {
		slog.Error("failed to reload ldap sso config", "error", ldapErr)
	}
	samlCfg, samlErr := h.Services.SSO.GetConfig(r.Context(), "saml")
	if samlErr != nil {
		slog.Error("failed to reload saml sso config", "error", samlErr)
	}
	h.render(w, r, pages.SSOSettings(view.SSOSettingsData{
		BasePage:   basePage(r, h.Services),
		LDAPConfig: ldapCfg,
		SAMLConfig: samlCfg,
		CanEncrypt: h.Services.SSO.CanSealKeys(),
		Error:      errMsg,
		Success:    success,
		Confirm:    h.confirmFactors(r, userID),
	}))
}

// SaveSSOConfig handles POST /admin/sso — superadmin only. A directory or IdP
// the session's holder controls could sign in as its users, so it's confirmed.
func (h *Handler) SaveSSOConfig(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		settingsError(w, r, http.StatusForbidden, "forbidden")
		return
	}
	provider := r.FormValue("provider")
	htmx := r.Header.Get("HX-Request") == "true"
	refuse := func(msg string) {
		if htmx {
			renderFormError(w, "#sso-"+provider+"-form-error", msg)
			return
		}
		h.renderSSOSettings(w, r, claims.UserID, msg, "")
	}
	name, known := ssoProviderNames[provider]
	if !known {
		if htmx {
			writeError(w, http.StatusBadRequest, "Unknown provider: "+provider)
			return
		}
		h.renderSSOSettings(w, r, claims.UserID, "Unknown provider: "+provider, "")
		return
	}
	if _, err := h.Services.Reauth.Confirm(r.Context(), claims.UserID, confirmationFrom(r)); err != nil {
		_, code, refused := reauthRefusal(claims.UserID, err)
		if !refused {
			slog.Error("confirm sso change", "user_id", claims.UserID, "error", err)
			code = "reauth_error"
		}
		refuse(pages.SettingsErrorMessage(code))
		return
	}

	cfg := ssoFormConfig(r, provider)

	if err := h.Services.SSO.SaveSettings(r.Context(), provider, cfg); err != nil {
		var settingErr *service.SSOSettingError
		switch {
		case errors.Is(err, service.ErrSSOIncomplete):
			refuse(name + " sign-in needs that setting. Turn " + name + " off before clearing it.")
			return
		case errors.Is(err, service.ErrSSONoSecretKey):
			refuse("Encrypted assertions need security.secret_key, which is not set on this instance.")
			return
		case errors.As(err, &settingErr):
			refuse(settingErr.Message)
			return
		case errors.Is(err, service.ErrSSOInvalidSetting):
			refuse("Choose a NameID format and an encryption setting from the lists.")
			return
		}
		slog.Error("save sso config failed", "provider", provider, "error", err)
		if htmx {
			writeError(w, http.StatusInternalServerError, "Could not save the SSO configuration. Check the server logs.")
			return
		}
		h.renderSSOSettings(w, r, claims.UserID, "Could not save the SSO configuration. Check the server logs.", "")
		return
	}
	if htmx {
		// The switch's "needs" hint and state come from the saved settings.
		redirectAfterSave(w, r, "/admin/sso")
		return
	}
	h.renderSSOSettings(w, r, claims.UserID, "", "SSO configuration saved.")
}

var ssoProviderNames = map[string]string{"ldap": "LDAP", "saml": "SAML"}

// ssoFormConfig reads a provider's settings from the settings form, which
// POST /admin/sso and POST /admin/sso/test share.
func ssoFormConfig(r *http.Request, provider string) map[string]string {
	if provider == "ldap" {
		return map[string]string{
			model.LDAPKeyHost:         r.FormValue("ldap_host"),
			model.LDAPKeyPort:         r.FormValue("ldap_port"),
			model.LDAPKeyBaseDN:       r.FormValue("ldap_base_dn"),
			model.LDAPKeyBindDNTmpl:   r.FormValue("ldap_bind_dn_tmpl"),
			model.LDAPKeyUseTLS:       r.FormValue("ldap_use_tls"),
			model.LDAPKeyGroupMap:     r.FormValue("ldap_group_map"),
			model.LDAPKeySyncBindDN:   r.FormValue("ldap_sync_bind_dn"),
			model.LDAPKeySyncPassword: r.FormValue("ldap_sync_password"),
			model.LDAPKeySyncInterval: r.FormValue("ldap_sync_interval_minutes"),
		}
	}
	return map[string]string{
		model.SAMLKeyEntityID:          r.FormValue("saml_entity_id"),
		model.SAMLKeySSOURL:            r.FormValue("saml_sso_url"),
		model.SAMLKeyACSURL:            r.FormValue("saml_acs_url"),
		model.SAMLKeyCert:              r.FormValue("saml_idp_cert"),
		model.SAMLKeyNameIDFormat:      r.FormValue("saml_nameid_format"),
		model.SAMLKeyAllowIdPInitiated: r.FormValue("saml_allow_idp_initiated"),
		model.SAMLKeyEncryption:        r.FormValue("saml_encryption"),
	}
}

// TestSSOConfig handles POST /admin/sso/test: it tries the form's settings
// without saving them. It's confirmed like a save, because a test binds with
// the saved sync password and makes the server connect where the form says.
func (h *Handler) TestSSOConfig(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		settingsError(w, r, http.StatusForbidden, "forbidden")
		return
	}
	provider := r.FormValue("provider")
	if _, known := ssoProviderNames[provider]; !known {
		writeError(w, http.StatusBadRequest, "Unknown provider: "+provider)
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), "#sso-"+provider+"-test-error") {
		return
	}
	var checks []model.SSOCheck
	if provider == "ldap" {
		checks = h.Services.SSO.TestLDAP(r.Context(), service.LDAPTest{
			Config:   ssoFormConfig(r, provider),
			Username: r.FormValue("ldap_test_username"),
			Password: r.FormValue("ldap_test_password"),
		})
	} else {
		checks = h.Services.SSO.TestSAML(r.Context(), ssoFormConfig(r, provider), r.FormValue("saml_test_metadata_url"))
	}
	h.render(w, r, fragments.SSOTestResult(checks))
}

// SetSSOEnabled handles POST /api/admin/sso/{provider}/enabled, the switch on
// each provider's card. It's confirmed for the same reason as SaveSSOConfig.
func (h *Handler) SetSSOEnabled(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	provider := chi.URLParam(r, "provider")
	name, known := ssoProviderNames[provider]
	if !known {
		writeError(w, http.StatusNotFound, "unknown SSO provider")
		return
	}
	if !h.confirmAction(w, r, claims.UserID, confirmationFrom(r), "") {
		return
	}

	if err := h.Services.SSO.SetEnabled(r.Context(), provider, r.FormValue("enabled") == "true"); err != nil {
		if errors.Is(err, service.ErrSSOIncomplete) {
			writeError(w, http.StatusUnprocessableEntity, "Save the settings "+name+" sign-in needs before turning it on.")
			return
		}
		slog.Error("set sso enabled", "provider", provider, "error", err)
		writeError(w, http.StatusInternalServerError, "Could not update "+name+". Check the server logs.")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Refresh", "true")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/admin/sso", http.StatusSeeOther)
}

// LDAPLogin handles POST /auth/ldap — accepts form fields username + password.
func (h *Handler) LDAPLogin(w http.ResponseWriter, r *http.Request) {
	username := r.FormValue("username")
	password := r.FormValue("password")
	next := r.FormValue("next")

	if username == "" || password == "" {
		h.render(w, r, pages.Login(view.LoginData{
			BasePage:    basePage(r, h.Services),
			LDAPEnabled: true,
			Error:       "Username and password are required.",
			Next:        next,
		}))
		return
	}

	renderLoginError := func(msg string) {
		ldapEnabled, samlEnabled := h.ssoEnabled(r)
		h.render(w, r, pages.Login(view.LoginData{
			BasePage:    basePage(r, h.Services),
			LDAPEnabled: ldapEnabled,
			SAMLEnabled: samlEnabled,
			Error:       msg,
			Next:        next,
		}))
	}

	user, token, err := h.throttledLogin(r, service.LDAPLoginKey(username), func() (*model.User, string, error) {
		return h.Services.SSO.AuthenticateLDAP(r.Context(), username, password)
	})
	if throttled, ok := loginThrottled(w, err); ok {
		renderLoginError(throttledMessage(throttled))
		return
	}
	if errors.Is(err, service.ErrAccountSuspended) {
		renderLoginError(accountSuspendedMessage)
		return
	}
	if err != nil {
		renderLoginError("LDAP authentication failed. Please check your credentials.")
		return
	}

	if err := h.signIn(w, r, user, token, next); err != nil {
		slog.Error("ldap sign-in failed", "error", err)
		renderLoginError("Internal error")
	}
}

// InitiateSAML handles GET /auth/saml — redirects to the IdP SSO URL.
func (h *Handler) InitiateSAML(w http.ResponseWriter, r *http.Request) {
	ssoURL, bindID, err := h.Services.SSO.SAMLAuthnRequestURL(r.Context(), r.URL.Query().Get("next"), false)
	if err != nil {
		http.Error(w, "SAML not configured", http.StatusServiceUnavailable)
		return
	}
	h.bindSAMLRequest(w, bindID)
	http.Redirect(w, r, ssoURL, http.StatusFound)
}

// SAMLCallback handles POST /auth/saml/callback — receives the IdP response.
func (h *Handler) SAMLCallback(w http.ResponseWriter, r *http.Request) {
	samlResponse := r.FormValue("SAMLResponse")
	if samlResponse == "" {
		http.Error(w, "missing SAMLResponse", http.StatusBadRequest)
		return
	}

	if state, ok := strings.CutPrefix(r.FormValue("RelayState"), samlReauthRelayPrefix); ok {
		h.samlReauthCallback(w, r, samlResponse, state)
		return
	}

	user, token, err := h.Services.SSO.HandleSAMLCallback(r.Context(), samlResponse, service.SAMLCallback{StartedHere: h.startedSAMLRequest(w, r)})
	if err != nil {
		msg := "SAML authentication failed."
		if errors.Is(err, service.ErrAccountSuspended) {
			msg = accountSuspendedMessage
		} else {
			slog.Error("saml callback failed", "error", err)
		}
		ldapEnabled, samlEnabled := h.ssoEnabled(r)
		h.render(w, r, pages.Login(view.LoginData{
			BasePage:    basePage(r, h.Services),
			LDAPEnabled: ldapEnabled,
			SAMLEnabled: samlEnabled,
			Error:       msg,
			Next:        r.FormValue("RelayState"),
		}))
		return
	}

	if err := h.signIn(w, r, user, token, r.FormValue("RelayState")); err != nil {
		slog.Error("saml sign-in failed", "error", err)
		http.Error(w, "failed to sign in", http.StatusInternalServerError)
	}
}

const samlReturnPath = "/auth/saml/return"

// samlReauthCallback finishes StartProviderSignIn for SAML. The IdP posts here
// cross-site, so the session cookie isn't sent; the state names the account,
// and the code goes to whichever browser the IdP authenticated as that account.
func (h *Handler) samlReauthCallback(w http.ResponseWriter, r *http.Request, samlResponse, state string) {
	user, _, err := h.Services.SSO.HandleSAMLCallback(r.Context(), samlResponse, service.SAMLCallback{StartedHere: h.startedSAMLRequest(w, r), Reauth: true})
	if err != nil {
		slog.Warn("saml sign-in to confirm", "error", err)
		h.failProviderSignIn(w, r, samlReturnPath)
		return
	}
	_, code, err := h.Services.Reauth.FinishSAMLSignIn(r.Context(), state, user.ID)
	if err != nil {
		if !errors.Is(err, service.ErrSignInMismatch) {
			slog.Error("saml sign-in to confirm", "user_id", user.ID, "error", err)
		}
		h.failProviderSignIn(w, r, samlReturnPath)
		return
	}
	h.finishProviderSignIn(w, r, code, samlReturnPath)
}

// bindSAMLRequest ties a request to this browser; requestID is empty when the
// instance can't. The IdP's POST is cross-site, so only a SameSite=None cookie comes with it.
func (h *Handler) bindSAMLRequest(w http.ResponseWriter, requestID string) {
	if requestID != "" {
		http.SetCookie(w, samlRequestCookie(requestID, "1", int(service.SAMLRequestTTL.Seconds())))
	}
}

func (h *Handler) startedSAMLRequest(w http.ResponseWriter, r *http.Request) func(string) bool {
	return func(requestID string) bool {
		c := samlRequestCookie(requestID, "", -1)
		if _, err := r.Cookie(c.Name); err != nil {
			return false
		}
		http.SetCookie(w, c)
		return true
	}
}

// One cookie per request, so sign-ins started in two tabs don't overwrite each other.
func samlRequestCookie(requestID, value string, maxAge int) *http.Cookie {
	sum := sha256.Sum256([]byte(requestID))
	return &http.Cookie{
		Name: "cz_saml_" + hex.EncodeToString(sum[:8]), Value: value, Path: "/auth/saml", MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteNoneMode,
	}
}

// SAMLMetadata handles GET /auth/saml/metadata — serves SP metadata XML.
func (h *Handler) SAMLMetadata(w http.ResponseWriter, r *http.Request) {
	xmlStr, err := h.Services.SSO.SAMLMetadataXML(r.Context())
	if err != nil {
		http.Error(w, "SAML not configured", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xmlStr))
}

// ssoEnabled returns whether LDAP and SAML are currently enabled.
func (h *Handler) ssoEnabled(r *http.Request) (ldap, saml bool) {
	if cfg, err := h.Services.SSO.GetConfig(r.Context(), "ldap"); err == nil && cfg != nil {
		ldap = cfg.Enabled
	}
	if cfg, err := h.Services.SSO.GetConfig(r.Context(), "saml"); err == nil && cfg != nil {
		saml = cfg.Enabled
	}
	return
}
