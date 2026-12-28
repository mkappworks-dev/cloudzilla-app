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
	"github.com/mkappworks-dev/cloudzilla-app/internal/symbols"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func (h *Handler) fileSymbols(ctx context.Context, repo *model.Repository, sha, ref, filePath, page string) components.SymbolSource {
	if symbols.Language(filePath) == "" || !h.Services.Symbol.EnabledFor(ctx, repo) {
		return components.SymbolSource{}
	}
	return components.SymbolSource{URL: components.SymbolsPath("/"+repo.OwnerName+"/"+repo.Name, sha), Path: filePath, Ref: ref, View: page}
}

func (h *Handler) diffSymbols(ctx context.Context, repo *model.Repository, pull int) components.DiffSymbols {
	if !h.Services.Symbol.EnabledFor(ctx, repo) {
		return components.DiffSymbols{}
	}
	base := "/" + repo.OwnerName + "/" + repo.Name
	return components.DiffSymbols{OldRepo: base, NewRepo: base, Pull: pull}
}

// visitorMayBuild lets somebody signed out have a commit read only where the number of such commits is bounded.
func (h *Handler) visitorMayBuild(ctx context.Context, refs service.RefView, repo *model.Repository, sha, pullNumber string) (bool, error) {
	if ok, err := h.Services.Symbol.VisitorMayBuild(ctx, refs, sha); ok || err != nil {
		return ok, err
	}
	number, err := strconv.Atoi(pullNumber)
	if err != nil {
		return false, nil
	}
	pull, err := h.Services.Pull.Get(ctx, repo.OwnerName, repo.Name, number, nil)
	if err != nil || pull.State != model.PRStateOpen {
		return false, nil
	}
	from, to, err := h.Services.Code.PullSides(ctx, refs, pull.BaseBranch, pull.HeadRef())
	return err == nil && (sha == from || sha == to), nil
}

// SymbolsFragment answers 204 when there is no name at the place asked for.
func (h *Handler) SymbolsFragment(w http.ResponseWriter, r *http.Request) {
	owner, repoName, sha := chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), chi.URLParam(r, "sha")
	repo, ok := h.readableRepoPage(w, r, owner, repoName)
	if !ok {
		return
	}
	if !h.Services.Symbol.EnabledFor(r.Context(), repo) {
		h.NotFound(w, r)
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ctx, params := r.Context(), r.URL.Query()
	q := service.SymbolQuery{Path: params.Get("path"), Name: params.Get("name"), MayBuild: viewerOf(r) != nil}
	if q.Name == "" || params.Has("line") {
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
		if q.MayBuild, err = h.visitorMayBuild(ctx, refs, repo, sha, params.Get("pull")); err != nil {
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
