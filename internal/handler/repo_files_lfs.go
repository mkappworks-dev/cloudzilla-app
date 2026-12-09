package handler

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

// lfsObjectSize is the size of oid when LFS is on and repo links it. A pointer to anything else is shown as text.
func (h *Handler) lfsObjectSize(ctx context.Context, repo *model.Repository, oid string) (int64, bool) {
	size, ok, err := h.Services.LFS.LinkedSize(ctx, repo.ID, oid)
	if err != nil {
		slog.WarnContext(ctx, "lfs lookup failed", "repo_id", repo.ID, "oid", oid, "error", err)
	}
	return size, ok
}

// serveRawLFS answers a raw request for a pointer file with the object it names, reporting false to serve the file
// itself.
func (h *Handler) serveRawLFS(w http.ResponseWriter, r *http.Request, repo *model.Repository, data []byte) bool {
	obj, ok := service.ParseLFSPointer(data)
	if !ok || !h.Services.LFS.Enabled() {
		return false
	}
	if _, linked := h.lfsObjectSize(r.Context(), repo, obj.OID); !linked {
		return false
	}
	rc, size, err := h.Services.LFS.Open(r.Context(), repo, obj.OID)
	if err != nil {
		slog.ErrorContext(r.Context(), "raw lfs open failed", "repo_id", repo.ID, "oid", obj.OID, "error", err)
		http.Error(w, "failed to read file", http.StatusInternalServerError)
		return true
	}
	defer func() { _ = rc.Close() }()
	br := bufio.NewReaderSize(rc, 8000)
	head, _ := br.Peek(8000)
	contentType := "text/plain; charset=utf-8"
	if bytes.IndexByte(head, 0) >= 0 {
		contentType = "application/octet-stream"
	}
	liftDeadlines(w)
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if _, err := io.Copy(w, br); err != nil {
		slog.WarnContext(r.Context(), "raw lfs download interrupted", "oid", obj.OID, "error", err)
	}
	return true
}
