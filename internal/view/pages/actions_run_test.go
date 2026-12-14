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

func TestActionsRun_FinishedJobWithoutStepsSaysNoOutputWasStored(t *testing.T) {
	out := render(t, pages.ActionsRun(view.ActionsRunData{
		Owner: "o", RepoName: "r", Number: 1, Status: "failure",
		Selected: &view.JobDetail{Name: "build", Status: "failure", Placeholder: "No steps or output were stored for this job.", PlaceholderDetail: "Re-run it."},
	}))
	if !strings.Contains(out, "No steps or output were stored") {
		t.Errorf("a failed job with no steps must say so")
	}
}

func TestActionsRun_JobsKeepDurationOnOneLineAndNameTheFullJob(t *testing.T) {
	jobs := []view.JobView{{Name: "integration-with-a-long-name", Status: "cancelled", Duration: "1m 00s", URL: "#j"}}
	out := render(t, pages.ActionsRun(view.ActionsRunData{
		Owner: "o", RepoName: "r", Number: 1, Status: "failure",
		Jobs: jobs, Stages: [][]view.JobView{jobs},
	}))
	if got := strings.Count(out, `title="integration-with-a-long-name"`); got != 2 {
		t.Errorf("full job name in a title %d times, want 2 (sidebar and graph)", got)
	}
	if got := strings.Count(out, "whitespace-nowrap font-mono text-xs"); got != 2 {
		t.Errorf("nowrap duration %d times, want 2", got)
	}
}
