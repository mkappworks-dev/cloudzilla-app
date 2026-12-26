package view

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestImportKindRows_Totals(t *testing.T) {
	total := func(n int) *int { return &n }
	rows := ImportKindRows(model.Import{Issues: true, Pulls: true, Releases: true, Status: model.ImportRunning, Stage: model.ImportStagePulls}, []model.ImportCount{
		{Kind: model.ImportIssue, Done: 10, Total: total(12)},
		{Kind: model.ImportPull, Done: 300, Problems: 20, LeftOut: 1, Total: total(642)},
		{Kind: model.ImportComment, Done: 5, Total: total(4)},
		{Kind: model.ImportReview, Total: total(0)},
		{Kind: model.ImportRelease, Total: total(36)},
	})
	want := map[string][2]int{"Pull requests": {642, 50}, "Releases": {36, 0}}
	for _, row := range rows {
		if got := [2]int{row.Total, row.Percent}; got != want[row.Label] {
			t.Errorf("%s (%s): total and percent %v, want %v", row.Label, row.State, got, want[row.Label])
		}
	}
}
