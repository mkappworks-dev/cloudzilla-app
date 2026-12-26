package handler

import (
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageTOTPVerify(w http.ResponseWriter, r *http.Request) {
	next := r.URL.Query().Get("next")
	cookie, err := r.Cookie(totpPendingCookieName)
	if err != nil {
		http.Redirect(w, r, view.WithNext("/login", next), http.StatusSeeOther)
		return
	}
	userID, _, err := h.Services.TOTP.ParsePendingToken(cookie.Value, h.Cfg.Auth.JWTSecret)
	if err != nil {
		http.Redirect(w, r, view.WithNext("/login", next), http.StatusSeeOther)
		return
	}
	h.render(w, r, pages.TOTPVerify(h.totpVerifyData(r, userID, next)))
}

func (h *Handler) totpVerifyData(r *http.Request, userID int64, next string) view.TOTPVerifyPageData {
	return view.TOTPVerifyPageData{BasePage: basePage(r, h.Services), Next: next, PasskeyOrigin: h.passkeyOriginFor(r, userID)}
}
