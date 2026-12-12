package handler

import (
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (h *Handler) UpdateNotificationSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	prefs := model.NotificationPrefs{
		EmailNotifications: r.FormValue("email_notifications") == "on",
		EmailDigest:        r.FormValue("email_digest"),
		NotifyPRReview:     r.FormValue("notify_pr_review") == "on",
		NotifyMention:      r.FormValue("notify_mention") == "on",
		NotifyRunFailures:  r.FormValue("notify_run_failures") == "on",
	}
	if err := h.Services.User.UpdateNotificationPrefs(r.Context(), claims.UserID, prefs); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update preferences")
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/settings#notifications", http.StatusSeeOther)
}

func (h *Handler) UpdateEmailSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	keep := r.FormValue("keep_email_private") == "on"
	if err := h.Services.User.UpdateKeepEmailPrivate(r.Context(), claims.UserID, keep); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update email settings")
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/settings#email", http.StatusSeeOther)
}

func (h *Handler) UpdateKeyboardSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	if err := h.Services.User.UpdateKeyboardShortcuts(r.Context(), claims.UserID, r.FormValue("keyboard_shortcuts") == "on"); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update preferences")
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/settings#keyboard", http.StatusSeeOther)
}

func (h *Handler) UpdateAppearanceSettings(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "bad request")
		return
	}
	if err := h.Services.User.UpdateCodeThemes(r.Context(), claims.UserID, r.FormValue("code_theme_light"), r.FormValue("code_theme_dark")); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update preferences")
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, "/settings#appearance", http.StatusSeeOther)
}
