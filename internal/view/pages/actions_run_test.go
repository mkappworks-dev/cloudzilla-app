package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestActionsRun_JobSidebarAndGraphNameSkippedAndCancelledJobs(t *testing.T) {
	jobs := []view.JobView{
		{Name: "lint", Status: "success", Duration: "18s", URL: "#job-lint"},
		{Name: "test", Status: "cancelled", Duration: "4s", URL: "#job-test"},
		{Name: "deploy", Status: "skipped", Duration: "0s", URL: "#job-deploy"},
	}
	out := render(t, pages.ActionsRun(view.ActionsRunData{
		Owner: "o", RepoName: "r", Number: 1, Status: "failure",
		Jobs: jobs, Stages: [][]view.JobView{jobs},
	}))
	for _, word := range []string{"Skipped", "Cancelled"} {
		// Once in the sidebar and once in the graph.
		if got := strings.Count(out, `aria-hidden="true">`+word+`</span>`); got != 2 {
			t.Errorf("%s word shown %d times, want 2 (sidebar and graph)", word, got)
		}
	}
	if strings.Contains(out, `aria-hidden="true">Success</span>`) {
		t.Errorf("a passing job needs no status word")
	}
}
