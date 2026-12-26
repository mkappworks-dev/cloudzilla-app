package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func (h *Handler) PageImportRepo(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	q := r.URL.Query()
	on := func(name string) bool { return q.Get(name) != "" }
	h.renderImportForm(w, r, claims, view.ImportForm{
		URL: q.Get("url"), Owner: q.Get("owner"), Name: q.Get("name"), Provider: q.Get("provider"), Private: true,
		Issues: on("issues"), Pulls: on("pulls"), Wiki: on("wiki"), Releases: on("releases"), Discussions: on("discussions"), Packages: on("packages"),
	}, http.StatusOK, "")
}

func (h *Handler) renderImportForm(w http.ResponseWriter, r *http.Request, claims middleware.Claims, form view.ImportForm, status int, msg string) {
	ctx := r.Context()
	orgs, err := h.Services.Org.ListOwnedByUser(ctx, claims.UserID)
	if err != nil {
		slog.Error("list owned orgs", "error", err)
		orgs = []model.Organization{}
	}
	if !slices.ContainsFunc(orgs, func(o model.Organization) bool { return o.Name == form.Owner }) {
		form.Owner = claims.Username
	}
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
	}
	h.render(w, r, pages.RepoImport(view.RepoImportData{
		BasePage:        withAccountSubnav(basePage(r, h.Services), "repositories", h.accountCounts(ctx, claims.UserID)),
		OwnedOrgs:       orgs,
		Form:            form,
		MirrorIntervals: h.mirrorIntervalOptions(form.MirrorInterval),
		Error:           msg,
	}))
}

func (h *Handler) mirrorIntervalOptions(chosen string) []view.IntervalOption {
	if !h.Services.Mirror.Enabled() {
		return nil
	}
	choices := h.Services.Mirror.IntervalChoices()
	known := slices.ContainsFunc(choices, func(c service.MirrorIntervalChoice) bool { return c.Value == chosen })
	var opts []view.IntervalOption
	for _, c := range choices {
		opts = append(opts, view.IntervalOption{Value: c.Value, Label: c.Label, Selected: c.Default && !known || c.Value == chosen})
	}
	return opts
}

func (h *Handler) PageImportStatus(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	h.renderImportStatus(w, r, claims, chi.URLParam(r, "id"), http.StatusOK, "")
}

func (h *Handler) renderImportStatus(w http.ResponseWriter, r *http.Request, claims middleware.Claims, id string, status int, retryError string) {
	ctx := r.Context()
	job, err := h.Services.Import.Get(ctx, claims.UserID, id)
	if err != nil {
		if !errors.Is(err, service.ErrImportNotFound) {
			slog.Error("load import", "job_id", id, "error", err)
		}
		h.NotFound(w, r)
		return
	}
	poll := r.Header.Get("HX-Request") == "true"
	if !poll {
		if err := h.Services.Import.MarkSeen(ctx, job, claims.UserID); err != nil {
			slog.Error("mark import seen", "job_id", id, "error", err)
		}
	}
	// Anything the importer has to read keeps them on this page.
	if job.Status == service.ImportDone && job.Warning == "" && !job.HasMetadata() {
		repoURL := "/" + job.Owner + "/" + job.Name
		if !poll {
			http.Redirect(w, r, repoURL, http.StatusSeeOther)
			return
		}
		w.Header().Set("HX-Redirect", repoURL)
	} else if poll && job.Stopped() {
		w.Header().Set("HX-Refresh", "true")
	}
	report, err := h.Services.Import.Report(ctx, job)
	if err != nil {
		slog.Error("load import report", "job_id", id, "error", err)
	}
	data := view.RepoImportStatusData{
		Job: job, Kinds: view.ImportKindRows(job, report.Counts), Problems: view.ImportProblems(report.Problems),
		LeftOut: report.LeftOut, Listed: len(report.Problems), TotalProblems: report.TotalProblems, RetryError: retryError,
	}
	if poll {
		h.render(w, r, pages.RepoImportStatusPoll(data))
		return
	}
	if data.CanRetry, err = h.Services.Import.CanRetry(ctx, job, claims.UserID); err != nil {
		slog.Error("check import retry", "job_id", id, "error", err)
	}
	data.BasePage = withAccountSubnav(basePage(r, h.Services), "repositories", h.accountCounts(ctx, claims.UserID))
	if status != http.StatusOK {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
	}
	h.render(w, r, pages.RepoImportStatus(data))
}

func (h *Handler) importOf(ctx context.Context, repo *model.Repository, viewerID *int64, canManage bool) (banner *view.ImportBanner, from *view.ImportedFrom) {
	job, err := h.Services.Import.ForRepo(ctx, repo.ID)
	if err != nil {
		slog.Warn("repo page: load import failed", "repo_id", repo.ID, "error", err)
	}
	if job == nil {
		return nil, nil
	}
	host, statusURL := view.ImportHost(job.SourceURL), ""
	if canManage || viewerID != nil && job.UserID == *viewerID {
		statusURL = "/repos/import/" + job.ID
		if job.HasMetadata() || job.Warning != "" || job.Status != model.ImportDone {
			from = &view.ImportedFrom{Host: host, StatusURL: statusURL}
		}
	}
	if job.HasMetadata() && !job.Finished() {
		banner = &view.ImportBanner{Host: host, Missing: view.ImportedThings(*job), Paused: job.Status == model.ImportPaused, StatusURL: statusURL}
	}
	return banner, from
}
