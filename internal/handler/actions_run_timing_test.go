package handler

import (
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestRunTiming_OmitsTheDurationOfARunThatNeverStarted(t *testing.T) {
	created := time.Now().Add(-3 * time.Minute)
	run := &model.WorkflowRun{Status: model.CIStatusCancelled, CreatedAt: created, FinishedAt: &created}
	got := runTiming(run)
	if strings.Contains(got, "—") || strings.Contains(got, "·") {
		t.Errorf("runTiming = %q, want no empty duration segment", got)
	}
	if !strings.HasPrefix(got, "cancelled ") {
		t.Errorf("runTiming = %q, want it to start with the verb", got)
	}

	started := created
	run.StartedAt = &started
	if got := runTiming(run); !strings.Contains(got, " · cancelled ") {
		t.Errorf("runTiming = %q, want duration then verb", got)
	}
}

func TestCancelledNote_OmitsTheDurationOfARunThatNeverStarted(t *testing.T) {
	run := &model.WorkflowRun{Status: model.CIStatusCancelled}
	if got := cancelledNote(run, service.RunRefs{}); strings.Contains(got, "—") {
		t.Errorf("cancelledNote = %q, want no empty duration", got)
	}
}

func TestRerunFailedLabel_NamesEveryStatusItReruns(t *testing.T) {
	job := func(s model.CIStatus) model.WorkflowJob { return model.WorkflowJob{Status: s} }
	for _, tc := range []struct {
		jobs []model.WorkflowJob
		want string
	}{
		{[]model.WorkflowJob{job(model.CIStatusSuccess)}, ""},
		{[]model.WorkflowJob{job(model.CIStatusSuccess), job(model.CIStatusFailure)}, "Re-run failed jobs"},
		{[]model.WorkflowJob{job(model.CIStatusCancelled), job(model.CIStatusSkipped)}, "Re-run cancelled jobs"},
		{[]model.WorkflowJob{job(model.CIStatusFailure), job(model.CIStatusCancelled)}, "Re-run failed and cancelled jobs"},
	} {
		if got := rerunFailedLabel(tc.jobs); got != tc.want {
			t.Errorf("rerunFailedLabel(%v) = %q, want %q", tc.jobs, got, tc.want)
		}
	}
}
