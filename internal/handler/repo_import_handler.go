package handler

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

type startImportRequest struct {
	CloneURL     string `json:"clone_url"`
	AuthUsername string `json:"auth_username"`
	AuthToken    string `json:"auth_token"`
	Owner        string `json:"owner"`
	Name         string `json:"name"`
	Description  string `json:"description"`
	Private      bool   `json:"private"`
	Mirror       bool   `json:"mirror"`
	// A Go duration such as "8h"; empty means mirror.default_interval.
	MirrorInterval  string   `json:"mirror_interval"`
	Provider        string   `json:"provider"`
	Include         []string `json:"include"`
	PublicConfirmed bool     `json:"public_confirmed"`
}

type importJobResponse struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	Owner     string `json:"owner"`
	Name      string `json:"name"`
	Progress  string `json:"progress,omitempty"`
	Error     string `json:"error,omitempty"`
	Warning   string `json:"warning,omitempty"`
	StatusURL string `json:"status_url"`

	ResumeAt      *time.Time          `json:"resume_at,omitempty"`
	Counts        []importCountJSON   `json:"counts,omitempty"`
	Problems      []importProblemJSON `json:"problems,omitempty"`
	TotalProblems int                 `json:"total_problems,omitempty"`
	LeftOut       []importLeftOutJSON `json:"left_out,omitempty"`
}

type importCountJSON struct {
	Kind     model.ImportKind `json:"kind"`
	Done     int              `json:"done"`
	Problems int              `json:"problems"`
	LeftOut  int              `json:"left_out"`
	Total    *int             `json:"total,omitempty"`
}

type importProblemJSON struct {
	Kind      model.ImportKind `json:"kind"`
	Reason    string           `json:"reason"`
	SourceURL string           `json:"source_url,omitempty"`
}

type importLeftOutJSON struct {
	Kind   model.ImportKind `json:"kind"`
	Reason string           `json:"reason"`
	Count  int              `json:"count"`
}

func importJobJSON(j service.ImportJob) importJobResponse {
	return importJobResponse{
		ID: j.ID, Status: string(j.Status), Owner: j.Owner, Name: j.Name,
		Progress: j.Progress, Error: j.Error, Warning: j.Warning, StatusURL: "/repos/import/" + j.ID, ResumeAt: j.ResumeAt,
	}
}

func (r *importJobResponse) addReport(report model.ImportReport) {
	for _, c := range report.Counts {
		r.Counts = append(r.Counts, importCountJSON{Kind: c.Kind, Done: c.Done, Problems: c.Problems, LeftOut: c.LeftOut, Total: c.Total})
	}
	for _, p := range report.Problems {
		r.Problems = append(r.Problems, importProblemJSON{Kind: p.Kind, Reason: p.Reason, SourceURL: p.SourceURL})
	}
	for _, l := range report.LeftOut {
		r.LeftOut = append(r.LeftOut, importLeftOutJSON{Kind: l.Kind, Reason: l.Reason, Count: l.Count})
	}
	r.TotalProblems = report.TotalProblems
}

func (h *Handler) StartImport(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req startImportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	var interval time.Duration
	if req.Mirror && req.MirrorInterval != "" {
		d, err := time.ParseDuration(req.MirrorInterval)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, `mirror_interval must be a duration such as "8h"`)
			return
		}
		interval = d
	}
	start := service.ImportRequest{
		CloneURL:        req.CloneURL,
		AuthUsername:    req.AuthUsername,
		AuthToken:       req.AuthToken,
		Owner:           req.Owner,
		Name:            req.Name,
		Description:     req.Description,
		Private:         req.Private,
		Mirror:          req.Mirror,
		MirrorInterval:  interval,
		Provider:        req.Provider,
		PublicConfirmed: req.PublicConfirmed,
	}
	for _, what := range req.Include {
		switch what {
		case "issues":
			start.Issues = true
		case "pulls":
			start.Pulls = true
		case "wiki":
			start.Wiki = true
		case "releases":
			start.Releases = true
		case "discussions":
			start.Discussions = true
		case "packages":
			start.Packages = true
		default:
			writeError(w, http.StatusUnprocessableEntity, "include takes issues, pulls, wiki, releases, discussions and packages")
			return
		}
	}
	job, err := h.startImport(r, claims, start)
	if err != nil {
		status, msg := importRefusal(claims.UserID, err)
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusAccepted, importJobJSON(job))
}

func (h *Handler) startImport(r *http.Request, claims middleware.Claims, req service.ImportRequest) (service.ImportJob, error) {
	job, err := h.Services.Import.Start(r.Context(), claims.UserID, claims.Username, req)
	if err != nil {
		return job, err
	}
	// Recorded at start, not on success: a refused request to a private address belongs in the log.
	action, meta := model.AuditActionRepoImport, map[string]any{"owner": job.Owner, "source_url": job.SourceURL, "job_id": job.ID}
	if job.HasMetadata() {
		meta["with"] = view.ImportedThings(job)
	}
	if job.Mirror {
		action, meta["interval"] = model.AuditActionRepoMirrorCreate, job.MirrorInterval.String()
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, action, model.AuditTargetRepo, 0, job.Name, meta)
	return job, nil
}

func importRefusal(userID int64, err error) (status int, msg string) {
	switch {
	case errors.Is(err, service.ErrQuotaReached):
		return http.StatusForbidden, err.Error()
	case errors.Is(err, service.ErrImportURL), errors.Is(err, service.ErrImportURLUserinfo),
		errors.Is(err, service.ErrImportCredentials), errors.Is(err, service.ErrImportInsecureToken),
		errors.Is(err, service.ErrImportProviderUnknown), errors.Is(err, service.ErrImportSourcePath),
		errors.Is(err, service.ErrImportTokenRequired), errors.Is(err, service.ErrImportTokenAgain),
		errors.Is(err, service.ErrImportMirrorMetadata), errors.Is(err, service.ErrImportDiscussions), errors.Is(err, service.ErrImportPackages),
		errors.Is(err, service.ErrRepoNameTaken), errors.Is(err, service.ErrRepoNameReserved),
		errors.Is(err, service.ErrMirrorsDisabled), errors.Is(err, service.ErrMirrorInterval), errors.Is(err, service.ErrMirrorNoSecretKey):
		return http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, service.ErrInvalidRepoName):
		return http.StatusUnprocessableEntity, invalidRepoNameMessage
	case errors.Is(err, service.ErrForbidden):
		return http.StatusForbidden, "you can import only into your account or an organization you own"
	case errors.Is(err, service.ErrImportNotRetryable):
		return http.StatusConflict, err.Error()
	case errors.Is(err, service.ErrTooManyImports):
		return http.StatusTooManyRequests, err.Error()
	case errors.Is(err, service.ErrUserRenamed):
		return http.StatusConflict, accountRenamedMessage
	}
	slog.Error("start repo import", "user_id", userID, "error", err)
	return http.StatusInternalServerError, "failed to start the import"
}

const (
	importFormError  = "#import-form-error"
	importRetryError = "#import-retry-error"
)

func (h *Handler) ImportRepo(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	on := func(name string) bool { return r.PostForm.Get(name) != "" }
	form := view.ImportForm{
		URL: r.PostForm.Get("clone_url"), AuthUsername: r.PostForm.Get("auth_username"), Owner: r.PostForm.Get("owner"),
		Name: strings.TrimSpace(r.PostForm.Get("name")), Description: r.PostForm.Get("description"), Provider: r.PostForm.Get("provider"),
		Private: r.PostForm.Get("visibility") != "public", Mirror: on("mirror"), PublicConfirmed: on("public_confirmed"),
		MirrorInterval: r.PostForm.Get("mirror_interval"),
		Issues:         on("issues"), Pulls: on("pulls"), Wiki: on("wiki"), Releases: on("releases"), Discussions: on("discussions"), Packages: on("packages"),
	}
	var interval time.Duration
	if form.Mirror {
		interval, _ = time.ParseDuration(form.MirrorInterval)
	}
	job, err := h.startImport(r, claims, service.ImportRequest{
		CloneURL: form.URL, AuthUsername: form.AuthUsername, AuthToken: r.PostForm.Get("auth_token"),
		Owner: form.Owner, Name: form.Name, Description: form.Description, Private: form.Private,
		Mirror: form.Mirror, MirrorInterval: interval, Provider: form.Provider,
		Issues: form.Issues, Pulls: form.Pulls, Wiki: form.Wiki, Releases: form.Releases, Discussions: form.Discussions, Packages: form.Packages, PublicConfirmed: form.PublicConfirmed,
	})
	if err != nil {
		status, msg := importRefusal(claims.UserID, err)
		msg = sentence(msg)
		if r.Header.Get("HX-Request") == "true" {
			renderFormError(w, importFormError, msg)
			return
		}
		h.renderImportForm(w, r, claims, form, status, msg)
		return
	}
	redirectAfterSave(w, r, "/repos/import/"+job.ID)
}

func (h *Handler) CancelImport(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id := chi.URLParam(r, "id")
	seen, err := h.cancelImport(r, claims, id)
	if errors.Is(err, service.ErrImportNotFound) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		slog.Error("cancel import", "job_id", id, "user_id", claims.UserID, "error", err)
		h.ServerError(w, r)
		return
	}
	if !seen {
		redirectAfterSave(w, r, "/repos")
		return
	}
	redirectAfterSave(w, r, "/repos/import/"+id)
}

func (h *Handler) cancelImport(r *http.Request, claims middleware.Claims, id string) (seen bool, err error) {
	job, getErr := h.Services.Import.Get(r.Context(), claims.UserID, id)
	if err := h.Services.Import.Cancel(r.Context(), claims.UserID, id); err != nil || getErr != nil {
		return false, err
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoImportCancel, model.AuditTargetRepo,
		importedRepoID(job), job.Name, map[string]any{"owner": job.Owner, "job_id": job.ID})
	return true, nil
}

func (h *Handler) CancelImportJob(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	id := chi.URLParam(r, "id")
	switch _, err := h.cancelImport(r, claims, id); {
	case errors.Is(err, service.ErrImportNotFound):
		writeError(w, http.StatusNotFound, "import not found")
	case err != nil:
		slog.Error("cancel import", "job_id", id, "user_id", claims.UserID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to cancel the import")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) RetryImport(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id := chi.URLParam(r, "id")
	_, err := h.retryImport(r, claims, id, service.RetryRequest{
		AuthToken: r.PostForm.Get("auth_token"), PublicConfirmed: r.PostForm.Get("public_confirmed") != "",
	})
	if errors.Is(err, service.ErrImportNotFound) {
		h.NotFound(w, r)
		return
	}
	if err != nil {
		status, msg := importRefusal(claims.UserID, err)
		msg = sentence(msg)
		if r.Header.Get("HX-Request") == "true" {
			renderFormError(w, importRetryError, msg)
			return
		}
		h.renderImportStatus(w, r, claims, id, status, msg)
		return
	}
	redirectAfterSave(w, r, "/repos/import/"+id)
}

func (h *Handler) retryImport(r *http.Request, claims middleware.Claims, id string, req service.RetryRequest) (service.ImportJob, error) {
	job, err := h.Services.Import.Retry(r.Context(), claims.UserID, id, req)
	if err != nil {
		return job, err
	}
	h.Services.AuditLog.Record(r.Context(), r, claims.UserID, claims.Username, model.AuditActionRepoImportRetry, model.AuditTargetRepo,
		importedRepoID(job), job.Name, map[string]any{"owner": job.Owner, "source_url": job.SourceURL, "job_id": job.ID})
	return job, nil
}

func (h *Handler) RetryImportJob(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req struct {
		AuthToken       string `json:"auth_token"`
		PublicConfirmed bool   `json:"public_confirmed"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	job, err := h.retryImport(r, claims, chi.URLParam(r, "id"), service.RetryRequest{AuthToken: req.AuthToken, PublicConfirmed: req.PublicConfirmed})
	if errors.Is(err, service.ErrImportNotFound) {
		writeError(w, http.StatusNotFound, "import not found")
		return
	}
	if err != nil {
		status, msg := importRefusal(claims.UserID, err)
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusAccepted, importJobJSON(job))
}

func importedRepoID(job service.ImportJob) int64 {
	if job.RepoID == nil {
		return 0
	}
	return *job.RepoID
}

func sentence(msg string) string {
	if msg == "" {
		return msg
	}
	msg = strings.ToUpper(msg[:1]) + msg[1:]
	if !strings.HasSuffix(msg, ".") {
		msg += "."
	}
	return msg
}

func (h *Handler) GetImportJob(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	job, err := h.Services.Import.Get(r.Context(), claims.UserID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "import not found")
		return
	}
	report, err := h.Services.Import.Report(r.Context(), job)
	if err != nil {
		slog.Error("load import report", "job_id", job.ID, "error", err)
		writeError(w, http.StatusInternalServerError, "failed to load the import")
		return
	}
	out := importJobJSON(job)
	out.addReport(report)
	writeJSON(w, http.StatusOK, out)
}
