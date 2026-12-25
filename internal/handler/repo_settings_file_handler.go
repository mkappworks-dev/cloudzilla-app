package handler

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (h *Handler) ExportRepoSettings(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	scope := service.SettingsFileScope(r.URL.Query().Get("only"))
	if !scope.Valid() {
		http.Error(w, "only must be branches", http.StatusBadRequest)
		return
	}
	name, data, err := h.Services.RepoSettingsFile.Export(r.Context(), repo, userID, scope)
	if err != nil {
		slog.Error("settings: export failed", "repo_id", repo.ID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "application/json; charset=utf-8")
	hd.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
