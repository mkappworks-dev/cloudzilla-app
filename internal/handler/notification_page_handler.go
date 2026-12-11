package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

// PageUnsubscribe asks before acting: mail scanners and link previews fetch every URL in a message with GET.
func (h *Handler) PageUnsubscribe(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "token")
	v, err := h.Services.Notification.ParseUnsubscribe(r.Context(), token)
	data := view.UnsubscribeData{BasePage: basePage(r, h.Services), State: view.UnsubscribeConfirm, Token: token, Thread: v.Thread}
	if err != nil {
		data.State, data.Token = view.UnsubscribeInvalid, ""
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
	}
	h.render(w, r, pages.Unsubscribe(data))
}

// Unsubscribe serves both the confirm form and RFC 8058 one-click POSTs from mail providers, which carry no session:
// the signed token is the whole credential, and the route skips CSRF.
func (h *Handler) Unsubscribe(w http.ResponseWriter, r *http.Request) {
	v, err := h.Services.Notification.Unsubscribe(r.Context(), chi.URLParam(r, "token"))
	data := view.UnsubscribeData{BasePage: basePage(r, h.Services), State: view.UnsubscribeDone, Thread: v.Thread}
	switch {
	case errors.Is(err, service.ErrBadUnsubscribeToken):
		data.State = view.UnsubscribeInvalid
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
	case err != nil:
		slog.Error("unsubscribe failed", "user_id", v.UserID, "error", err)
		h.ServerError(w, r)
		return
	}
	h.render(w, r, pages.Unsubscribe(data))
}
