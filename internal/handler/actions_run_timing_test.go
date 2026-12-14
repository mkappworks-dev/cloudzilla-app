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
