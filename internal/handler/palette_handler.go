package handler

import (
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

// PaletteResults serves the server rows of the ⌘K palette. A scope the viewer cannot read answers like a missing
// one: the 404 must not tell a private repository from an absent one.
func (h *Handler) PaletteResults(w http.ResponseWriter, r *http.Request) {
	// The same URL answers differently per viewer; a shared cache must not replay it.
	w.Header().Set("Cache-Control", "private, no-store")

	q := r.URL.Query()
	scope, ok := h.paletteScope(r, q.Get("owner"), q.Get("repo"))
	if !ok {
		http.NotFound(w, r)
		return
	}

	mode := service.PaletteModeDefault
	switch q.Get("mode") {
	case "issues":
		mode = service.PaletteModeIssues
	case "people":
		mode = service.PaletteModePeople
	}

	res, _ := h.Services.Search.Palette(r.Context(), q.Get("q"), mode, scope, viewerOf(r))

	keys := make(map[string]string, len(res.People))
	for _, p := range res.People {
		keys[p.Name] = p.AvatarKey
	}
	h.render(w, withKnownAvatars(r, keys), fragments.PaletteResults(res, scope.Repo != ""))
}

// paletteScope resolves the owner and repo parameters to canonical names, or reports that the scope is unusable.
func (h *Handler) paletteScope(r *http.Request, owner, repoName string) (service.PaletteScope, bool) {
	ctx := r.Context()
	switch {
	case owner == "" && repoName == "":
		return service.PaletteScope{}, true
	case owner == "":
		return service.PaletteScope{}, false
	case repoName != "":
		repo, err := h.Services.Repo.Get(ctx, owner, repoName)
		if err != nil || !h.Services.Repo.CanRead(ctx, repo, viewerOf(r)) {
			return service.PaletteScope{}, false
		}
		return service.PaletteScope{Owner: repo.OwnerName, Repo: repo.Name}, true
	}
	if u, err := h.Services.User.GetByUsername(ctx, owner); err == nil {
		return service.PaletteScope{Owner: u.Username}, true
	}
	if o, err := h.Services.Org.Get(ctx, owner); err == nil {
		return service.PaletteScope{Owner: o.Name}, true
	}
	return service.PaletteScope{}, false
}
