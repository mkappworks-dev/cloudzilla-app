package handler

import (
	"context"
	"log/slog"
	"slices"

	"github.com/mkappworks-dev/cloudzilla-app/internal/codeurl"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
)

func (h *Handler) runSources(ctx context.Context, repo *model.Repository, run *model.WorkflowRun, viewer *int64) *service.RunSourceList {
	list, err := h.Services.WorkflowRun.SourcesFor(ctx, repo, run, viewer)
	if err != nil {
		slog.Error("actions: sources of a run", "run", run.ID, "error", err)
		return &service.RunSourceList{Incomplete: true}
	}
	return list
}

func sourceRow(repo *model.Repository, run *model.WorkflowRun, s service.RunSourceInfo) view.SourceRow {
	row := view.SourceRow{Name: s.Written, From: s.From, Changed: s.Changed, Pending: s.File == ""}
	at, sha := s.Repo, s.SHA
	if s.Owner == "" {
		at, sha = repo, run.SHA
	}
	row.SHA = shortSHA(sha)
	if at != nil && s.File != "" {
		row.URL = codeurl.Path(at.OwnerName, at.Name, "blob", sha, s.File)
	}
	return row
}

func sourceRows(repo *model.Repository, run *model.WorkflowRun, list *service.RunSourceList) []view.SourceRow {
	var rows []view.SourceRow
	for _, s := range list.Sources {
		if row := sourceRow(repo, run, s); !slices.Contains(rows, row) {
			rows = append(rows, row)
		}
	}
	return rows
}

// heldSources are what a deployment's Jobs use from outside the Run's own commit, which its reviewer reads anyway.
func heldSources(repo *model.Repository, run *model.WorkflowRun, list *service.RunSourceList, jobs []model.WorkflowJob) []view.SourceRow {
	var rows []view.SourceRow
	for _, s := range list.Sources {
		used := s.Owner != "" && slices.ContainsFunc(jobs, func(j model.WorkflowJob) bool {
			return slices.ContainsFunc(slices.Concat(j.Workflows, j.Actions), func(a model.JobAction) bool {
				return a.Host == s.Host && a.Owner == s.Owner && a.Repo == s.RunSource.Repo && a.SHA == s.SHA
			})
		})
		if row := sourceRow(repo, run, s); used && !slices.Contains(rows, row) {
			rows = append(rows, row)
		}
	}
	return rows
}
