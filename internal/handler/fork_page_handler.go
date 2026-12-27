package handler

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageForkRepo(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		h.Unauthorized(w, r)
		return
	}
	ctx := r.Context()
	repo, ok := h.readableRepo(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	me := view.ForkOwner{Name: claims.Username}
	if strings.EqualFold(claims.Username, repo.OwnerName) {
		me.DisabledReason = "Owns this repository"
	}
	owners := []view.ForkOwner{me}
	orgs, err := h.Services.Org.ListOwnedByUser(ctx, claims.UserID)
	if err != nil {
		slog.Error("fork page: list owned orgs", "user_id", claims.UserID, "error", err)
	}
	for _, o := range orgs {
		if !strings.EqualFold(o.Name, repo.OwnerName) {
			owners = append(owners, view.ForkOwner{Name: o.Name})
		}
	}

	forks, err := h.Services.Repo.ForksOwnedBy(ctx, repo.ID, claims.UserID)
	if err != nil {
		slog.Error("fork page: list existing forks", "repo_id", repo.ID, "error", err)
	}
	existing := make([]view.RepoRef, 0, len(forks))
	for _, f := range forks {
		existing = append(existing, view.RepoRef{Name: f.OwnerName + "/" + f.Name, Path: "/" + f.OwnerName + "/" + f.Name})
	}

	var defaultBranch string
	if h.Services.Code.HasBranch(ctx, refs, repo.DefaultBranch) {
		defaultBranch = repo.DefaultBranch
	}

	h.render(w, r, pages.RepoFork(view.RepoForkData{
		BasePage:      basePage(r, h.Services),
		SourceOwner:   repo.OwnerName,
		SourceName:    repo.Name,
		Description:   repo.Description,
		Private:       repo.Private,
		DefaultBranch: defaultBranch,
		Owners:        owners,
		ExistingForks: existing,
	}))
}
