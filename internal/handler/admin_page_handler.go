package handler

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageAdminSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || !claims.IsSuperadmin {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	settings, _ := h.Services.SiteSetting.GetAll(r.Context())
	if settings == nil {
		settings = []model.SiteSetting{}
	}

	invitations, _ := h.Services.Invitation.List(r.Context())
	if invitations == nil {
		invitations = []model.Invitation{}
	}

	signingKey, err := h.signingKeyData(r.Context())
	if err != nil {
		slog.Error("admin settings: instance signing key", "error", err)
	}

	elsewhere, oldHosts, err := h.Services.Passkey.MadeElsewhere(r.Context())
	if err != nil {
		slog.Error("admin settings: passkeys for other hostnames", "error", err)
	}
	var badBaseURL string
	if !h.Services.Passkey.Available() {
		badBaseURL = h.Cfg.Server.BaseURL
	}

	h.render(w, r, pages.AdminSettings(view.AdminSettingsData{
		BadBaseURL: badBaseURL, PasskeysElsewhere: elsewhere, PasskeyOldHosts: oldHosts, PasskeyHost: h.Services.Passkey.Host(),
		BasePage:             basePage(r, h.Services),
		Settings:             settings,
		CodeNavigationLocked: !h.Services.Symbol.Configured(),
		Invitations:          invitations,
		Terms:                h.Services.SiteSetting.Terms(r.Context()),
		RecoveryContact:      h.Services.SiteSetting.RecoveryContact(r.Context()),
		RecoveryGap:          h.recoveryGap(r.Context()),
		Confirm:              h.confirmFactors(r, claims.UserID),
		SigningKey:           signingKey,
	}))
}

func (h *Handler) recoveryGap(ctx context.Context) bool {
	return !h.Services.PasswordReset.Available() && h.Services.SiteSetting.RecoveryContact(ctx) == ""
}

// On a failed read the section still renders, as if no key existed.
func (h *Handler) signingKeyData(ctx context.Context) (view.AdminSigningKeyFragData, error) {
	st, err := h.Services.InstanceSigner.State(ctx)
	if err != nil {
		return view.AdminSigningKeyFragData{Sealable: h.Services.Secrets != nil}, err
	}
	data := view.AdminSigningKeyFragData{Sealable: st.Sealable, Unreadable: st.Unreadable}
	if st.Key != nil {
		data.HasKey, data.Fingerprint, data.PublicKey, data.CreatedAt = true, st.Key.Fingerprint, st.Key.PublicKey, st.Key.CreatedAt
	}
	return data, nil
}

func (h *Handler) PageAdminMirrors(w http.ResponseWriter, r *http.Request) {
	mirrors, err := h.Services.Mirror.ListAll(r.Context())
	if err != nil {
		slog.Error("admin mirrors: list failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	now := time.Now()
	rows := make([]view.AdminMirrorRow, 0, len(mirrors))
	for _, m := range mirrors {
		rows = append(rows, view.AdminMirrorRow{
			Owner: m.OwnerName, Repo: m.RepoName, RemoteURL: m.RemoteURL, Interval: m.Interval,
			LastSyncAt: m.LastSyncAt, LastSuccessAt: m.LastSuccessAt, NextSyncAt: m.NextSyncAt,
			LastError: m.LastError, ConsecutiveFailures: m.ConsecutiveFailures,
			Syncing: m.LeaseUntil != nil && m.LeaseUntil.After(now),
		})
	}
	h.render(w, r, pages.AdminMirrors(view.AdminMirrorsData{
		BasePage:    basePage(r, h.Services),
		Mirrors:     rows,
		SyncEnabled: h.Services.Mirror.Enabled(),
	}))
}
