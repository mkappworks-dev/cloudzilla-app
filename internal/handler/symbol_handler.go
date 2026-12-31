package handler

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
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

func (h *Handler) folderSymbols(ctx context.Context, refs service.RefView, repo *model.Repository, ref, dir string) components.SymbolSource {
	if !h.Services.Symbol.EnabledFor(ctx, repo) {
		return components.SymbolSource{}
	}
	commit, _, err := h.Services.Code.ResolveRef(ctx, refs, ref)
	if err != nil {
		return components.SymbolSource{}
	}
	if dir != "" {
		dir += "/"
	}
	return components.SymbolSource{URL: components.SymbolsPath("/"+repo.OwnerName+"/"+repo.Name, commit.Hash.String()), Path: dir, Ref: ref, View: components.SymbolsOnBlob}
}

func (h *Handler) diffSymbols(ctx context.Context, repo *model.Repository, pull int) components.DiffSymbols {
	if !h.Services.Symbol.EnabledFor(ctx, repo) {
		return components.DiffSymbols{}
	}
	base := "/" + repo.OwnerName + "/" + repo.Name
	return components.DiffSymbols{OldRepo: base, NewRepo: base, Pull: pull}
}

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

func (h *Handler) symbolRepo(w http.ResponseWriter, r *http.Request) (*model.Repository, service.RefView, bool) {
	repo, ok := h.readableRepoPage(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return nil, service.RefView{}, false
	}
	if !h.Services.Symbol.EnabledFor(r.Context(), repo) {
		h.NotFound(w, r)
		return nil, service.RefView{}, false
	}
	refs, ok := h.refView(w, r, repo)
	return repo, refs, ok
}

func (h *Handler) mayBuildSymbols(w http.ResponseWriter, r *http.Request, refs service.RefView, repo *model.Repository, sha string) (may, ok bool) {
	if viewerOf(r) != nil {
		return true, true
	}
	may, err := h.visitorMayBuild(r.Context(), refs, repo, sha, r.URL.Query().Get("pull"))
	if err != nil {
		slog.Error("symbols: visitor check", "repo_id", repo.ID, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return false, false
	}
	return may, true
}

func (h *Handler) symbolLimited(w http.ResponseWriter, r *http.Request, err error) bool {
	var limit *service.SymbolLimitError
	if !errors.As(err, &limit) {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(limit.RetryAfter.Seconds()))))
	h.RateLimited(w, r)
	return true
}

func (h *Handler) SymbolSearchFragment(w http.ResponseWriter, r *http.Request) {
	sha := chi.URLParam(r, "sha")
	repo, refs, ok := h.symbolRepo(w, r)
	if !ok {
		return
	}
	mayBuild, ok := h.mayBuildSymbols(w, r, refs, repo, sha)
	if !ok {
		return
	}
	ctx, params := r.Context(), r.URL.Query()
	names, err := h.Services.Symbol.Search(ctx, refs, sha, service.SymbolSearchQuery{Text: params.Get("q"), Path: params.Get("path"), MayBuild: mayBuild, Person: middleware.PersonKey(r)})
	switch {
	case errors.Is(err, service.ErrRefNotFound):
		h.NotFound(w, r)
	case ctx.Err() != nil, h.symbolLimited(w, r, err):
	case errors.Is(err, service.ErrSymbolSearchSlow):
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	case err != nil:
		slog.Error("symbols: search", "repo_id", repo.ID, "commit", sha, "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
	case names == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		h.render(w, r, components.SymbolNames(names))
	}
}

func (h *Handler) SymbolsFragment(w http.ResponseWriter, r *http.Request) {
	sha := chi.URLParam(r, "sha")
	repo, refs, ok := h.symbolRepo(w, r)
	if !ok {
		return
	}
	ctx, params := r.Context(), r.URL.Query()
	q := service.SymbolQuery{Path: params.Get("path"), Name: params.Get("name"), Kind: symbols.Kind(params.Get("kind")), Person: middleware.PersonKey(r)}
	if q.Name == "" || params.Has("line") {
		var lineErr, colErr error
		q.Line, lineErr = strconv.Atoi(params.Get("line"))
		q.Col, colErr = strconv.Atoi(params.Get("col"))
		if lineErr != nil || colErr != nil || q.Line < 1 || q.Col < 0 || q.Path == "" {
			http.Error(w, "a path, line and col, or a name, is required", http.StatusBadRequest)
			return
		}
	}
	if q.MayBuild, ok = h.mayBuildSymbols(w, r, refs, repo, sha); !ok {
		return
	}
	answer, err := h.Services.Symbol.Lookup(ctx, refs, sha, q)
	switch {
	case errors.Is(err, service.ErrRefNotFound):
		h.NotFound(w, r)
		return
	case ctx.Err() != nil, h.symbolLimited(w, r, err):
		return
	case errors.Is(err, symbols.ErrTooLarge):
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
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
	if ref := params.Get("ref"); ref != "" && !results.InDiff() {
		if commit, display, err := h.Services.Code.ResolveRef(ctx, refs, ref); err == nil && commit.Hash.String() == sha {
			results.Ref = display
		}
	}
	h.render(w, r, components.SymbolContent(results))
}
