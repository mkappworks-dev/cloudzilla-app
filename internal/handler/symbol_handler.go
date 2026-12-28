package handler

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func symbolsURL(owner, repoName, sha string) string {
	return "/" + owner + "/" + repoName + "/symbols/" + sha
}

func (h *Handler) fileSymbols(owner, repoName, sha, ref, filePath, page string) components.SymbolSource {
	if !h.Services.Symbol.Reads(filePath) {
		return components.SymbolSource{}
	}
	return components.SymbolSource{URL: symbolsURL(owner, repoName, sha), Path: filePath, Ref: ref, View: page}
}

// SymbolsFragment answers 204 when there is no name at the place asked for.
func (h *Handler) SymbolsFragment(w http.ResponseWriter, r *http.Request) {
	if !h.Services.Symbol.Enabled() {
		h.NotFound(w, r)
		return
	}
	owner, repoName, sha := chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), chi.URLParam(r, "sha")
	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ctx, params := r.Context(), r.URL.Query()
	q := service.SymbolQuery{Path: params.Get("path"), Name: params.Get("name"), MayBuild: viewerOf(r) != nil}
	if q.Name == "" {
		var lineErr, colErr error
		q.Line, lineErr = strconv.Atoi(params.Get("line"))
		q.Col, colErr = strconv.Atoi(params.Get("col"))
		if lineErr != nil || colErr != nil || q.Line < 1 || q.Col < 0 || q.Path == "" {
			http.Error(w, "a path, line and col, or a name, is required", http.StatusBadRequest)
			return
		}
	}
	if !q.MayBuild {
		var err error
		if q.MayBuild, err = h.Services.Symbol.VisitorMayBuild(ctx, refs, sha); err != nil {
			slog.Error("symbols: visitor check", "repo_id", repo.ID, "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	answer, err := h.Services.Symbol.Lookup(ctx, refs, sha, q)
	switch {
	case errors.Is(err, service.ErrRefNotFound):
		h.NotFound(w, r)
		return
	case ctx.Err() != nil:
		return
	case err != nil:
		slog.Error("symbols: lookup", "repo_id", repo.ID, "commit", sha, "path", q.Path, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	case answer.Name == "":
		w.WriteHeader(http.StatusNoContent)
		return
	}
	results := components.SymbolResults{
		SymbolAnswer: answer, Owner: repo.OwnerName, RepoName: repo.Name, Commit: sha, Ref: sha, Path: q.Path,
		View: params.Get("view"), Old: params.Has("old"),
	}
	// A branch that moved since the page was opened has other lines, so then the links keep to the commit.
	if ref := params.Get("ref"); ref != "" && !results.InDiff() {
		if commit, display, err := h.Services.Code.ResolveRef(ctx, refs, ref); err == nil && commit.Hash.String() == sha {
			results.Ref = display
		}
	}
	h.render(w, r, components.SymbolContent(results))
}
