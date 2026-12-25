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

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

func (h *Handler) fillDeployments(ctx context.Context, d *view.ActionsRunData, repo *model.Repository, run *model.WorkflowRun, jobs []model.WorkflowJob, viewer *int64) error {
	if !slices.ContainsFunc(jobs, func(j model.WorkflowJob) bool { return j.GateAt != nil }) {
		return nil
	}
	reviews, err := h.Services.WorkflowRun.DeploymentReviews(ctx, []int64{run.ID})
	if err != nil {
		return err
	}
	gates, err := h.Services.WorkflowRun.DeploymentGates(ctx, repo, run, jobs, reviews, viewer)
	if err != nil {
		return err
	}
	for _, g := range gates {
		v := view.DeploymentGateView{Environment: g.Environment.Name, Attempt: run.Attempt, NeedsReview: g.NeedsReview,
			MayApprove: g.MayApprove, MayReject: g.MayReject, MayPass: g.MayPass, OwnRun: g.OwnRun}
		names := make([]string, len(g.Jobs))
		for i, j := range g.Jobs {
			names[i] = j.Name
		}
		v.Jobs = strings.Join(names, ", ")
		if !g.Until.IsZero() {
			v.Until = timefmt.DateTime(g.Until)
		}
		if g.Approval != nil {
			v.ApprovedBy = reviewerName(g.Approval)
		}
		v.HasReviewers = len(g.Environment.Reviewers) > 0
		// A public repository's Run page is open to everyone, and a team's name is for its organization.
		if d.CanWrite {
			for _, r := range g.Environment.Reviewers {
				v.Reviewers = append(v.Reviewers, r.Name)
			}
		}
		d.Gates = append(d.Gates, v)
	}
	at := map[string]int{}
	for _, j := range jobs {
		if j.GateAt == nil {
			continue
		}
		i, ok := at[j.Environment]
		if !ok {
			i = len(d.Deployments)
			at[j.Environment] = i
			d.Deployments = append(d.Deployments, view.DeploymentView{Environment: j.Environment, HistoryURL: environmentsURL(repo) + "/" + j.Environment, Decisions: decisionViews(reviews, j.Attempt, j.Environment)})
		}
		if j.EnvironmentURL != "" {
			d.Deployments[i].URL = j.EnvironmentURL
		}
	}
	return nil
}

func decisionViews(reviews []model.DeploymentReview, attempt int, environment string) []view.DeploymentDecisionView {
	var out []view.DeploymentDecisionView
	for _, v := range reviews {
		if v.Attempt == attempt && strings.EqualFold(v.Environment, environment) {
			out = append(out, view.DeploymentDecisionView{Text: decisionText(&v), Comment: v.Comment, At: v.CreatedAt})
		}
	}
	return out
}

func decisionText(v *model.DeploymentReview) string {
	switch v.Decision {
	case model.DeploymentRejected:
		return "Rejected by " + reviewerName(v)
	case model.DeploymentBypassed:
		return "Deployed without review by " + reviewerName(v)
	}
	return "Approved by " + reviewerName(v)
}

func reviewerName(v *model.DeploymentReview) string {
	if v.Username == "" {
		return "a deleted user"
	}
	return v.Username
}

var deploymentDecisions = map[string]model.DeploymentDecision{
	"approve": model.DeploymentApproved, "reject": model.DeploymentRejected, "bypass": model.DeploymentBypassed,
}

// ReviewDeployment takes a session only: with a personal access token, one that is stored as a secret would let a
// Workflow approve itself.
func (h *Handler) ReviewDeployment(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.ClaimsFromContext(r.Context())
	if !ok || claims.Scoped {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	repo, ok := h.readableRepo(w, r, chi.URLParam(r, "owner"), chi.URLParam(r, "repo"), claims.UserID)
	if !ok {
		return
	}
	number, err := strconv.Atoi(chi.URLParam(r, "number"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if _, err := h.Services.WorkflowRun.GetRun(r.Context(), repo.ID, number); err != nil {
		http.NotFound(w, r)
		return
	}
	decision, ok := deploymentDecisions[r.FormValue("decision")]
	attempt, err := strconv.Atoi(r.FormValue("attempt"))
	if !ok || err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	code := ""
	if err := h.Services.WorkflowRun.ReviewDeployment(r.Context(), repo, number, claims.UserID, service.DeploymentDecisionInput{
		Environment: r.FormValue("environment"), Attempt: attempt, Decision: decision, Comment: r.FormValue("comment")}); err != nil {
		if code = reviewCode(err); code == "failed" {
			slog.Error("deployment review failed", "repo_id", repo.ID, "run", number, "error", err)
		}
	}
	actionsRedirect(w, r, actionsBase(repo)+"/runs/"+strconv.Itoa(number), code)
}

func reviewCode(err error) string {
	switch {
	case errors.Is(err, service.ErrReviewForbidden):
		return "review_forbidden"
	case errors.Is(err, service.ErrReviewOwnRun):
		return "review_own"
	case errors.Is(err, service.ErrReviewStale):
		return "review_stale"
	case errors.Is(err, service.ErrReviewNotWaiting):
		return "review_done"
	case errors.Is(err, service.ErrReviewComment):
		return "review_comment"
	}
	return controlCode(err)
}
