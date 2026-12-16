package handler

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/textmerge"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const (
	// maxNewFileBytes is the most typed contents the New file form takes.
	maxNewFileBytes = 25 << 20
	// MaxNewFileBodyBytes caps the New file form's request body: the largest
	// contents plus room for the other fields.
	MaxNewFileBodyBytes = maxNewFileBytes + 1<<20
	// MaxUploadBodyBytes caps the Upload files form's request body: a full
	// batch plus each part's headers, a file_path per file and the fields.
	MaxUploadBodyBytes = service.MaxUploadBatchBytes + 1<<20
	// maxRawBlobBytes bounds a raw request's memory: go-git inflates a packed
	// blob whole before the first byte can be read.
	maxRawBlobBytes = 25 << 20
	// maxEditFileBytes caps a file the browser editor opens or saves.
	maxEditFileBytes = 1 << 20
	// MaxEditFileBodyBytes caps the edit form's request body: a textarea sends
	// every line break as CRLF, which can double a file's bytes. CSRF parses a
	// browser's form under the global cap first, so SubmitEditFile also checks
	// Content-Length.
	MaxEditFileBodyBytes = 2*maxEditFileBytes + 1<<20
)

var fileTooLargeMsg = fmt.Sprintf("files are limited to %d MB", maxNewFileBytes>>20)

// UpdateRepo handles PATCH /api/repos/{owner}/{repo} — updates the editable
// repository metadata (description, website, license) from the About panel.
func (h *Handler) UpdateRepo(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.readableRepoJSON(w, r, owner, repoName)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	if r.Form.Has("name") {
		h.renameRepo(w, r, repo, claims)
		return
	}
	err := h.Services.Repo.UpdateMeta(r.Context(), repo.ID, claims.UserID,
		r.FormValue("description"), r.FormValue("website"), r.FormValue("license"))
	if err != nil {
		if errors.Is(err, service.ErrForbidden) {
			writeError(w, http.StatusForbidden, "you do not have permission to edit this repository")
		} else {
			slog.Error("repo: update meta failed", "owner", owner, "repo", repoName, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to update repository")
		}
		return
	}
	w.Header().Set("HX-Refresh", "true")
	w.WriteHeader(http.StatusNoContent)
}

// renameRepo is UpdateRepo's name branch. It moves directories, so it takes
// no other field with it.
func (h *Handler) renameRepo(w http.ResponseWriter, r *http.Request, repo *model.Repository, claims middleware.Claims) {
	if r.Form.Has("description") || r.Form.Has("website") || r.Form.Has("license") {
		writeError(w, http.StatusUnprocessableEntity, "rename a repository on its own, without other fields")
		return
	}
	if !h.Services.Repo.CanManage(r.Context(), repo, claims.UserID) {
		writeError(w, http.StatusForbidden, "you do not have permission to rename this repository")
		return
	}
	if !h.confirmGrant(w, r, claims.UserID, confirmationFrom(r), "") {
		return
	}
	oldName, newName := repo.Name, r.FormValue("name")
	err := h.Services.Repo.RenameRepo(r.Context(), repo, claims.UserID, newName)
	switch {
	case err == nil:
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "you do not have permission to rename this repository")
		return
	case errors.Is(err, service.ErrRepoNameTaken), errors.Is(err, service.ErrRepoSyncing), errors.Is(err, service.ErrRepoChanged):
		writeError(w, http.StatusConflict, err.Error())
		return
	case errors.Is(err, service.ErrInvalidRepoName), errors.Is(err, service.ErrRepoNameReserved), errors.Is(err, service.ErrRepoNameUnchanged):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	default:
		slog.Error("repo: rename failed", "owner", repo.OwnerName, "repo", oldName, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to rename repository")
		return
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoRename, model.AuditTargetRepo, repo.ID, newName, map[string]any{"from": oldName, "to": newName})
	writeJSON(w, http.StatusOK, map[string]any{"id": repo.ID, "owner": repo.OwnerName, "name": newName, "full_name": repo.OwnerName + "/" + newName})
}

// DownloadArchive handles GET /{owner}/{repo}/archive/{ref} — streams a zip of
// the repository tree at the given ref. A trailing ".zip" on the ref is ignored.
func (h *Handler) DownloadArchive(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	ref := strings.TrimSuffix(routeRefPath(r), ".zip")

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil {
		h.NotFound(w, r)
		return
	}
	var uid *int64
	if claims, ok := middleware.ClaimsFromContext(r.Context()); ok {
		uid = &claims.UserID
	}
	if !h.Services.Repo.CanRead(r.Context(), repo, uid) {
		h.NotFound(w, r)
		return
	}

	if _, _, err := h.Services.Code.ResolveRef(r.Context(), owner, repoName, ref); err != nil {
		if errors.Is(err, service.ErrRefNotFound) || errors.Is(err, service.ErrEmptyRepo) {
			h.NotFound(w, r)
			return
		}
		slog.Error("archive ref resolve failed", "owner", owner, "repo", repoName, "ref", ref, "error", err)
		http.Error(w, "failed to build archive", http.StatusInternalServerError)
		return
	}

	liftDeadlines(w)
	label := strings.ReplaceAll(ref, "/", "-")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", repoName+"-"+label+".zip"))
	if err := h.Services.Code.ArchiveZip(r.Context(), owner, repoName, ref, w); err != nil {
		// Once the stream has started the status is committed, so a mid-stream
		// failure can only be logged and surface client-side as a truncated zip.
		slog.Error("archive zip failed", "owner", owner, "repo", repoName, "ref", ref, "error", err)
	}
}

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

// RawFile serves a file's bytes at a ref. Text goes out as text/plain and
// everything else as an octet stream, sandboxed, so an uploaded .html or .svg
// can't run script on the forge's origin.
func (h *Handler) RawFile(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	ref, path := h.Services.Code.SplitRefPath(r.Context(), owner, repoName, routeRefPath(r))

	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil || !h.Services.Repo.CanRead(r.Context(), repo, viewerOf(r)) {
		h.NotFound(w, r)
		return
	}

	blob, err := h.Services.Code.OpenRawBlob(r.Context(), owner, repoName, ref, path, maxRawBlobBytes)
	if errors.Is(err, service.ErrBlobTooLarge) {
		http.Error(w, fmt.Sprintf("files over %d MB can't be viewed raw; clone the repository to get this one", maxRawBlobBytes>>20), http.StatusForbidden)
		return
	}
	if err != nil {
		h.NotFound(w, r)
		return
	}
	defer func() { _ = blob.Close() }()

	if blob.Size < service.LFSPointerMaxBytes && !blob.IsBinary {
		data, err := io.ReadAll(blob)
		if err != nil {
			slog.Error("raw file read failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
			http.Error(w, "failed to read file", http.StatusInternalServerError)
			return
		}
		if h.serveRawLFS(w, r, repo, data) {
			return
		}
		blob.ReadCloser = io.NopCloser(bytes.NewReader(data))
	}

	contentType := "text/plain; charset=utf-8"
	if blob.IsBinary {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.FormatInt(blob.Size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if _, err := io.Copy(w, blob); err != nil {
		slog.Error("raw file stream failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
	}
}

// SubmitNewFile handles POST /{owner}/{repo}/new/{ref} — commits a typed file
// to the branch and redirects to the new file's blob view.
func (h *Handler) SubmitNewFile(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	ref := routeRefPath(r)

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	repo, ok := h.editableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if ref == "" {
		ref = repo.DefaultBranch
	}
	if err := parseNewFileForm(r); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, fileTooLargeMsg, http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	data := view.NewFileData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Owner:    owner,
		RepoName: repoName,
		Ref:      ref,
		Dir:      strings.Trim(r.FormValue("dir"), "/"),
		Path:     r.FormValue("path"),
		Content:  textareaText(r.FormValue("content"), false),
		Message:  r.FormValue("message"),

		CommitTarget: h.submittedTarget(r, repo, ref),
		RefExists:    h.refExists(r.Context(), repo, ref),
	}
	toBranch := data.Target == "branch" && data.RefExists
	refuse := func(status int, msg string) {
		data.Error = msg
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		if err := pages.NewFile(data).Render(r.Context(), w); err != nil {
			slog.Error("render failed", "error", err)
		}
	}
	if status, msg := h.storageRefusal(r, repo); status != 0 {
		refuse(status, msg)
		return
	}
	if !toBranch {
		if status, msg := h.webCommitRefusal(r.Context(), repo.ID, ref); status != 0 {
			refuse(status, msg)
			return
		}
	}

	path := strings.TrimSpace(data.Path)
	content := []byte(data.Content)
	message := strings.TrimSpace(data.Message)
	if path == "" {
		refuse(http.StatusBadRequest, "a file path is required")
		return
	}
	if strings.HasSuffix(path, "/") {
		refuse(http.StatusBadRequest, "the path ends in /: add a file name")
		return
	}
	// CommitFile ignores a leading /, and the redirect must name the committed path.
	path = strings.TrimLeft(path, "/")
	if message == "" {
		message = "Create " + path
	}

	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		refuse(http.StatusInternalServerError, "failed to load user")
		return
	}

	if status, msg := h.secretRefusal(r.Context(), repo, ref, path, content, claims.UserID, &data.Secret); status != 0 {
		refuse(status, msg)
		return
	}

	var upd service.RefUpdate
	if toBranch {
		if data.NewBranch, data.BranchError = h.newBranchName(r.Context(), repo, claims.Username, data.CommitTarget); data.BranchError != "" {
			refuse(http.StatusUnprocessableEntity, "")
			return
		}
		upd, err = h.Services.Code.CommitFileOnNewBranch(r.Context(), owner, repoName, ref, data.NewBranch, path, content, author, message)
	} else {
		upd, err = h.Services.Code.CommitFile(r.Context(), owner, repoName, ref, path, content, author, message)
	}
	if err != nil {
		switch {
		case errors.Is(err, service.ErrBranchExists):
			data.BranchError = "A branch named " + data.NewBranch + " was just created. Pick another name."
			refuse(http.StatusConflict, "")
		case errors.Is(err, service.ErrRefMoved):
			refuse(http.StatusConflict, branchMovedMsg)
		case errors.Is(err, service.ErrPathCollision):
			refuse(http.StatusConflict, err.Error())
		case errors.Is(err, service.ErrInvalidFilePath) || errors.Is(err, service.ErrFileUnchanged):
			refuse(http.StatusUnprocessableEntity, err.Error())
		default:
			slog.Error("commit file failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
			refuse(http.StatusUnprocessableEntity, err.Error())
		}
		return
	}
	h.Services.Push.AfterWebCommit(r.Context(), repo, webCommitActor(claims), upd)
	if toBranch {
		q := url.Values{"head": {upd.Branch}, "base": {ref}}
		http.Redirect(w, r, "/"+owner+"/"+repoName+"/pulls/new?"+q.Encode(), http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, codeurl.Path(owner, repoName, "blob", ref, path), http.StatusSeeOther)
}

// parseNewFileForm parses either encoding of the New file form, in memory since
// the body limit bounds it. ParseForm goes first because, on a urlencoded body,
// ParseMultipartForm reports ErrNotMultipart in place of ParseForm's error.
func parseNewFileForm(r *http.Request) error {
	if err := r.ParseForm(); err != nil {
		return err
	}
	if err := r.ParseMultipartForm(MaxNewFileBodyBytes); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		return err
	}
	return nil
}

const editUnchangedMsg = "Nothing to commit: the path and contents are unchanged."

var newFilePreviewTooLargeMsg = fmt.Sprintf("Previews are limited to %d MB. The file can still be committed.", maxEditFileBytes>>20)

var editFileTooLargeMsg = fmt.Sprintf("files over %d MB can't be edited in the browser", maxEditFileBytes>>20)

// editableRepo loads a repo the signed-in viewer may commit to from the
// browser: 404 when they can't read it, 403 when they can't write to it or it
// is archived.
func (h *Handler) editableRepo(w http.ResponseWriter, r *http.Request, owner, repoName string, viewerID int64) (*model.Repository, bool) {
	repo, ok := h.readableRepo(w, r, owner, repoName, viewerID)
	if !ok {
		return nil, false
	}
	if !h.Services.Repo.CanWrite(r.Context(), repo, viewerID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, false
	}
	if err := service.CheckContentWritable(repo); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return nil, false
	}
	return repo, true
}

// storageRefusal is the status and message for a web write to repo that its
// owner's storage quota refuses, or 0 when it may go ahead.
func (h *Handler) storageRefusal(r *http.Request, repo *model.Repository) (int, string) {
	err := h.Services.Quota.CheckStorage(r.Context(), repo)
	switch {
	case err == nil:
		return 0, ""
	case errors.Is(err, service.ErrQuotaReached):
		return http.StatusForbidden, err.Error()
	default:
		slog.Error("check storage quota", "repo_id", repo.ID, "error", err)
		return http.StatusInternalServerError, "failed to check the storage quota"
	}
}

// ctxUserID is the signed-in user of the request, 0 for none.
func ctxUserID(ctx context.Context) int64 {
	if claims, ok := middleware.ClaimsFromContext(ctx); ok {
		return claims.UserID
	}
	return 0
}

// webCommitRefusal returns the status and message that refuse a browser commit
// to ref under branch protection, or 0 when it may go ahead.
func (h *Handler) webCommitRefusal(ctx context.Context, repoID int64, ref string) (int, string) {
	err := h.Services.BranchProtection.CheckWebCommit(ctx, repoID, ctxUserID(ctx), ref)
	switch {
	case err == nil:
		return 0, ""
	case service.IsRuleRefusal(err):
		return http.StatusUnprocessableEntity, err.Error()
	}
	slog.Error("check branch protection", "repo_id", repoID, "ref", ref, "error", err)
	return http.StatusInternalServerError, "internal server error"
}

// editRefusal says why the browser editor can't open f, or "" when it can.
func editRefusal(f *service.BranchFile) string {
	switch {
	case f.Mode == filemode.Symlink:
		return "symlinks can't be edited in the browser"
	case f.IsBinary:
		return "binary files can't be edited in the browser"
	case f.Size > maxEditFileBytes:
		return editFileTooLargeMsg
	case !service.IsEditableText(string(f.Content)):
		return "files that aren't UTF-8, or hold a carriage return outside a CRLF, can't be edited in the browser"
	}
	if _, ok := service.ParseLFSPointer(f.Content); ok {
		return "Git LFS files can't be edited in the browser"
	}
	return ""
}

// branchFile reads the file an edit starts from, answering 404 for a ref that
// isn't a branch or a path that isn't a file. A nil file with ok set means the
// path holds no file now.
func (h *Handler) branchFile(w http.ResponseWriter, r *http.Request, owner, repoName, ref, path string) (file *service.BranchFile, ok bool) {
	if path == "" {
		h.NotFound(w, r)
		return nil, false
	}
	f, err := h.Services.Code.GetBranchFile(r.Context(), owner, repoName, ref, path, maxEditFileBytes)
	switch {
	case err == nil:
		return f, true
	case errors.Is(err, object.ErrFileNotFound):
		return nil, true
	case errors.Is(err, service.ErrRefNotFound) || errors.Is(err, service.ErrEmptyRepo):
		h.NotFound(w, r)
	default:
		slog.Error("edit file: read failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
		http.Error(w, "failed to read file", http.StatusInternalServerError)
	}
	return nil, false
}

// SubmitEditFile commits an edit, and with a new path a rename, of a file on a
// branch, refusing it when the file changed after the editor loaded it.
func (h *Handler) SubmitEditFile(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	repo, ok := h.editableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	ref, path := h.Services.Code.SplitRefPath(r.Context(), owner, repoName, routeRefPath(r))
	if r.ContentLength > MaxEditFileBodyBytes {
		http.Error(w, editFileTooLargeMsg, http.StatusRequestEntityTooLarge)
		return
	}
	if err := parseNewFileForm(r); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, editFileTooLargeMsg, http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid form", http.StatusBadRequest)
		return
	}
	file, ok := h.branchFile(w, r, owner, repoName, ref, path)
	if !ok {
		return
	}

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	data := view.EditFileData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Owner:    owner,
		RepoName: repoName,
		Ref:      ref,
		Path:     path,
		BlobSHA:  r.FormValue("blob_sha"),
		NewPath:  r.FormValue("path"),
		Content:  textareaText(r.FormValue("content"), false),
		Message:  r.FormValue("message"),

		CommitTarget: h.submittedTarget(r, repo, ref),
	}
	toBranch := data.Target == "branch"
	refuse := func(status int, msg string) {
		data.Error = msg
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		if err := pages.EditFile(data).Render(r.Context(), w); err != nil {
			slog.Error("render failed", "error", err)
		}
	}
	if status, msg := h.storageRefusal(r, repo); status != 0 {
		refuse(status, msg)
		return
	}
	conflict := func() {
		current, ok := h.branchFile(w, r, owner, repoName, ref, path)
		if !ok {
			return
		}
		msg := "This file changed on " + ref + " after you opened it, so your changes weren't committed."
		if current == nil {
			msg = "This file was deleted or moved on " + ref + " after you opened it, so your changes weren't committed."
		}
		rec := h.recoverEdit(r.Context(), owner, repoName, ref, path, data.BlobSHA, data.Content, current)
		data.Content, data.Notice, data.Upstream = rec.Content, rec.Notice, rec.Upstream
		data.UpstreamSHA = data.BlobSHA
		if current != nil {
			data.BlobSHA = current.SHA
		}
		refuse(http.StatusConflict, msg)
	}

	if !toBranch {
		if status, msg := h.webCommitRefusal(r.Context(), repo.ID, ref); status != 0 {
			refuse(status, msg)
			return
		}
	}
	if file != nil && textmerge.HasMarkers(data.Content, ref) {
		data.ContentError = markerError(ref)
		data.UpstreamSHA = r.FormValue("upstream_sha")
		if data.UpstreamSHA != "" {
			data.Upstream = h.upstreamDiff(r.Context(), owner, repoName, path, data.UpstreamSHA, file)
		}
		refuse(http.StatusUnprocessableEntity, "")
		return
	}
	if file == nil || file.SHA != data.BlobSHA {
		conflict()
		return
	}
	if reason := editRefusal(file); reason != "" {
		http.Error(w, reason, http.StatusUnprocessableEntity)
		return
	}
	content := textareaText(r.FormValue("content"), allCRLF(string(file.Content)))
	if len(content) > maxEditFileBytes {
		refuse(http.StatusRequestEntityTooLarge, editFileTooLargeMsg)
		return
	}
	newPath := path
	if data.NewPath != path {
		var err error
		if newPath, err = service.CleanFilePath(strings.TrimSpace(data.NewPath)); err != nil {
			refuse(http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	message := strings.TrimSpace(data.Message)
	if message == "" {
		switch {
		case newPath == path:
			message = "Update " + path
		case content == string(file.Content):
			message = "Rename " + path + " to " + newPath
		default:
			message = "Update and rename " + path + " to " + newPath
		}
	}
	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		http.Error(w, "failed to load user", http.StatusInternalServerError)
		return
	}

	// A pure rename moves a blob already in the repository, which has had its scan.
	if content != string(file.Content) {
		if status, msg := h.secretRefusal(r.Context(), repo, ref, newPath, []byte(content), claims.UserID, &data.Secret); status != 0 {
			refuse(status, msg)
			return
		}
	}

	var upd service.RefUpdate
	if toBranch {
		if data.NewBranch, data.BranchError = h.newBranchName(r.Context(), repo, claims.Username, data.CommitTarget); data.BranchError != "" {
			refuse(http.StatusUnprocessableEntity, "")
			return
		}
		upd, err = h.Services.Code.EditFileOnNewBranch(r.Context(), owner, repoName, ref, data.NewBranch, path, newPath, data.BlobSHA, []byte(content), author, message)
	} else {
		upd, err = h.Services.Code.EditFile(r.Context(), owner, repoName, ref, path, newPath, data.BlobSHA, []byte(content), author, message)
	}
	switch {
	case err == nil:
		h.Services.Push.AfterWebCommit(r.Context(), repo, webCommitActor(claims), upd)
		if toBranch {
			q := url.Values{"head": {upd.Branch}, "base": {ref}}
			http.Redirect(w, r, "/"+owner+"/"+repoName+"/pulls/new?"+q.Encode(), http.StatusSeeOther)
			return
		}
		http.Redirect(w, r, codeurl.Path(owner, repoName, "blob", ref, newPath), http.StatusSeeOther)
	case errors.Is(err, service.ErrBranchExists):
		data.BranchError = "A branch named " + data.NewBranch + " was just created. Pick another name."
		refuse(http.StatusConflict, "")
	case errors.Is(err, service.ErrRefNotFound):
		h.NotFound(w, r)
	case errors.Is(err, service.ErrFileChanged):
		conflict()
	case errors.Is(err, service.ErrRefMoved):
		refuse(http.StatusConflict, branchMovedMsg)
	case errors.Is(err, service.ErrPathCollision):
		refuse(http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrInvalidFilePath):
		refuse(http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, service.ErrFileUnchanged):
		refuse(http.StatusUnprocessableEntity, editUnchangedMsg)
	default:
		slog.Error("edit file failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
		http.Error(w, "failed to commit the file", http.StatusInternalServerError)
	}
}

// secretRefusal is push protection for a web commit: the status that refuses content, or 0 to go on. A detected
// secret fills *block and leaves the message empty; any other failure comes back as the message.
func (h *Handler) secretRefusal(ctx context.Context, repo *model.Repository, branch, path string, content []byte, userID int64, block **view.SecretBlock) (int, string) {
	err := h.Services.PushScan.CheckWebContent(ctx, repo, branch, path, content, userID)
	var detected *service.SecretDetectedError
	switch {
	case err == nil:
		return 0, ""
	case errors.As(err, &detected):
		*block = &view.SecretBlock{
			TypeLabel: view.SecretTypeLabel(detected.Type), Path: detected.Path, Line: detected.Line, More: detected.More,
			Revoked: detected.Revoked, AlertURL: pathOf(detected.URL),
		}
		return http.StatusUnprocessableEntity, ""
	}
	return http.StatusInternalServerError, err.Error()
}

// submittedTarget reads the "Commit to" fields a new or edit file form posted.
func (h *Handler) submittedTarget(r *http.Request, repo *model.Repository, ref string) view.CommitTarget {
	return h.targetFromForm(r.Context(), repo, ref, r.FormValue)
}

// targetFromForm reads the "Commit to" fields through value, which looks up one form field.
func (h *Handler) targetFromForm(ctx context.Context, repo *model.Repository, ref string, value func(string) string) view.CommitTarget {
	t := view.CommitTarget{
		Target:          value("target"),
		NewBranch:       strings.TrimSpace(value("new_branch")),
		SuggestedBranch: value("suggested_branch"),
		DirectRefusal:   h.directRefusal(ctx, repo.ID, ref),
	}
	if t.NewBranch == "" {
		t.NewBranch = t.SuggestedBranch
	}
	return t
}

// patchBranchPrefix is the stem of the branch name an edit proposes: alice-patch-.
func patchBranchPrefix(username string) string { return username + "-patch-" }

// directRefusal is why a commit straight to ref is refused, "" when it isn't.
// A failed rule lookup leaves the choice open: submit checks again.
func (h *Handler) directRefusal(ctx context.Context, repoID int64, ref string) string {
	err := h.Services.BranchProtection.CheckWebCommit(ctx, repoID, ctxUserID(ctx), ref)
	switch {
	case err == nil:
		return ""
	case service.IsRuleRefusal(err):
		return err.Error()
	}
	slog.Error("check branch protection", "repo_id", repoID, "ref", ref, "error", err)
	return ""
}

// newBranchName settles the branch an edit goes to. The prefilled name that
// has since been taken is renumbered; a typed one that is taken, invalid or
// protected comes back as the inline error.
func (h *Handler) newBranchName(ctx context.Context, repo *model.Repository, username string, data view.CommitTarget) (name, problem string) {
	name = data.NewBranch
	if name == "" {
		return name, "Enter a name for the new branch."
	}
	if err := gitref.ValidateBranchName(name); err != nil {
		return name, err.Error()
	}
	exists, err := h.Services.Code.BranchExists(ctx, repo.OwnerName, repo.Name, name)
	if err != nil {
		slog.Error("web commit: branch lookup failed", "owner", repo.OwnerName, "repo", repo.Name, "branch", name, "error", err)
		return name, "Couldn't check whether that branch exists."
	}
	if exists && name == data.SuggestedBranch {
		if name, err = h.Services.Code.FreeBranchName(ctx, repo.OwnerName, repo.Name, patchBranchPrefix(username)); err != nil {
			slog.Error("web commit: branch name failed", "owner", repo.OwnerName, "repo", repo.Name, "error", err)
			return data.NewBranch, "Couldn't pick a free branch name."
		}
		exists = false
	}
	if exists {
		return name, "A branch named " + name + " already exists. Pick another name."
	}
	if status, msg := h.webCommitRefusal(ctx, repo.ID, name); status != 0 {
		return name, msg
	}
	return name, ""
}

// EditPreview handles POST /{owner}/{repo}/edit-preview/{ref}/* from the edit
// page's Preview changes tab: it answers with a diff of the file on the branch
// against the form's path and content. Refusals are JSON so htmx shows a toast.
func (h *Handler) EditPreview(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if _, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID); !ok {
		return
	}
	ref, path := h.Services.Code.SplitRefPath(r.Context(), owner, repoName, routeRefPath(r))
	if path == "" {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if r.ContentLength > MaxEditFileBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, editFileTooLargeMsg)
		return
	}
	if err := parseNewFileForm(r); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, editFileTooLargeMsg)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	file, err := h.Services.Code.GetBranchFile(r.Context(), owner, repoName, ref, path, maxEditFileBytes)
	switch {
	case err == nil:
	case errors.Is(err, object.ErrFileNotFound):
		writeError(w, http.StatusNotFound, "file not found")
		return
	case errors.Is(err, service.ErrRefNotFound) || errors.Is(err, service.ErrEmptyRepo):
		writeError(w, http.StatusNotFound, "branch not found")
		return
	default:
		slog.Error("edit preview: read failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to read file")
		return
	}
	if reason := editRefusal(file); reason != "" {
		writeError(w, http.StatusUnprocessableEntity, reason)
		return
	}
	content := textareaText(r.FormValue("content"), allCRLF(string(file.Content)))
	if len(content) > maxEditFileBytes {
		writeError(w, http.StatusRequestEntityTooLarge, editFileTooLargeMsg)
		return
	}
	newPath := path
	if formPath := r.FormValue("path"); formPath != path {
		if newPath, err = service.CleanFilePath(strings.TrimSpace(formPath)); err != nil {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	h.render(w, r, fragments.EditPreview(view.EditPreviewData{
		Diff:             h.Services.Code.DiffContent(r.Context(), path, newPath, file.Content, []byte(content)),
		Unchanged:        newPath == path && content == string(file.Content),
		UnchangedMessage: editUnchangedMsg,
	}))
}

// NewFilePreview handles POST /{owner}/{repo}/new-preview/{ref} from the New
// file page's Preview changes tab: it answers with the pending file as an
// all-additions diff. Refusals are JSON so htmx shows a toast.
func (h *Handler) NewFilePreview(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	ref, _ := h.Services.Code.SplitRefPath(r.Context(), owner, repoName, routeRefPath(r))
	if ref == "" {
		ref = repo.DefaultBranch
	}
	if r.ContentLength > MaxEditFileBodyBytes {
		writeError(w, http.StatusRequestEntityTooLarge, newFilePreviewTooLargeMsg)
		return
	}
	if err := parseNewFileForm(r); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, newFilePreviewTooLargeMsg)
			return
		}
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	path := strings.TrimSpace(r.FormValue("path"))
	if path == "" || strings.HasSuffix(path, "/") {
		writeError(w, http.StatusUnprocessableEntity, "Add a file name to the path to preview it.")
		return
	}
	path, err := service.CleanFilePath(path)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	content := textareaText(r.FormValue("content"), false)
	if len(content) > maxEditFileBytes {
		writeError(w, http.StatusRequestEntityTooLarge, newFilePreviewTooLargeMsg)
		return
	}
	switch _, err := h.Services.Code.GetBranchFile(r.Context(), owner, repoName, ref, path, maxEditFileBytes); {
	case err == nil:
		writeError(w, http.StatusConflict, path+" already exists on "+ref+". Pick another path, or edit that file.")
		return
	case errors.Is(err, object.ErrFileNotFound), errors.Is(err, service.ErrRefNotFound), errors.Is(err, service.ErrEmptyRepo):
	default:
		slog.Error("new file preview: read failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to read the branch")
		return
	}
	diff := h.Services.Code.DiffContent(r.Context(), "", path, nil, []byte(content))
	diff.IsNew = true
	h.render(w, r, fragments.EditPreview(view.EditPreviewData{
		Diff:             diff,
		Unchanged:        content == "",
		UnchangedMessage: "The file is empty: type some contents to preview them.",
	}))
}

// DeleteFile handles POST /{owner}/{repo}/delete/{ref}/* from the blob page's
// delete dialog: JSON errors become toasts, and success redirects to the
// nearest folder left on the branch.
func (h *Handler) DeleteFile(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	repo, ok := h.contentWritableRepoJSON(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	ref, path := h.Services.Code.SplitRefPath(r.Context(), owner, repoName, routeRefPath(r))
	if path == "" {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if status, msg := h.webCommitRefusal(r.Context(), repo.ID, ref); status != 0 {
		writeError(w, status, msg)
		return
	}
	if err := parseNewFileForm(r); err != nil {
		writeError(w, http.StatusBadRequest, "invalid form")
		return
	}
	message := strings.TrimSpace(r.FormValue("message"))
	if message == "" {
		message = "Delete " + path
	}
	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load user")
		return
	}

	dir, upd, err := h.Services.Code.DeleteFile(r.Context(), owner, repoName, ref, path, r.FormValue("blob_sha"), author, message)
	switch {
	case err == nil:
		h.Services.Push.AfterWebCommit(r.Context(), repo, webCommitActor(claims), upd)
		redirectAfterSave(w, r, codeurl.Path(owner, repoName, "tree", ref, dir))
	case errors.Is(err, service.ErrRefNotFound) || errors.Is(err, service.ErrEmptyRepo):
		writeError(w, http.StatusNotFound, "branch not found")
	case errors.Is(err, object.ErrFileNotFound):
		writeError(w, http.StatusNotFound, "file not found")
	case errors.Is(err, service.ErrFileChanged):
		writeError(w, http.StatusConflict, "This file changed on "+ref+" after the page loaded; reload to see the current version.")
	case errors.Is(err, service.ErrRefMoved):
		writeError(w, http.StatusConflict, branchMovedMsg)
	default:
		slog.Error("delete file failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete the file")
	}
}

// pathOf drops the scheme and host of an absolute URL the service built from server.base_url, so the link stays on the
// host the viewer is using.
func pathOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.RequestURI()
}

// SubmitUpload handles POST /{owner}/{repo}/upload/{ref}: it commits every uploaded file to the branch as one commit,
// each at <folder>/<its file_path, or its file name>. The body is streamed and each file spooled to disk, so memory
// holds one file at a time.
func (h *Handler) SubmitUpload(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	ref := routeRefPath(r)

	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	repo, ok := h.editableRepo(w, r, owner, repoName, claims.UserID)
	if !ok {
		return
	}
	if ref == "" {
		ref = repo.DefaultBranch
	}
	spoolDir, err := os.MkdirTemp("", "cz-upload-*")
	if err != nil {
		slog.Error("upload: spool dir failed", "error", err)
		http.Error(w, "failed to read the upload", http.StatusInternalServerError)
		return
	}
	defer func() { _ = os.RemoveAll(spoolDir) }()
	form, stop := readUploadForm(r, spoolDir)

	canManage := h.Services.Repo.CanManage(r.Context(), repo, claims.UserID)
	data := view.UploadFilesData{
		BasePage: h.withRepoSubnav(r.Context(), basePage(r, h.Services), repo, "code", canManage),
		Owner:    owner,
		RepoName: repoName,
		Ref:      ref,
		Folder:   form.values.Get("path"),
		Message:  form.values.Get("message"),
		Chosen:   form.chosen(),

		CommitTarget: h.targetFromForm(r.Context(), repo, ref, form.values.Get),
		RefExists:    h.refExists(repo, ref),
		MaxBodyBytes: MaxUploadBodyBytes,
	}
	toBranch := data.Target == "branch" && data.RefExists
	refuse := func(status int, msg string, problems ...view.UploadProblem) {
		data.Error, data.Problems = msg, problems
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		if err := pages.UploadFiles(data).Render(r.Context(), w); err != nil {
			slog.Error("render failed", "error", err)
		}
	}
	if stop != nil {
		refuse(stop.status, "", stop.problem)
		return
	}
	if len(form.files) == 0 {
		refuse(http.StatusBadRequest, "Choose at least one file to upload.")
		return
	}
	if status, msg := h.storageRefusal(r, repo); status != 0 {
		refuse(status, msg)
		return
	}
	if !toBranch {
		if status, msg := h.webCommitRefusal(r.Context(), repo.ID, ref); status != 0 {
			refuse(status, msg)
			return
		}
	}

	folder, problem := uploadFolder(data.Folder)
	if problem != nil {
		refuse(http.StatusUnprocessableEntity, "", *problem)
		return
	}
	files, problems, paired := form.targets(folder)
	if !paired {
		refuse(http.StatusBadRequest, "The form didn't name a path for each file. Reload the page and choose the files again.")
		return
	}
	if len(problems) > 0 {
		refuse(http.StatusUnprocessableEntity, "", problems...)
		return
	}
	paths, err := service.CleanUploadPaths(files)
	if err != nil {
		refuse(http.StatusUnprocessableEntity, "", batchProblems(err)...)
		return
	}
	message := strings.TrimSpace(data.Message)
	if message == "" {
		message = uploadMessage(paths)
	}

	author, err := h.Services.User.CommitAuthor(r.Context(), claims.UserID)
	if err != nil {
		refuse(http.StatusInternalServerError, "failed to load user")
		return
	}
	if status, msg, problems := h.uploadSecretRefusal(r.Context(), repo, ref, form, paths, claims.UserID); status != 0 {
		refuse(status, msg, problems...)
		return
	}

	var upd service.RefUpdate
	if toBranch {
		if data.NewBranch, data.BranchError = h.newBranchName(r.Context(), repo, claims.Username, data.CommitTarget); data.BranchError != "" {
			refuse(http.StatusUnprocessableEntity, "")
			return
		}
		upd, err = h.Services.Code.CommitFilesOnNewBranch(owner, repoName, ref, data.NewBranch, files, author, message)
	} else {
		upd, err = h.Services.Code.CommitFiles(owner, repoName, ref, files, author, message)
	}
	if err != nil {
		switch {
		case errors.Is(err, service.ErrBatchInvalid):
			refuse(http.StatusUnprocessableEntity, "", batchProblems(err)...)
		case errors.Is(err, service.ErrBranchExists):
			data.BranchError = "A branch named " + data.NewBranch + " was just created. Pick another name."
			refuse(http.StatusConflict, "")
		case errors.Is(err, service.ErrRefMoved):
			refuse(http.StatusConflict, branchMovedMsg)
		case errors.Is(err, service.ErrPathCollision):
			refuse(http.StatusConflict, err.Error())
		case errors.Is(err, service.ErrFileUnchanged):
			refuse(http.StatusUnprocessableEntity, "Nothing to commit: every file is the same as on "+ref+".")
		case errors.Is(err, service.ErrInvalidFilePath):
			refuse(http.StatusUnprocessableEntity, err.Error())
		default:
			slog.Error("upload files failed", "owner", owner, "repo", repoName, "ref", ref, "files", len(files), "error", err)
			refuse(http.StatusInternalServerError, "failed to commit the files")
		}
		return
	}
	h.Services.Push.AfterWebCommit(repo, webCommitActor(claims), upd)
	switch {
	case toBranch:
		q := url.Values{"head": {upd.Branch}, "base": {ref}}
		http.Redirect(w, r, "/"+owner+"/"+repoName+"/pulls/new?"+q.Encode(), http.StatusSeeOther)
	case len(paths) == 1:
		http.Redirect(w, r, codeurl.Path(owner, repoName, "blob", ref, paths[0]), http.StatusSeeOther)
	default:
		http.Redirect(w, r, codeurl.Path(owner, repoName, "tree", ref, folder), http.StatusSeeOther)
	}
}

const (
	// maxUploadFieldBytes caps each field of the Upload files form that isn't a file.
	maxUploadFieldBytes = 64 << 10
	// maxUploadFields allows a file_path per file and the form's own fields.
	maxUploadFields = service.MaxUploadFiles + 16
)

// uploadForm is the Upload files form as readUploadForm streamed it: its fields, each file spooled to disk, and the
// file_path values in the order they came.
type uploadForm struct {
	values url.Values
	files  []spooledFile
	paths  []string
}

// spooledFile is one uploaded file: the name its part gave and the spool file holding it.
type spooledFile struct {
	name, spool string
}

func (f spooledFile) open() (io.ReadCloser, error) { return os.Open(f.spool) }

// uploadStop is why readUploadForm stopped before the end of the body.
type uploadStop struct {
	status  int
	problem view.UploadProblem
}

// readUploadForm streams the multipart body, spooling each file part into dir. It stops at the first file over
// MaxUploadFileBytes, the file past MaxUploadFiles or the byte past MaxUploadBatchBytes, so a refused batch is never
// read whole.
func readUploadForm(r *http.Request, dir string) (*uploadForm, *uploadStop) {
	form := &uploadForm{values: url.Values{}}
	mr, err := r.MultipartReader()
	if err != nil {
		return form, &uploadStop{http.StatusBadRequest, view.UploadProblem{Reason: "the form couldn't be read"}}
	}
	var total int64
	fields := 0
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return form, nil
		}
		if err != nil {
			return form, bodyStop(err)
		}
		if part.FormName() == "file" {
			// A file input with nothing chosen still sends a part, with no file name.
			if part.FileName() == "" {
				continue
			}
			if stop := form.spool(part, dir, &total); stop != nil {
				return form, stop
			}
			continue
		}
		if fields++; fields > maxUploadFields {
			return form, &uploadStop{http.StatusBadRequest, view.UploadProblem{Reason: "the form has too many fields"}}
		}
		v, err := io.ReadAll(io.LimitReader(part, maxUploadFieldBytes+1))
		if err != nil {
			return form, bodyStop(err)
		}
		if len(v) > maxUploadFieldBytes {
			return form, &uploadStop{http.StatusBadRequest, view.UploadProblem{Reason: "a form field is too long"}}
		}
		if part.FormName() == "file_path" {
			form.paths = append(form.paths, string(v))
		} else {
			form.values.Add(part.FormName(), string(v))
		}
	}
}

// spool copies one file part to disk, counting it against the batch.
func (form *uploadForm) spool(part *multipart.Part, dir string, total *int64) *uploadStop {
	if len(form.files) == service.MaxUploadFiles {
		return &uploadStop{http.StatusRequestEntityTooLarge, view.UploadProblem{Reason: fmt.Sprintf("more than %d files were chosen", service.MaxUploadFiles)}}
	}
	tmp, err := os.CreateTemp(dir, "file-*")
	if err != nil {
		slog.Error("upload: spool file failed", "error", err)
		return &uploadStop{http.StatusInternalServerError, view.UploadProblem{Reason: "failed to read the upload"}}
	}
	n, err := io.Copy(tmp, io.LimitReader(part, service.MaxUploadFileBytes+1))
	if cerr := tmp.Close(); err == nil && cerr != nil {
		slog.Error("upload: spool file failed", "error", cerr)
		return &uploadStop{http.StatusInternalServerError, view.UploadProblem{Reason: "failed to read the upload"}}
	}
	if err != nil {
		return bodyStop(err)
	}
	if n > service.MaxUploadFileBytes {
		return &uploadStop{http.StatusRequestEntityTooLarge, view.UploadProblem{Path: form.shownPath(part.FileName()), Reason: fmt.Sprintf("is larger than %d MB", service.MaxUploadFileBytes>>20)}}
	}
	if *total += n; *total > service.MaxUploadBatchBytes {
		return &uploadStop{http.StatusRequestEntityTooLarge, view.UploadProblem{Reason: fmt.Sprintf("the files add up to more than %d MB", service.MaxUploadBatchBytes>>20)}}
	}
	form.files = append(form.files, spooledFile{name: part.FileName(), spool: tmp.Name()})
	return nil
}

// shownPath is where the file being spooled would land, as far as the fields read so far say.
func (form *uploadForm) shownPath(name string) string {
	if i := len(form.files); i < len(form.paths) {
		name = form.paths[i]
	}
	if folder := strings.Trim(strings.TrimSpace(form.values.Get("path")), "/"); folder != "" {
		return folder + "/" + name
	}
	return name
}

func bodyStop(err error) *uploadStop {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return &uploadStop{http.StatusRequestEntityTooLarge, view.UploadProblem{Reason: fmt.Sprintf("the upload is larger than %d MB", tooLarge.Limit>>20)}}
	}
	return &uploadStop{http.StatusBadRequest, view.UploadProblem{Reason: "the form couldn't be read"}}
}

// chosen names the files the form carried, as the uploader picked them.
func (form *uploadForm) chosen() []string {
	if len(form.paths) == len(form.files) {
		return form.paths
	}
	names := make([]string, len(form.files))
	for i, f := range form.files {
		names[i] = f.name
	}
	return names
}

// targets pairs each file with its file_path by order and puts it under folder. Without file_path fields each file
// keeps its bare name; a count that differs from the files' isn't paired at all (ok false), since one missing pair
// would shift every path after it.
func (form *uploadForm) targets(folder string) (files []service.UploadedFile, problems []view.UploadProblem, ok bool) {
	if len(form.paths) > 0 && len(form.paths) != len(form.files) {
		return nil, nil, false
	}
	for i, f := range form.files {
		rel := f.name
		if len(form.paths) > 0 {
			rel = form.paths[i]
		}
		clean, err := service.CleanFilePath(rel)
		if err != nil {
			problems = append(problems, view.UploadProblem{Path: cmp.Or(rel, f.name), Reason: service.FilePathReason(err)})
			continue
		}
		if folder != "" {
			clean = folder + "/" + clean
		}
		files = append(files, service.UploadedFile{Path: clean, Open: f.open})
	}
	return files, problems, true
}

// uploadFolder cleans the folder field, "" for the root.
func uploadFolder(raw string) (string, *view.UploadProblem) {
	raw = strings.TrimSpace(raw)
	if strings.Trim(raw, "/") == "" {
		return "", nil
	}
	folder, err := service.CleanFilePath(raw)
	if err != nil {
		return "", &view.UploadProblem{Path: raw, Reason: service.FilePathReason(err)}
	}
	return folder, nil
}

func batchProblems(err error) []view.UploadProblem {
	var batch *service.BatchInvalidError
	if !errors.As(err, &batch) {
		return []view.UploadProblem{{Reason: err.Error()}}
	}
	problems := make([]view.UploadProblem, len(batch.Problems))
	for i, p := range batch.Problems {
		problems[i] = view.UploadProblem{Path: p.Path, Reason: p.Reason}
	}
	return problems
}

func uploadMessage(paths []string) string {
	if len(paths) == 1 {
		return "Add " + pathpkg.Base(paths[0])
	}
	return fmt.Sprintf("Add %d files", len(paths))
}

// uploadSecretRefusal runs push protection on every file, reading one into memory at a time, and lists each one
// that holds a secret.
func (h *Handler) uploadSecretRefusal(ctx context.Context, repo *model.Repository, branch string, form *uploadForm, paths []string, userID int64) (int, string, []view.UploadProblem) {
	var problems []view.UploadProblem
	for i, f := range form.files {
		content, err := os.ReadFile(f.spool)
		if err != nil {
			slog.Error("upload: read spool file failed", "error", err)
			return http.StatusInternalServerError, "failed to read the upload", nil
		}
		err = h.Services.PushScan.CheckWebContent(ctx, repo, branch, paths[i], content, userID)
		var detected *service.SecretDetectedError
		switch {
		case err == nil:
		case errors.As(err, &detected):
			problems = append(problems, secretProblem(paths[i], detected))
		default:
			return http.StatusInternalServerError, err.Error(), nil
		}
	}
	if len(problems) > 0 {
		return http.StatusUnprocessableEntity, "", problems
	}
	return 0, "", nil
}

func secretProblem(path string, d *service.SecretDetectedError) view.UploadProblem {
	reason := "holds a secret: " + view.SecretTypeLabel(d.Type) + " on line " + strconv.Itoa(d.Line)
	if d.More > 0 {
		reason += fmt.Sprintf(", and %d more", d.More)
	}
	if d.Revoked {
		reason += ". It was a Cloudzilla access token, and it has been revoked"
	}
	return view.UploadProblem{Path: path, Reason: reason, AlertURL: pathOf(d.URL)}
}
