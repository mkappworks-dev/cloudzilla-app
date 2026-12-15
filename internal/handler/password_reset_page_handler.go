package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// PageForgotPassword handles GET /auth/password/forgot.
func (h *Handler) PageForgotPassword(w http.ResponseWriter, r *http.Request) {
	data := view.ForgotPasswordData{
		BasePage:  basePage(r, h.Services),
		Available: h.Services.PasswordReset.Available(),
	}
	if !data.Available {
		c := h.authContact(r.Context())
		data.Admins = h.Services.PasswordReset.AdminContacts(r.Context())
		data.Contact, data.ContactHref = c.Contact, c.Href
	}
	h.render(w, r, pages.ForgotPassword(data))
}

// authContact is the instance's published recovery contact. It never names administrators: the dead-link pages that
// use it answer any token to anyone, so listing accounts there would be an open directory of superadmins.
func (h *Handler) authContact(ctx context.Context) view.AuthContact {
	contact := h.Services.SiteSetting.RecoveryContact(ctx)
	return view.AuthContact{
		Contact: contact,
		Href:    service.RecoveryContactHref(contact),
	}
}

// PageResetPassword handles GET /auth/password/reset/{token}. It only checks
// the link: mail scanners fetch links, and a GET that spent it would leave a dead one.
func (h *Handler) PageResetPassword(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	link, err := h.Services.PasswordReset.Check(r.Context(), token)
	if err != nil {
		slog.Error("check password reset link", "error", err)
		h.ServerError(w, r)
		return
	}
	h.renderResetPassword(w, r, view.ResetPasswordData{Link: link}, http.StatusOK)
}
