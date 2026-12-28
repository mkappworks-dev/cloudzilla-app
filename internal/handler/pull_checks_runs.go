package handler

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/timefmt"
)

func (h *Handler) checkRuns(ctx context.Context, refs service.RefView, repo *model.Repository, statuses []model.CommitStatus, canWrite bool, viewer *int64) ([]view.CheckRun, []components.CheckRow) {
	flat := func() []components.CheckRow {
		rows := make([]components.CheckRow, 0, len(statuses))
		for _, s := range statuses {
			rows = append(rows, checkRowOf(s))
		}
		return rows
	}
	if !h.Cfg.CI.Enabled {
		return nil, flat()
	}
	var ids []int64
	for _, s := range statuses {
		if s.RunID != nil {
			ids = append(ids, *s.RunID)
		}
	}
	runs, err := h.Services.WorkflowRun.RunsByIDs(ctx, refs, ids)
	if err != nil {
		slog.Warn("pull checks: run lookup failed", "repo_id", repo.ID, "error", err)
		return nil, flat()
	}
	owned := map[int64]bool{}
	for _, run := range runs {
		owned[run.ID] = true
	}
	var other []components.CheckRow
	for _, s := range statuses {
		if s.RunID == nil || !owned[*s.RunID] {
			other = append(other, checkRowOf(s))
		}
	}
	cards := make([]view.CheckRun, 0, len(runs))
	for _, run := range runs {
		jobs, err := h.Services.WorkflowRun.ListJobs(ctx, run.ID)
		if err != nil {
			slog.Warn("pull checks: job lookup failed", "run_id", run.ID, "error", err)
			return nil, flat()
		}
		card := checkRunCard(repo, run, jobs, canWrite)
		if card.CanApprove {
			sources := h.runSources(ctx, repo, &run, viewer)
			card.Sources, card.WorkflowChanged, card.SourcesUnknown = sourceRows(repo, &run, sources), sources.WorkflowChanged, sources.Incomplete
		}
		cards = append(cards, card)
	}
	return cards, other
}

func checkRowOf(s model.CommitStatus) components.CheckRow {
	return components.CheckRow{Context: s.Context, State: string(s.State), Description: s.Description, URL: s.TargetURL}
}

func checkRunCard(repo *model.Repository, run model.WorkflowRun, jobs []model.WorkflowJob, canWrite bool) view.CheckRun {
	jobs = model.RunnableJobs(jobs)
	url := actionsBase(repo) + "/runs/" + strconv.Itoa(run.Number)
	card := view.CheckRun{
		Title:      run.WorkflowName + " #" + strconv.Itoa(run.Number),
		Status:     runDisplay(&run, jobs),
		URL:        url,
		Waiting:    run.AwaitsApproval(),
		CanApprove: canWrite && run.AwaitsApproval(),
	}
	var reviewed []string
	started := 0
	for _, j := range jobs {
		if j.AwaitsReview() && !slices.Contains(reviewed, j.Environment) {
			reviewed = append(reviewed, j.Environment)
		}
		switch j.Status {
		case model.CIStatusSuccess, model.CIStatusSkipped, model.CIStatusFailure, model.CIStatusCancelled, model.CIStatusRunning:
			started++
		}
		card.Jobs = append(card.Jobs, components.CheckRow{
			Context: j.StatusContext, State: jobDisplay(&run, &j), Description: jobSummary(j, run.AwaitsApproval()), URL: url,
		})
	}
	if len(reviewed) > 0 {
		card.Held = "nobody has decided about deploying to " + strings.Join(reviewed, ", ") + " yet"
	}
	meta := []string{"Workflow " + run.WorkflowName}
	switch {
	case card.Waiting:
		meta = append(meta, fmt.Sprintf("%d of %d jobs started", started, len(jobs)))
	case run.Status.Finished():
		meta = append(meta, jobTally(jobs), runDuration(&run), timefmt.Relative(run.CreatedAt))
	default:
		meta = append(meta, jobTally(jobs))
		if run.StartedAt != nil {
			meta = append(meta, "running for "+runDuration(&run))
		}
	}
	card.Meta = strings.Join(meta, " · ")
	return card
}

func jobTally(jobs []model.WorkflowJob) string {
	if len(jobs) == 0 {
		return "No jobs"
	}
	n := map[model.CIStatus]int{}
	for _, j := range jobs {
		n[j.Status]++
	}
	var parts []string
	counted := 0
	for _, o := range []struct {
		status model.CIStatus
		word   string
	}{
		{model.CIStatusSuccess, "passed"}, {model.CIStatusFailure, "failed"}, {model.CIStatusSkipped, "skipped"},
		{model.CIStatusCancelled, "cancelled"}, {model.CIStatusRunning, "running"}, {model.CIStatusQueued, "queued"},
	} {
		if n[o.status] > 0 {
			parts = append(parts, strconv.Itoa(n[o.status])+" "+o.word)
			counted += n[o.status]
		}
	}
	if rest := len(jobs) - counted; rest > 0 {
		parts = append(parts, strconv.Itoa(rest)+" waiting")
	}
	return strings.Join(parts, ", ")
}

func jobSummary(j model.WorkflowJob, runWaiting bool) string {
	span := ""
	if j.StartedAt != nil {
		span = spanText(*j.StartedAt, j.FinishedAt)
	}
	var s string
	switch j.Status {
	case model.CIStatusSuccess:
		s = "Succeeded in " + span
	case model.CIStatusFailure:
		s = "Failed after " + span
	case model.CIStatusRunning:
		s = "Running for " + span
	case model.CIStatusSkipped:
		s = "Skipped"
	case model.CIStatusCancelled:
		s = "Cancelled"
	case model.CIStatusQueued:
		s = "Queued"
	default:
		if j.AtGate() {
			return j.Message
		}
		s = "Waiting for " + strings.Join(j.Needs, ", ")
		if runWaiting || len(j.Needs) == 0 {
			s = "Not started"
		}
	}
	if span == "" {
		s = strings.TrimSuffix(strings.TrimSuffix(s, " in "), " after ")
	}
	if j.Message != "" {
		s += ": " + j.Message
	}
	return s
}
