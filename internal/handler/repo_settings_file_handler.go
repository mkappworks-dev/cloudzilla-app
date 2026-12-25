package handler

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
)

const SettingsImportBodyBytes = service.MaxSettingsFileBytes + 64<<10

func (h *Handler) ExportRepoSettings(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	scope := service.SettingsFileScope(r.URL.Query().Get("only"))
	if !scope.Valid() {
		http.Error(w, "only must be branches", http.StatusBadRequest)
		return
	}
	name, data, err := h.Services.RepoSettingsFile.Export(r.Context(), repo, userID, scope)
	if err != nil {
		slog.Error("settings: export failed", "repo_id", repo.ID, "error", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "application/json; charset=utf-8")
	hd.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (h *Handler) PreviewRepoSettingsImport(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	in, d, err := readSettingsImport(r, repo)
	if err == nil {
		d.Plan, err = h.Services.RepoSettingsFile.Preview(r.Context(), repo, userID, in)
	}
	h.renderSettingsImport(w, r, d, err)
}

func (h *Handler) ImportRepoSettings(w http.ResponseWriter, r *http.Request) {
	repo, userID, ok := h.manageableRepo(w, r)
	if !ok {
		return
	}
	claims, _ := middleware.ClaimsFromContext(r.Context())
	in, d, err := readSettingsImport(r, repo)
	if err == nil {
		d.Plan, err = h.Services.RepoSettingsFile.Import(r.Context(), repo, userID, claims.Username, in, r.FormValue("digest"))
	}
	if errors.Is(err, service.ErrSettingsPlanStale) {
		d.Stale, err = true, nil
	}
	if err != nil || d.Stale || d.NothingToDo() {
		w.Header().Set("HX-Retarget", "#"+d.ID()+"-view")
		h.renderSettingsImport(w, r, d, err)
		return
	}
	section := "#general"
	if d.Branches {
		section = "#branches"
	}
	redirectAfterSave(w, r, d.SettingsURL()+section)
}

func readSettingsImport(r *http.Request, repo *model.Repository) (service.SettingsImport, view.SettingsImportData, error) {
	in := service.SettingsImport{Scope: service.SettingsFileScope(r.URL.Query().Get("only"))}
	d := view.SettingsImportData{Owner: repo.OwnerName, RepoName: repo.Name, Branches: in.Scope == service.SettingsFileBranches}
	if !in.Scope.Valid() {
		return in, d, &service.SettingsFileError{Text: "only must be branches"}
	}
	if r.MultipartForm == nil {
		if err := r.ParseMultipartForm(SettingsImportBodyBytes); err != nil {
			return in, d, err
		}
	}
	in.Replace = r.FormValue("replace") == "on"
	d.Replace = in.Replace
	file, head, err := r.FormFile("file")
	if err != nil {
		return in, d, err
	}
	defer func() { _ = file.Close() }()
	d.FileName = head.Filename
	in.File, err = io.ReadAll(file)
	return in, d, err
}

func (h *Handler) renderSettingsImport(w http.ResponseWriter, r *http.Request, d view.SettingsImportData, err error) {
	var bad *service.SettingsFileError
	var tooBig *http.MaxBytesError
	switch {
	case err == nil:
	case errors.As(err, &bad):
		d.Error = strings.TrimSuffix(bad.Error(), ".") + "."
	case errors.As(err, &tooBig), errors.Is(err, multipart.ErrMessageTooLarge):
		d.Error = "The file is larger than 1 MB."
	case errors.Is(err, http.ErrMissingFile), errors.Is(err, http.ErrNotMultipart):
		d.Error = "Choose a JSON file first."
	default:
		slog.Error("settings: import failed", "owner", d.Owner, "repo", d.RepoName, "error", err)
		d.Error = "Something went wrong."
	}
	if err != nil {
		d.Plan = nil
	}
	h.render(w, r, fragments.SettingsImportView(d))
}
