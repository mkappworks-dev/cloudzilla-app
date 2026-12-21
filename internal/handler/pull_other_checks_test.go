package handler

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

func TestOtherChecks_LeavesOutTheRequiredContexts(t *testing.T) {
	statuses := []model.CommitStatus{
		{Context: "ci/build", State: model.CommitStatusSuccess},
		{Context: "ci/lint", State: model.CommitStatusSuccess},
		{Context: "ci/scan", State: model.CommitStatusError},
		{Context: "ci/e2e", State: model.CommitStatusPending},
	}
	want := components.CheckTally{Total: 3, Passed: 1, Failed: 1}
	if got := otherChecks(statuses, []string{"ci/build", "ci/missing"}); got != want {
		t.Errorf("otherChecks = %+v, want %+v", got, want)
	}
}
