package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

// Bounds one expand request; "Show all" asks for a whole gap of any size.
const maxExpandGap = 100_000

// CommitDiffExpandFragment expands the diff of a commit, and of a comparison, whose new side is its head commit.
func (h *Handler) CommitDiffExpandFragment(w http.ResponseWriter, r *http.Request) {
	owner, repoName, sha := chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), chi.URLParam(r, "sha")
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	e, dir, ok := parseDiffExpand(w, r)
	if !ok {
		return
	}
	e.Endpoint = view.CommitDiffExpandEndpoint(owner, repoName, sha)
	h.expandDiff(w, r, e, dir, func(ctx context.Context, gap view.DiffGap) ([]service.DiffLine, error) {
		return h.Services.Code.CommitContextLines(ctx, refs, sha, e.Path, e.Blob, e.Language, gap.From, gap.To, gap.Delta)
	})
}

func parseDiffExpand(w http.ResponseWriter, r *http.Request) (e view.DiffExpander, dir string, ok bool) {
	q := r.URL.Query()
	from, errFrom := strconv.Atoi(q.Get("from"))
	to, errTo := strconv.Atoi(q.Get("to"))
	delta, errDelta := strconv.Atoi(q.Get("delta"))
	dir, layout, path, blob := q.Get("dir"), q.Get("layout"), q.Get("path"), q.Get("blob")
	if errFrom != nil || errTo != nil || errDelta != nil || from < 1 || to < from || to-from >= maxExpandGap ||
		(dir != "up" && dir != "down" && dir != "all") || (layout != "unified" && layout != "split") ||
		path == "" || !plumbing.IsHash(blob) {
		writeError(w, http.StatusBadRequest, "invalid expand request")
		return e, "", false
	}
	e = view.DiffExpander{
		Layout:   layout,
		Path:     path,
		Blob:     blob,
		Language: q.Get("lang"),
		Header:   q.Get("header"),
		Gap:      view.DiffGap{From: from, To: to, Delta: delta},
		Detached: q.Get("detached") == "1",
		// Set only by a row that was itself the remainder of a partial click, so its "all" button keeps that key.
		FocusDir: q.Get("fdir"),
	}
	if e.FocusDir != "up" && e.FocusDir != "down" {
		e.FocusDir = ""
	}
	return e, dir, true
}

func (h *Handler) expandDiff(w http.ResponseWriter, r *http.Request, e view.DiffExpander, dir string, read func(context.Context, view.DiffGap) ([]service.DiffLine, error)) {
	r, free := holdDiffSlot(r)
	defer free()
	clicked := e.FocusKey(dir)
	shown, rest := e.Gap.Split(dir)
	lines, err := read(r.Context(), shown)
	switch {
	case errors.Is(err, service.ErrDiffStale):
		writeError(w, http.StatusConflict, "This file changed since the page loaded. Reload to see the latest diff.")
		return
	case errors.Is(err, service.ErrLineRange):
		writeError(w, http.StatusBadRequest, "invalid expand request")
		return
	case errors.Is(err, service.ErrDiffTooLarge):
		writeError(w, http.StatusBadRequest, "This file is too large to expand.")
		return
	case err != nil:
		slog.Warn("diff expand: read lines failed", "path", r.URL.Path, "file", e.Path, "error", err)
		writeError(w, http.StatusNotFound, "file not found")
		return
	}

	data := view.DiffExpansion{Layout: e.Layout, Lines: lines}
	if rest.Len() == 0 {
		data.FocusKey = clicked
	} else {
		e.Gap = rest
		e.FocusDir = ""
		if rest.Len() <= view.DiffExpandStep {
			e.FocusDir = dir
		}
		if dir == "up" {
			e.Detached = true
			data.Above = &e
		} else {
			data.Below = &e
		}
	}
	h.render(w, r, fragments.DiffExpansion(data))
}
