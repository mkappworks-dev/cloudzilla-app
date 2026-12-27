package handler

import (
	"context"
	"slices"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

func (h *Handler) fillDeployments(ctx context.Context, d *view.ActionsRunData, repo *model.Repository, run *model.WorkflowRun, jobs []model.WorkflowJob, sources *service.RunSourceList, viewer *int64) error {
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
			MayApprove: g.MayApprove, MayReject: g.MayReject, MayPass: g.MayPass, OwnRun: g.OwnRun,
			Reviewing: g.Reviewers, Uninvited: g.Uninvited}
		names := make([]string, len(g.Jobs))
		for i, j := range g.Jobs {
			names[i] = j.Name
		}
		v.Jobs = strings.Join(names, ", ")
		v.Sources = heldSources(repo, run, sources, g.Jobs)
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
