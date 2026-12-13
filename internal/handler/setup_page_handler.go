package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageSetup(w http.ResponseWriter, r *http.Request) {
	if h.Services.SiteSetting.IsSetupComplete(r.Context()) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	h.render(w, r, pages.Setup(view.SetupData{AskContact: !h.Services.PasswordReset.Available()}))
}

func (h *Handler) PageSetupSubmit(w http.ResponseWriter, r *http.Request) {
	if h.Services.SiteSetting.IsSetupComplete(r.Context()) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}

	ask := !h.Services.PasswordReset.Available()
	username := r.FormValue("username")
	email := r.FormValue("email")
	password := r.FormValue("password")

	if username == "" || email == "" || password == "" {
		h.render(w, r, pages.Setup(view.SetupData{AskContact: ask, Error: "All fields are required"}))
		return
	}
	if msg := passwordLengthMessage(password); msg != "" {
		h.render(w, r, pages.Setup(view.SetupData{AskContact: ask, Error: msg}))
		return
	}

	contact := ""
	if ask {
		contact = strings.TrimSpace(r.FormValue("recovery_contact"))
		if contact != "" && service.RecoveryContactHref(contact) == "" {
			h.render(w, r, pages.Setup(view.SetupData{AskContact: ask, Error: "Enter an email address or an http(s) URL for the recovery contact, or leave it empty."}))
			return
		}
	}

	_, err := h.Services.User.CreateSuperadmin(r.Context(), username, email, password)
	if errors.Is(err, service.ErrInvalidOwnerName) {
		h.render(w, r, pages.Setup(view.SetupData{AskContact: ask, Error: invalidUsernameMessage}))
		return
	}
	if err != nil {
		slog.Error("setup: create superadmin failed", "error", err)
		h.render(w, r, pages.Setup(view.SetupData{AskContact: ask, Error: "Could not create the admin account. Check the server logs."}))
		return
	}

	if contact != "" {
		if err := h.Services.SiteSetting.SetRecoveryContact(r.Context(), contact); err != nil {
			slog.Error("setup: save recovery contact failed", "error", err)
		}
	}

	_, token, err := h.Services.User.Authenticate(r.Context(), email, password)
	if err != nil {
		h.render(w, r, pages.Setup(view.SetupData{AskContact: ask, Error: "Account created but login failed"}))
		return
	}

	h.setAuthCookie(w, token)

	http.Redirect(w, r, "/", http.StatusSeeOther)
}
