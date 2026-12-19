package handler

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestJobTally(t *testing.T) {
	jobs := func(statuses ...model.CIStatus) []model.WorkflowJob {
		out := make([]model.WorkflowJob, len(statuses))
		for i, s := range statuses {
			out[i] = model.WorkflowJob{Status: s}
		}
		return out
	}
	tests := []struct {
		name string
		jobs []model.WorkflowJob
		want string
	}{
		{"skipped is not passed", jobs(model.CIStatusSuccess, model.CIStatusCancelled, model.CIStatusFailure, model.CIStatusSkipped, model.CIStatusSuccess), "2 passed, 1 failed, 1 skipped, 1 cancelled"},
		{"all passed", jobs(model.CIStatusSuccess, model.CIStatusSuccess), "2 passed"},
		{"in progress", jobs(model.CIStatusSuccess, model.CIStatusRunning, model.CIStatusQueued, model.CIStatusWaiting), "1 passed, 1 running, 1 queued, 1 waiting"},
		{"none", nil, "No jobs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := jobTally(tt.jobs); got != tt.want {
				t.Errorf("jobTally = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheckRunCardMetaCountsSkippedApart(t *testing.T) {
	repo := &model.Repository{Name: "r"}
	run := model.WorkflowRun{Number: 3, WorkflowName: "CI", Status: model.CIStatusFailure}
	card := checkRunCard(repo, run, []model.WorkflowJob{
		{Status: model.CIStatusSuccess}, {Status: model.CIStatusFailure}, {Status: model.CIStatusSkipped},
	}, false)
	if !strings.Contains(card.Meta, "1 passed, 1 failed, 1 skipped") || strings.Contains(card.Meta, "of 3") {
		t.Errorf("Meta = %q", card.Meta)
	}
}
