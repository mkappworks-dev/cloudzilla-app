package handler

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// RawCommitPatch handles GET /{owner}/{repo}/commit/{sha}.patch and .diff: the commit's first-parent diff as a mail
// for `git am`, or as a plain diff. Sandboxed like RawFile, since a patch carries the repository's file contents.
func (h *Handler) RawCommitPatch(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	sha := chi.URLParam(r, "sha")
	format, ext := service.PatchFormatMail, ".patch"
	if strings.HasSuffix(r.URL.Path, ".diff") {
		format, ext = service.PatchFormatDiff, ".diff"
	}

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil || !h.Services.Repo.CanRead(r.Context(), repo, viewerOf(r)) {
		h.NotFound(w, r)
		return
	}

	liftDeadlines(w)
	out := &patchResponse{ResponseWriter: w, filename: repoName + "-" + shortSHA(sha) + ext}
	err = h.Services.Code.WriteCommitPatch(r.Context(), owner, repoName, sha, format, out)
	switch {
	case err == nil:
	case out.started:
		slog.Error("commit patch stream failed", "owner", owner, "repo", repoName, "sha", sha, "error", err)
	case errors.Is(err, service.ErrRefNotFound):
		h.NotFound(w, r)
	case errors.Is(err, service.ErrPatchTooLarge):
		http.Error(w, "This commit is too large to download as a patch. Fetch it with git instead.", http.StatusRequestEntityTooLarge)
	default:
		slog.Error("commit patch failed", "owner", owner, "repo", repoName, "sha", sha, "error", err)
		http.Error(w, "failed to build patch", http.StatusInternalServerError)
	}
}

// patchResponse sets the download headers on the first write, so a commit that turns out to be missing still gets
// a plain 404.
type patchResponse struct {
	http.ResponseWriter
	filename string
	started  bool
}

func (p *patchResponse) Write(b []byte) (int, error) {
	if !p.started {
		p.started = true
		h := p.Header()
		h.Set("Content-Type", "text/plain; charset=utf-8")
		h.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", p.filename))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	}
	return p.ResponseWriter.Write(b)
}
