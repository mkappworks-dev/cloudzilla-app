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

func (h *Handler) PageForgotPassword(w http.ResponseWriter, r *http.Request) {
	data := view.ForgotPasswordData{
		BasePage:  basePage(r, h.Services),
		Available: h.Services.PasswordReset.Available(),
	}
	if !data.Available {
		data.Help = h.authContact(r.Context())
	}
	h.render(w, r, pages.ForgotPassword(data))
}

// The dead-link pages answer any token to anyone, so administrators are listed only while email is off, when the public
// forgot-password page already names them.
func (h *Handler) authContact(ctx context.Context) view.AuthContact {
	contact := h.Services.SiteSetting.RecoveryContact(ctx)
	c := view.AuthContact{Contact: contact, Href: service.RecoveryContactHref(contact)}
	if c.Href == "" && !h.Services.PasswordReset.Available() {
		c.Admins = h.Services.PasswordReset.AdminContacts(ctx)
	}
	return c
}

// Only checks the link: mail scanners fetch links, and a GET that spent it would leave a dead one.
func (h *Handler) PageResetPassword(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	link, err := h.Services.PasswordReset.Check(r.Context(), token)
	if err != nil {
		slog.Error("check password reset link", "error", err)
		h.ServerError(w, r)
		return
	}
	h.renderResetPassword(w, r, h.resetPasswordData(r, link, token), http.StatusOK)
}
