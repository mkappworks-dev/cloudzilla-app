package handler

import (
	"net/http"
	"strings"
)

// Sends an action taken on an admin list back to that list. The routes are shared with the owner's own settings pages,
// which send no return_to.
func adminReturn(r *http.Request, fallback string) string {
	to := safeNextPath(r.FormValue("return_to"))
	path, _, _ := strings.Cut(to, "?")
	if path != "/admin/repositories" && path != "/admin/organizations" {
		return fallback
	}
	return to
}

func redirectAfterAction(w http.ResponseWriter, r *http.Request, to string) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", to)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}
