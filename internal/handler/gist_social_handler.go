package handler

import (
	"archive/zip"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/markdown"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

func (h *Handler) readableGist(w http.ResponseWriter, r *http.Request, viewerID int64) (*model.Gist, []model.GistFile, bool) {
	g, files, err := h.Services.Gist.GetReadable(r.Context(), chi.URLParam(r, "id"), viewerID)
	if errors.Is(err, service.ErrGistNotFound) {
		h.NotFound(w, r)
		return nil, nil, false
	}
	if err != nil {
		slog.Error("gist: load failed", "gist_id", chi.URLParam(r, "id"), "error", err)
		h.ServerError(w, r)
		return nil, nil, false
	}
	return g, files, true
}

func writeGistError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrGistNotFound):
		writeError(w, http.StatusNotFound, "gist not found")
	case errors.Is(err, service.ErrGistForkOwn):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrGistCommentEmpty), errors.Is(err, service.ErrGistCommentLong):
		writeFieldError(w, http.StatusBadRequest, "body", err.Error())
	default:
		slog.Error("gist: request failed", "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

// StarGist handles POST /api/gists/{id}/star.
func (h *Handler) StarGist(w http.ResponseWriter, r *http.Request) { h.setGistStar(w, r, true) }

// UnstarGist handles DELETE /api/gists/{id}/star.
func (h *Handler) UnstarGist(w http.ResponseWriter, r *http.Request) { h.setGistStar(w, r, false) }

func (h *Handler) setGistStar(w http.ResponseWriter, r *http.Request, starred bool) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id := chi.URLParam(r, "id")
	social, err := h.Services.Gist.SetStar(r.Context(), id, claims.UserID, starred)
	if err != nil {
		writeGistError(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		h.render(w, r, fragments.GistStarButton(view.GistStarData{GistID: id, LoggedIn: true, Social: social}))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"starred": social.Starred, "stars": social.Stars})
}

// ForkGist handles POST /api/gists/{id}/fork.
func (h *Handler) ForkGist(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	fork, err := h.Services.Gist.Fork(r.Context(), chi.URLParam(r, "id"), claims.UserID, claims.Username)
	if err != nil {
		writeGistError(w, r, err)
		return
	}
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/gists/"+fork.ID)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusCreated, fork)
}

func (h *Handler) renderGistComment(r *http.Request, c model.GistComment) view.RenderedComment {
	return view.RenderedComment{
		Comment:  model.Comment{ID: c.ID, AuthorID: c.AuthorID, AuthorName: c.AuthorName, Body: c.Body, CreatedAt: c.CreatedAt},
		BodyHTML: h.renderMentionsHTML(r, markdown.RenderCtx(r.Context(), c.Body)),
	}
}

// CreateGistComment handles POST /api/gists/{id}/comments.
func (h *Handler) CreateGistComment(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	c, err := h.Services.Gist.Comment(r.Context(), chi.URLParam(r, "id"), claims.UserID, claims.Username, r.PostFormValue("body"))
	if err != nil {
		writeGistError(w, r, err)
		return
	}
	hxRequest := r.Header.Get("HX-Request") == "true"
	if !hxRequest && isFormEncoded(r) {
		http.Redirect(w, r, "/gists/"+c.GistID+"#comment-"+strconv.FormatInt(c.ID, 10), http.StatusSeeOther)
		return
	}
	if hxRequest {
		h.render(w, h.withAvatars(r, c.AuthorName), fragments.Comment(view.CommentFragData{Comment: h.renderGistComment(r, *c)}))
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func viewerIDOf(r *http.Request) int64 {
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		return claims.UserID
	}
	return 0
}

// RawGistFile serves one gist file as sandboxed text, so an uploaded .html or .svg can't run on the forge's origin.
func (h *Handler) RawGistFile(w http.ResponseWriter, r *http.Request) {
	_, files, ok := h.readableGist(w, r, viewerIDOf(r))
	if !ok {
		return
	}
	name := unescapeRouted(r, chi.URLParam(r, "*"))
	for _, f := range files {
		if f.Filename != name {
			continue
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Length", strconv.Itoa(len(f.Content)))
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		_, _ = io.WriteString(w, f.Content)
		return
	}
	h.NotFound(w, r)
}

// GistArchive serves a gist's files as a zip.
func (h *Handler) GistArchive(w http.ResponseWriter, r *http.Request) {
	g, files, ok := h.readableGist(w, r, viewerIDOf(r))
	if !ok {
		return
	}
	liftDeadlines(w)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="gist-`+g.ID+`.zip"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	zw := zip.NewWriter(w)
	seen := map[string]bool{}
	for _, f := range files {
		name := zipEntryName(f.Filename, seen)
		entry, err := zw.Create(name)
		if err == nil {
			_, err = io.WriteString(entry, f.Content)
		}
		if err != nil {
			slog.Warn("gist archive: write failed", "gist_id", g.ID, "error", err)
			return
		}
	}
	if err := zw.Close(); err != nil {
		slog.Warn("gist archive: close failed", "gist_id", g.ID, "error", err)
	}
}

// zipEntryName keeps a stored filename from escaping the extraction directory: gist filenames are free text.
func zipEntryName(filename string, seen map[string]bool) string {
	name := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(filename, `\`, "/")), "/")
	if name == "" {
		name = "file"
	}
	unique := name
	for i := 2; seen[unique]; i++ {
		unique = strconv.Itoa(i) + "-" + name
	}
	seen[unique] = true
	return unique
}
