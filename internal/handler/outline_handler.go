package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

var renderedHeading = regexp.MustCompile(`<h[1-6] id="`)

func fileOutline(r *http.Request, names components.SymbolSource, repo *model.Repository, sha, markdownHTML string) components.OutlineSource {
	o := components.OutlineSource{Open: cookieOn(r, outlineCookie)}
	switch {
	case names.URL != "":
		o.Shown = true
		o.URL = "/" + repo.OwnerName + "/" + repo.Name + "/outline/" + sha + "?path=" + url.QueryEscape(names.Path)
	case renderedHeading.MatchString(markdownHTML):
		o.Shown = true
	}
	return o
}

func (h *Handler) OutlineFragment(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.readableRepoPage(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	ctx := r.Context()
	if !h.Services.Symbol.EnabledFor(ctx, repo) {
		h.NotFound(w, r)
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	sha, path := chi.URLParam(r, "sha"), r.URL.Query().Get("path")
	outline, err := h.Services.Symbol.Outline(ctx, refs, sha, path, middleware.PersonKey(r))
	switch {
	case err == nil:
		h.render(w, r, components.Outline(outline))
	case errors.Is(err, service.ErrRefNotFound), errors.Is(err, object.ErrFileNotFound):
		h.NotFound(w, r)
	case errors.Is(err, symbols.ErrTooLarge):
		h.render(w, r, components.OutlineMissing(components.OutlineTooLarge))
	case symbols.Skipped(err):
		h.render(w, r, components.OutlineMissing(components.OutlineUnreadable))
	case ctx.Err() != nil, h.symbolLimited(w, r, err):
	case errors.Is(err, service.ErrOutlineBusy):
		w.Header().Set("Retry-After", "5")
		http.Error(w, "too many outlines are waiting", http.StatusServiceUnavailable)
	default:
		slog.Error("outline", "repo_id", repo.ID, "commit", sha, "path", path, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}
