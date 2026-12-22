package handler

import (
	"cmp"
	"context"
	"encoding/json"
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
	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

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

		CommitTarget: h.targetFromForm(r.Context(), repo, ref, form.values.Get),
		RefExists:    h.refExists(r.Context(), repo, ref),
		MaxBodyBytes: MaxUploadBodyBytes,
	}
	data.Chosen, data.ChosenPartial = form.chosen(stop != nil)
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
		upd, err = h.Services.Code.CommitFilesOnNewBranch(r.Context(), owner, repoName, ref, data.NewBranch, files, author, message)
	} else {
		upd, err = h.Services.Code.CommitFiles(r.Context(), owner, repoName, ref, files, author, message)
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
	h.Services.Push.AfterWebCommit(r.Context(), repo, webCommitActor(claims), upd)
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

// MaxUploadCheckBytes caps the UploadCheck body: MaxUploadFiles paths at their longest, escaped as JSON.
const MaxUploadCheckBytes = 1 << 20

// UploadCheck handles POST /{owner}/{repo}/upload-check/{ref}: it answers which of the listed paths already hold a
// file on the branch, for the Upload files list to mark before the commit.
func (h *Handler) UploadCheck(w http.ResponseWriter, r *http.Request) {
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
	var in struct {
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Paths) > service.MaxUploadFiles {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid list of paths"})
		return
	}
	replaced, err := h.Services.Code.ReplacedFiles(r.Context(), owner, repoName, cmp.Or(routeRefPath(r), repo.DefaultBranch), in.Paths)
	if err != nil {
		slog.Error("upload check failed", "owner", owner, "repo", repoName, "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to check the branch"})
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"replaced": replaced})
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
	// refused is the name of the file part the read stopped at, which files leaves out.
	refused string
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
				form.refused = part.FileName()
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

// chosen names the files the form carried, as the uploader picked them. The file_path fields come before the files and
// name every one; without them, a read that stopped early knows the names only up to the file it stopped at (partial).
func (form *uploadForm) chosen(stopped bool) (names []string, partial bool) {
	if len(form.paths) > 0 && len(form.paths) >= len(form.files) {
		return form.paths, false
	}
	names = make([]string, len(form.files), len(form.files)+1)
	for i, f := range form.files {
		names[i] = f.name
	}
	if form.refused != "" {
		names = append(names, form.refused)
	}
	return names, stopped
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
