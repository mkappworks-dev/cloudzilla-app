package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

const lfsMediaType = "application/vnd.git-lfs+json"

type lfsBatchRequest struct {
	Operation string              `json:"operation"`
	Transfers []string            `json:"transfers"`
	Objects   []service.LFSObject `json:"objects"`
	HashAlgo  string              `json:"hash_algo"`
}

type lfsAction struct {
	Href      string            `json:"href"`
	Header    map[string]string `json:"header,omitempty"`
	ExpiresIn int               `json:"expires_in,omitempty"`
}

type lfsObjectError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type lfsObjectResponse struct {
	service.LFSObject
	Authenticated bool                 `json:"authenticated,omitempty"`
	Actions       map[string]lfsAction `json:"actions,omitempty"`
	Error         *lfsObjectError      `json:"error,omitempty"`
}

type lfsBatchResponse struct {
	Transfer string              `json:"transfer"`
	Objects  []lfsObjectResponse `json:"objects"`
}

func writeLFSError(w http.ResponseWriter, status int, message string) {
	if status == http.StatusUnauthorized {
		w.Header().Set("LFS-Authenticate", `Basic realm="Git LFS"`)
		w.Header().Set("WWW-Authenticate", `Basic realm="Git LFS"`)
	}
	writeJSONAs(w, status, lfsMediaType, map[string]string{"message": message})
}

func (h *Handler) writeLFSFailure(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, service.ErrQuotaReached):
		writeLFSError(w, http.StatusInsufficientStorage, err.Error())
	case errors.Is(err, service.ErrLFSUnauthenticated), errors.Is(err, service.ErrLFSToken):
		writeLFSError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, service.ErrLFSNotFound):
		writeLFSError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrLFSForbidden):
		writeLFSError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrRepoArchived), errors.Is(err, service.ErrRepoMirror):
		writeLFSError(w, http.StatusForbidden, service.PushRefusal(err))
	case errors.Is(err, service.ErrLFSObjectTooLarge):
		writeLFSError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, service.ErrLFSDigest):
		writeLFSError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		slog.ErrorContext(r.Context(), "lfs request failed", "error", err, "path", r.URL.Path)
		writeLFSError(w, http.StatusInternalServerError, "internal error")
	}
}

// LFSNotFound answers the LFS endpoints this server does not have.
func (h *Handler) LFSNotFound(w http.ResponseWriter, _ *http.Request) {
	writeLFSError(w, http.StatusNotFound, "not found")
}

// lfsRequest resolves the repository and who is asking, and reports false after answering a request it refused.
// operation is what the request needs; a deploy key or user is authorized for it here.
func (h *Handler) lfsRequest(w http.ResponseWriter, r *http.Request, operation string) (*model.Repository, service.LFSPrincipal, bool) {
	var p service.LFSPrincipal
	if !h.Services.LFS.Enabled() {
		h.LFSNotFound(w, r)
		return nil, p, false
	}
	owner, name := chi.URLParam(r, "owner"), strings.TrimSuffix(chi.URLParam(r, "repo"), ".git")
	if !validGitName(owner) || !validGitName(name) {
		writeLFSError(w, http.StatusNotFound, "repository not found")
		return nil, p, false
	}

	var claims *service.LFSClaims
	var gu *gitUser
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "LFS "); ok {
		var err error
		if claims, err = h.Services.LFS.VerifyToken(token); err != nil {
			h.writeLFSFailure(w, r, err)
			return nil, p, false
		}
		p = claims.Principal
	} else {
		var err error
		if gu, err = h.resolveGitUser(r); err != nil {
			writeLFSError(w, http.StatusForbidden, err.Error())
			return nil, p, false
		}
		if _, _, basic := r.BasicAuth(); gu == nil && basic {
			writeLFSError(w, http.StatusUnauthorized, "use a personal access token as the password")
			return nil, p, false
		}
		if gu != nil {
			p.UserID = gu.ID
			if len(gu.Targets) > 0 && !model.TargetsCover(gu.Targets, owner, name) {
				writeLFSError(w, http.StatusForbidden, "this token is not allowed for this repository")
				return nil, p, false
			}
			if operation == service.LFSUpload && gu.ReadOnly {
				writeLFSError(w, http.StatusForbidden, "this token lacks the repo:write scope")
				return nil, p, false
			}
		}
	}

	ctx := r.Context()
	repo, err := h.Services.Repo.Get(ctx, owner, name)
	if err != nil {
		var uid *int64
		if p.UserID != 0 {
			uid = &p.UserID
		}
		if moved, aerr := h.Services.Repo.ResolveAlias(ctx, owner, name); aerr == nil && h.Services.Repo.CanRead(ctx, moved, uid) {
			gitMovedRedirect(w, r, moved)
			return nil, p, false
		}
		if (p == service.LFSPrincipal{}) {
			h.writeLFSFailure(w, r, service.ErrLFSUnauthenticated)
		} else {
			h.writeLFSFailure(w, r, service.ErrLFSNotFound)
		}
		return nil, p, false
	}
	// A download token must not upload; an upload token's holder may also read.
	if claims != nil && (claims.RepoID != repo.ID || operation == service.LFSUpload && claims.Operation != service.LFSUpload) {
		h.writeLFSFailure(w, r, service.ErrLFSToken)
		return nil, p, false
	}
	if err := h.Services.LFS.Authorize(ctx, repo, p, operation); err != nil {
		h.writeLFSFailure(w, r, err)
		return nil, p, false
	}
	return repo, p, true
}

func (h *Handler) LFSBatch(w http.ResponseWriter, r *http.Request) {
	var req lfsBatchRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeLFSError(w, http.StatusUnprocessableEntity, "invalid batch request")
		return
	}
	switch {
	case req.Operation != service.LFSDownload && req.Operation != service.LFSUpload:
		writeLFSError(w, http.StatusUnprocessableEntity, "operation must be download or upload")
		return
	case req.HashAlgo != "" && req.HashAlgo != "sha256":
		writeLFSError(w, http.StatusConflict, "only sha256 is supported")
		return
	case len(req.Objects) > service.LFSMaxBatch:
		writeLFSError(w, http.StatusRequestEntityTooLarge, "at most "+strconv.Itoa(service.LFSMaxBatch)+" objects per batch")
		return
	}
	repo, p, ok := h.lfsRequest(w, r, req.Operation)
	if !ok {
		return
	}
	results, err := h.Services.LFS.Batch(r.Context(), repo, req.Operation, req.Objects)
	if err != nil {
		h.writeLFSFailure(w, r, err)
		return
	}

	var header map[string]string
	var expiresIn int
	if (p != service.LFSPrincipal{}) {
		token, err := h.Services.LFS.IssueToken(repo.ID, req.Operation, p)
		if err != nil {
			h.writeLFSFailure(w, r, err)
			return
		}
		header = map[string]string{"Authorization": "LFS " + token}
		expiresIn = int(service.LFSTokenTTL / time.Second)
	}
	href := h.Services.LFS.Href(repo.OwnerName, repo.Name) + "/lfs/objects/"
	resp := lfsBatchResponse{Transfer: "basic", Objects: make([]lfsObjectResponse, len(results))}
	for i, res := range results {
		obj := lfsObjectResponse{LFSObject: res.LFSObject}
		if res.Code != 0 {
			obj.Error = &lfsObjectError{Code: res.Code, Message: res.Message}
		}
		if res.Transfer {
			obj.Authenticated = header != nil
			obj.Actions = map[string]lfsAction{req.Operation: {Href: href + res.OID, Header: header, ExpiresIn: expiresIn}}
		}
		resp.Objects[i] = obj
	}
	writeJSONAs(w, http.StatusOK, lfsMediaType, resp)
}

func (h *Handler) LFSDownload(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := h.lfsRequest(w, r, service.LFSDownload)
	if !ok {
		return
	}
	oid := chi.URLParam(r, "oid")
	if !service.ValidLFSOID(oid) {
		h.writeLFSFailure(w, r, service.ErrLFSNotFound)
		return
	}
	rc, size, err := h.Services.LFS.Open(r.Context(), repo, oid)
	if err != nil {
		h.writeLFSFailure(w, r, err)
		return
	}
	defer func() { _ = rc.Close() }()
	liftDeadlines(w)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	if _, err := io.Copy(w, rc); err != nil {
		slog.WarnContext(r.Context(), "lfs download interrupted", "error", err, "oid", oid)
	}
}

func (h *Handler) LFSUpload(w http.ResponseWriter, r *http.Request) {
	liftDeadlines(w)
	repo, _, ok := h.lfsRequest(w, r, service.LFSUpload)
	if !ok {
		return
	}
	oid := chi.URLParam(r, "oid")
	if !service.ValidLFSOID(oid) {
		writeLFSError(w, http.StatusUnprocessableEntity, "invalid oid")
		return
	}
	if err := h.Services.LFS.Upload(r.Context(), repo, oid, r.Body); err != nil {
		h.writeLFSFailure(w, r, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}
