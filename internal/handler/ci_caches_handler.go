package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

const recentCaches = 50

func (h *Handler) settingsCICaches(ctx context.Context, repo *model.Repository) *view.CICaches {
	if !h.Cfg.CI.Enabled {
		return nil
	}
	use, recent, err := h.Services.CICache.Listing(ctx, repo.ID, recentCaches)
	if err != nil {
		slog.Warn("settings: caches unavailable", "repo_id", repo.ID, "error", err)
		return nil
	}
	path := "/" + repo.OwnerName + "/" + repo.Name
	return &view.CICaches{
		Base: path + "/settings", RepoPath: path, Use: use, Recent: recent,
		Cap: h.Services.CICache.RepoCap(), Retention: h.Services.CICache.Retention(),
	}
}

func (h *Handler) DeleteCICache(w http.ResponseWriter, r *http.Request) {
	h.deleteCaches(w, r, func(ctx context.Context, repoID int64) error {
		id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
		if err != nil {
			return service.ErrCacheNotFound
		}
		return h.Services.CICache.Delete(ctx, repoID, id)
	})
}

func (h *Handler) DeleteCICaches(w http.ResponseWriter, r *http.Request) {
	h.deleteCaches(w, r, h.Services.CICache.DeleteForRepo)
}

func (h *Handler) deleteCaches(w http.ResponseWriter, r *http.Request, del func(ctx context.Context, repoID int64) error) {
	repo, _, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	if err := del(r.Context(), repo.ID); errors.Is(err, service.ErrCacheNotFound) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		slog.Error("settings: delete ci cache failed", "repo_id", repo.ID, "error", err)
		settingsError(w, r, http.StatusInternalServerError, "failed to delete the cache")
		return
	}
	d := h.settingsCICaches(r.Context(), repo)
	if d == nil {
		http.NotFound(w, r)
		return
	}
	h.render(w, r, fragments.CICachesCard(*d))
}
