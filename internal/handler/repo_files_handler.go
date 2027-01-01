package handler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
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
	maxNewFileBytes = 25 << 20
	// The largest contents plus room for the other fields.
	MaxNewFileBodyBytes = maxNewFileBytes + 1<<20
	// A full batch plus each part's headers, a file_path per file and the fields.
	MaxUploadBodyBytes = service.MaxUploadBatchBytes + 1<<20
	// go-git inflates a packed blob whole before the first byte can be read, so this bounds a raw request's memory.
	maxRawBlobBytes  = 25 << 20
	maxEditFileBytes = 1 << 20
	// A textarea sends every line break as CRLF, which can double a file's bytes. CSRF parses a browser's form under the global
	// cap first, so SubmitEditFile also checks Content-Length.
	MaxEditFileBodyBytes = 2*maxEditFileBytes + 1<<20
)

var fileTooLargeMsg = fmt.Sprintf("files are limited to %d MB", maxNewFileBytes>>20)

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
	var err error
	codeNavigation := r.Form.Has("allow_code_navigation")
	if codeNavigation {
		on, parseErr := strconv.ParseBool(r.FormValue("allow_code_navigation"))
		if parseErr != nil {
			writeError(w, http.StatusBadRequest, "allow_code_navigation must be true or false")
			return
		}
		err = h.Services.Repo.SetCodeNavigation(r.Context(), repo, claims.UserID, on)
	}
	// A request without any field clears all three, which clients may rely on (ADR 0016).
	if err == nil && (!codeNavigation || hasRepoMeta(r.Form)) {
		err = h.Services.Repo.UpdateMeta(r.Context(), repo.ID, claims.UserID,
			r.FormValue("description"), r.FormValue("website"), r.FormValue("license"))
	}
	if err != nil {
		if errors.Is(err, service.ErrForbidden) {
			writeError(w, http.StatusForbidden, "you do not have permission to edit this repository")
		} else if errors.Is(err, service.ErrCodeNavigationOff) {
			writeError(w, http.StatusUnprocessableEntity, err.Error())
		} else {
			slog.Error("repo: update meta failed", "owner", owner, "repo", repoName, "error", err)
			writeError(w, http.StatusInternalServerError, "failed to update repository")
		}
		return
	}
	w.Header().Set("HX-Refresh", "true")
	w.WriteHeader(http.StatusNoContent)
}

func hasRepoMeta(form url.Values) bool {
	return form.Has("description") || form.Has("website") || form.Has("license")
}

// Moves directories, so it takes no other field with it.
func (h *Handler) renameRepo(w http.ResponseWriter, r *http.Request, repo *model.Repository, claims middleware.Claims) {
	if hasRepoMeta(r.Form) || r.Form.Has("allow_code_navigation") {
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
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}

	if _, _, err := h.Services.Code.ResolveRef(r.Context(), refs, ref); err != nil {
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
	out := &downloadResponse{ResponseWriter: w, contentType: "application/zip", filename: repoName + "-" + label + ".zip"}
	err = h.Services.Code.ArchiveZip(r.Context(), refs, ref, out)
	switch {
	case err == nil:
	case errors.Is(err, service.ErrTreeTooLarge):
		http.Error(w, "This repository has too many files and folders to download as an archive. Clone it with git instead.", http.StatusRequestEntityTooLarge)
	default:
		slog.Error("archive zip failed", "owner", owner, "repo", repoName, "ref", ref, "error", err)
		if out.started {
			// The status is sent. Only a broken connection tells the client that the file is not complete.
			panic(http.ErrAbortHandler)
		}
		http.Error(w, "failed to build archive", http.StatusInternalServerError)
	}
}

var imageContentTypes = map[string]string{
	".avif": "image/avif",
	".bmp":  "image/bmp",
	".gif":  "image/gif",
	".ico":  "image/x-icon",
	".jpeg": "image/jpeg",
	".jpg":  "image/jpeg",
	".png":  "image/png",
	".svg":  "image/svg+xml",
	".webp": "image/webp",
}

func rawContentType(path string, isBinary bool) string {
	ext := strings.ToLower(pathpkg.Ext(path))
	if ct, ok := imageContentTypes[ext]; ok && (isBinary || ext == ".svg") {
		return ct
	}
	if isBinary {
		return "application/octet-stream"
	}
	return "text/plain; charset=utf-8"
}

func isImagePath(path string) bool {
	_, ok := imageContentTypes[strings.ToLower(pathpkg.Ext(path))]
	return ok
}

// Images go out with their own type, other text as text/plain and the rest as an octet stream, all sandboxed, so an
// uploaded .html or .svg can't run script on the forge's origin.
func (h *Handler) RawFile(w http.ResponseWriter, r *http.Request) {
	owner := chi.URLParam(r, "owner")
	repoName := chi.URLParam(r, "repo")
	repo, err := h.Services.Repo.Get(r.Context(), owner, repoName)
	if err != nil || !h.Services.Repo.CanRead(r.Context(), repo, viewerOf(r)) {
		h.NotFound(w, r)
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ref, path := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))

	blob, err := h.Services.Code.OpenRawBlob(r.Context(), refs, ref, path, maxRawBlobBytes)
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
		if h.serveRawLFS(w, r, repo, path, data) {
			return
		}
		blob.ReadCloser = io.NopCloser(bytes.NewReader(data))
	}

	w.Header().Set("Content-Type", rawContentType(path, blob.IsBinary))
	w.Header().Set("Content-Length", strconv.FormatInt(blob.Size, 10))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if _, err := io.Copy(w, blob); err != nil {
		slog.Error("raw file stream failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
	}
}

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
	refs, ok := h.refView(w, r, repo)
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
		RefExists:    h.refExists(r.Context(), refs, repo, ref),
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
		if data.NewBranch, data.BranchError = h.newBranchName(r.Context(), refs, repo, claims.Username, data.CommitTarget); data.BranchError != "" {
			refuse(http.StatusUnprocessableEntity, "")
			return
		}
		upd, err = h.Services.Code.CommitFileOnNewBranch(r.Context(), refs, ref, data.NewBranch, path, content, author, message, h.pushRuleCheck(r.Context(), repo, data.NewBranch, claims.UserID, service.ByPerson))
	} else {
		upd, err = h.Services.Code.CommitFile(r.Context(), refs, ref, path, content, author, message, h.pushRuleCheck(r.Context(), repo, ref, claims.UserID, service.ByPerson))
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
		case errors.Is(err, service.ErrInvalidFilePath), errors.Is(err, service.ErrFileUnchanged), service.IsRuleRefusal(err):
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

// Parses in memory since the body limit bounds it. ParseForm goes first because, on a urlencoded body, ParseMultipartForm
// reports ErrNotMultipart in place of ParseForm's error.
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

func ctxUserID(ctx context.Context) int64 {
	if claims, ok := middleware.ClaimsFromContext(ctx); ok {
		return claims.UserID
	}
	return 0
}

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

// A nil file with ok set means the path holds no file now.
func (h *Handler) branchFile(w http.ResponseWriter, r *http.Request, refs service.RefView, ref, path string) (file *service.BranchFile, ok bool) {
	if path == "" {
		h.NotFound(w, r)
		return nil, false
	}
	f, err := h.Services.Code.GetBranchFile(r.Context(), refs, ref, path, maxEditFileBytes)
	switch {
	case err == nil:
		return f, true
	case errors.Is(err, object.ErrFileNotFound):
		return nil, true
	case errors.Is(err, service.ErrRefNotFound) || errors.Is(err, service.ErrEmptyRepo):
		h.NotFound(w, r)
	default:
		slog.Error("edit file: read failed", "path", r.URL.Path, "ref", ref, "file", path, "error", err)
		http.Error(w, "failed to read file", http.StatusInternalServerError)
	}
	return nil, false
}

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
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ref, path := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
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
	file, ok := h.branchFile(w, r, refs, ref, path)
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
		PathRefusal:  h.pathRefusal(r.Context(), repo, path),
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
		current, ok := h.branchFile(w, r, refs, ref, path)
		if !ok {
			return
		}
		msg := "This file changed on " + ref + " after you opened it, so your changes weren't committed."
		if current == nil {
			msg = "This file was deleted or moved on " + ref + " after you opened it, so your changes weren't committed."
		}
		rec := h.recoverEdit(r.Context(), refs, ref, path, data.BlobSHA, data.Content, current)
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
			data.Upstream = h.upstreamDiff(r.Context(), refs, ref, path, data.UpstreamSHA, file)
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
		if data.NewBranch, data.BranchError = h.newBranchName(r.Context(), refs, repo, claims.Username, data.CommitTarget); data.BranchError != "" {
			refuse(http.StatusUnprocessableEntity, "")
			return
		}
		upd, err = h.Services.Code.EditFileOnNewBranch(r.Context(), refs, ref, data.NewBranch, path, newPath, data.BlobSHA, []byte(content), author, message, h.pushRuleCheck(r.Context(), repo, data.NewBranch, claims.UserID, service.ByPerson))
	} else {
		upd, err = h.Services.Code.EditFile(r.Context(), refs, ref, path, newPath, data.BlobSHA, []byte(content), author, message, h.pushRuleCheck(r.Context(), repo, ref, claims.UserID, service.ByPerson))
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
	case errors.Is(err, service.ErrInvalidFilePath), service.IsRuleRefusal(err):
		refuse(http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, service.ErrFileUnchanged):
		refuse(http.StatusUnprocessableEntity, editUnchangedMsg)
	default:
		slog.Error("edit file failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
		http.Error(w, "failed to commit the file", http.StatusInternalServerError)
	}
}

// Returns 0 to go on. A detected secret fills *block and leaves the message empty; any other failure comes back as the
// message.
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

func (h *Handler) submittedTarget(r *http.Request, repo *model.Repository, ref string) view.CommitTarget {
	return h.targetFromForm(r.Context(), repo, ref, r.FormValue)
}

func (h *Handler) targetFromForm(ctx context.Context, repo *model.Repository, ref string, value func(string) string) view.CommitTarget {
	t := view.CommitTarget{
		Target:          value("target"),
		NewBranch:       strings.TrimSpace(value("new_branch")),
		SuggestedBranch: value("suggested_branch"),
		DirectRefusal:   h.directRefusal(ctx, repo.ID, ref),
		MessagePattern:  h.messagePattern(ctx, repo),
	}
	if t.NewBranch == "" {
		t.NewBranch = t.SuggestedBranch
	}
	return t
}

func patchBranchPrefix(username string) string { return username + "-patch-" }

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

// A failed lookup says nothing: submit checks again.
func (h *Handler) messagePattern(ctx context.Context, repo *model.Repository) string {
	rules, err := h.Services.PushRule.Get(ctx, repo.ID)
	if err != nil {
		slog.Error("load push rules", "repo_id", repo.ID, "error", err)
		return ""
	}
	return rules.CommitMessagePattern
}

// A failed lookup says nothing: submit checks again.
func (h *Handler) pathRefusal(ctx context.Context, repo *model.Repository, path string) string {
	refusal, err := h.Services.PushRule.PathRefusal(ctx, repo, ctxUserID(ctx), path)
	if err != nil {
		slog.Error("load push rules", "repo_id", repo.ID, "error", err)
	}
	if refusal == nil {
		return ""
	}
	return refusal.Error()
}

func (h *Handler) newBranchName(ctx context.Context, refs service.RefView, repo *model.Repository, username string, data view.CommitTarget) (name, problem string) {
	name = data.NewBranch
	if name == "" {
		return name, "Enter a name for the new branch."
	}
	if err := gitref.ValidateBranchName(name); err != nil {
		return name, err.Error()
	}
	exists, err := h.Services.Code.BranchExists(ctx, refs, name)
	if errors.Is(err, service.ErrRefNameUnavailable) {
		return name, "This name isn't available. Pick another name."
	}
	if err != nil {
		slog.Error("web commit: branch lookup failed", "owner", repo.OwnerName, "repo", repo.Name, "branch", name, "error", err)
		return name, "Couldn't check whether that branch exists."
	}
	if exists && name == data.SuggestedBranch {
		if name, err = h.Services.Code.FreeBranchName(ctx, refs, patchBranchPrefix(username)); err != nil {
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

// Refusals are JSON so htmx shows a toast.
func (h *Handler) EditPreview(w http.ResponseWriter, r *http.Request) {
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
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ref, path := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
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
	file, err := h.Services.Code.GetBranchFile(r.Context(), refs, ref, path, maxEditFileBytes)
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

// Refusals are JSON so htmx shows a toast.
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
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ref, _ := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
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
	switch _, err := h.Services.Code.GetBranchFile(r.Context(), refs, ref, path, maxEditFileBytes); {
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

// Refusals are JSON so htmx shows a toast.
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
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ref, path := h.Services.Code.SplitRefPath(r.Context(), refs, routeRefPath(r))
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

	dir, upd, err := h.Services.Code.DeleteFile(r.Context(), refs, ref, path, r.FormValue("blob_sha"), author, message, h.pushRuleCheck(r.Context(), repo, ref, claims.UserID, service.ByPerson))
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
	case service.IsRuleRefusal(err):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		slog.Error("delete file failed", "owner", owner, "repo", repoName, "ref", ref, "path", path, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to delete the file")
	}
}

// Drops the scheme and host the service built from server.base_url, so the link stays on the host the viewer is using.
func pathOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.RequestURI()
}
