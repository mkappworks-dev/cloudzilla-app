package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

const deploymentsPageSize = 20

func environmentsURL(repo *model.Repository) string { return actionsBase(repo) + "/environments" }

func (h *Handler) environmentSettingsURL(r *http.Request, repo *model.Repository) (canManage bool, url string) {
	viewer := viewerOf(r)
	if viewer == nil || !h.Services.Repo.CanManage(r.Context(), repo, *viewer) {
		return false, ""
	}
	return true, "/" + repo.OwnerName + "/" + repo.Name + "/settings#environments"
}

func (h *Handler) PageActionsEnvironments(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.readableRepoPage(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ctx := r.Context()
	states, err := h.Services.WorkflowRun.EnvironmentStates(ctx, refs)
	if err != nil {
		slog.Error("PageActionsEnvironments", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	canManage, settings := h.environmentSettingsURL(r, repo)
	d := view.ActionsEnvironmentsData{BasePage: h.withRepoSubnav(ctx, basePage(r, h.Services), repo, "actions", canManage),
		Owner: repo.OwnerName, RepoName: repo.Name, ActionsURL: actionsBase(repo), SettingsURL: settings}
	var shown []service.Deployment
	for _, st := range states {
		for _, dep := range []*service.Deployment{st.Live, st.Latest} {
			if dep != nil {
				shown = append(shown, *dep)
			}
		}
	}
	rows, err := h.deploymentRows(ctx, refs, repo, shown)
	if err != nil {
		slog.Error("PageActionsEnvironments: rows", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	next := func(dep *service.Deployment) *view.DeploymentRow {
		if dep == nil {
			return nil
		}
		row := rows[0]
		rows = rows[1:]
		return &row
	}
	for _, st := range states {
		v := view.EnvironmentStateView{Name: st.Name, URL: environmentsURL(repo) + "/" + st.Name}
		v.Live = next(st.Live)
		v.Latest = next(st.Latest)
		d.Environments = append(d.Environments, v)
	}
	h.render(w, r, pages.ActionsEnvironments(d))
}

func (h *Handler) PageActionsEnvironment(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.readableRepoPage(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"))
	if !ok {
		return
	}
	refs, ok := h.refView(w, r, repo)
	if !ok {
		return
	}
	ctx := r.Context()
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	history, err := h.Services.WorkflowRun.EnvironmentHistory(ctx, refs, chi.URLParam(r, "name"), page, deploymentsPageSize)
	if errors.Is(err, service.ErrEnvironmentNotFound) {
		h.NotFound(w, r)
		return
	}
	var rows []view.DeploymentRow
	if err == nil {
		rows, err = h.deploymentRows(ctx, refs, repo, history.Deployments)
	}
	if err != nil {
		slog.Error("PageActionsEnvironment", "repo_id", repo.ID, "error", err)
		h.ServerError(w, r)
		return
	}
	for i := range rows {
		rows[i].Live = history.Deployments[i].Job.ID == history.LiveJobID
	}
	canManage, settings := h.environmentSettingsURL(r, repo)
	d := view.ActionsEnvironmentData{BasePage: h.withRepoSubnav(ctx, basePage(r, h.Services), repo, "actions", canManage),
		Owner: repo.OwnerName, RepoName: repo.Name, ActionsURL: actionsBase(repo), ListURL: environmentsURL(repo), SettingsURL: settings,
		Name: history.Name, Deleted: history.Deleted, Deployments: rows, Page: page}
	self := d.ListURL + "/" + d.Name
	if page > 1 {
		d.PrevURL = self + "?page=" + strconv.Itoa(page-1)
	}
	if history.More {
		d.NextURL = self + "?page=" + strconv.Itoa(page+1)
	}
	h.render(w, r, pages.ActionsEnvironment(d))
}

func (h *Handler) deploymentRows(ctx context.Context, seen service.RefView, repo *model.Repository, ds []service.Deployment) ([]view.DeploymentRow, error) {
	runs, shas, ids := make([]model.WorkflowRun, len(ds)), make([]string, len(ds)), make([]int64, len(ds))
	for i, d := range ds {
		runs[i], shas[i], ids[i] = d.Run, d.Run.SHA, d.Run.ID
	}
	reviews, err := h.Services.WorkflowRun.DeploymentReviews(ctx, ids)
	if err != nil {
		return nil, err
	}
	refs := h.Services.WorkflowRun.LoadRunRefs(ctx, runs)
	subjects := h.Services.Code.CommitSubjects(ctx, seen, shas)
	rows := make([]view.DeploymentRow, len(ds))
	for i := range ds {
		run, job := &ds[i].Run, &ds[i].Job
		row := &rows[i]
		row.RunRow = view.RunRow{
			Number: run.Number, URL: actionsBase(repo) + "/runs/" + strconv.Itoa(run.Number) + "?job=" + strconv.FormatInt(job.ID, 10) + "#job",
			Title: subjects[run.SHA], WorkflowName: run.WorkflowName, Status: jobDisplay(run, job), Ref: runRefName(run, refs),
			SHA: shortSHA(run.SHA), SHAURL: codeurl.Path(repo.OwnerName, repo.Name, "commit", run.SHA, ""), Duration: "—", Started: *job.GateAt,
		}
		if row.Title == "" {
			row.Title = run.WorkflowName
		}
		if job.StartedAt != nil {
			row.Duration = spanText(*job.StartedAt, job.FinishedAt)
		}
		if job.Status == model.CIStatusWaiting {
			row.Badge, row.BadgeWarning = components.RunStatusLabel(row.Status), true
		}
		row.Trigger, row.PullNumber, row.PullBy = runTrigger(run, refs)
		row.Queue = run.Event == model.RunEventQueue
		if row.PullNumber > 0 {
			row.PullURL = "/" + repo.OwnerName + "/" + repo.Name + "/pulls/" + strconv.Itoa(row.PullNumber)
		}
		runReviews := reviewsOfRun(reviews, run.ID)
		row.Job, row.Address = job.Name, job.EnvironmentURL
		// The badge and the decision say these two already.
		rejected := slices.ContainsFunc(runReviews, func(v model.DeploymentReview) bool {
			return v.Attempt == job.Attempt && v.Decision == model.DeploymentRejected && strings.EqualFold(v.Environment, job.Environment)
		})
		if job.Status != model.CIStatusSuccess && !job.AwaitsReview() && !rejected {
			row.Note = job.Message
		}
		row.Decisions = decisionViews(runReviews, job.Attempt, job.Environment)
	}
	return rows, nil
}

func reviewsOfRun(reviews []model.DeploymentReview, runID int64) []model.DeploymentReview {
	var out []model.DeploymentReview
	for _, v := range reviews {
		if v.RunID == runID {
			out = append(out, v)
		}
	}
	return out
}
