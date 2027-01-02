package handler

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (h *Handler) RunnerRestoreCache(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.jobTokenAuth(w, r)
	if !ok {
		return
	}
	var req runnerapi.CacheRestoreRequest
	if !decodeRunnerBody(w, r, &req) {
		return
	}
	c, body, err := h.Services.CICache.Restore(r.Context(), tok, req.Key, req.RestoreKeys, req.Version)
	if errors.Is(err, service.ErrCacheNotFound) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		writeCacheError(w, tok, err)
		return
	}
	defer func() { _ = body.Close() }()
	liftDeadlines(w)
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Length", strconv.FormatInt(c.Size, 10))
	w.Header().Set(runnerapi.CacheKeyHeader, url.QueryEscape(c.Key))
	if _, err := io.Copy(w, body); err != nil {
		slog.Warn("cache restore cut short", "job", tok.JobID, "cache", c.ID, "error", err)
	}
}

func (h *Handler) RunnerSaveCache(w http.ResponseWriter, r *http.Request) {
	tok, ok := h.jobTokenAuth(w, r)
	if !ok {
		return
	}
	liftDeadlines(w)
	q := r.URL.Query()
	c, saved, err := h.Services.CICache.Save(r.Context(), tok, q.Get("key"), q.Get("version"), r.ContentLength, r.Body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		err = h.Services.CICache.TooLarge()
	}
	if err != nil {
		writeCacheError(w, tok, err)
		return
	}
	status := http.StatusOK
	if saved {
		status = http.StatusCreated
	}
	writeJSON(w, status, runnerapi.CacheSaveResponse{Saved: saved, Size: c.Size})
}

func writeCacheError(w http.ResponseWriter, tok *service.JobToken, err error) {
	switch {
	case errors.Is(err, service.ErrCacheKey), errors.Is(err, service.ErrCacheVersion):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrCacheFork), errors.Is(err, service.ErrCacheReadOnly):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrCacheOff):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrCacheTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, service.ErrStorageUnconfigured):
		writeError(w, http.StatusServiceUnavailable, "storage is unavailable")
	default:
		slog.Error("ci cache call failed", "job", tok.JobID, "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}
