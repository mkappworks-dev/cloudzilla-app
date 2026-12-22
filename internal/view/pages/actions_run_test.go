package pages_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestActionsRun_JobGraphNamesSkippedAndCancelledJobs(t *testing.T) {
	jobs := []view.JobView{
		{Name: "lint", Status: "success", Duration: "18s", URL: "#job-lint"},
		{Name: "test", Status: "cancelled", Duration: "4s", URL: "#job-test"},
		{Name: "deploy", Status: "skipped", Duration: "0s", URL: "#job-deploy"},
	}
	out := render(t, pages.ActionsRun(view.ActionsRunData{
		Owner: "o", RepoName: "r", Number: 1, Status: "failure",
		Stages: [][]view.JobView{jobs},
	}))
	for _, word := range []string{"Skipped", "Cancelled"} {
		if got := strings.Count(out, `aria-hidden="true">`+word+`</span>`); got != 1 {
			t.Errorf("%s word shown %d times, want 1 (the graph is the only job navigator)", word, got)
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

func TestActionsRun_JobsNameTheFullJobAndKeepDurationsOnPhones(t *testing.T) {
	jobs := []view.JobView{{Name: "integration-with-a-long-name", Status: "cancelled", Duration: "1m 00s", URL: "#j"}}
	out := render(t, pages.ActionsRun(view.ActionsRunData{
		Owner: "o", RepoName: "r", Number: 1, Status: "failure",
		Stages: [][]view.JobView{jobs},
	}))
	if !strings.Contains(out, `<span class="font-mono min-w-0 break-all sm:truncate" title="integration-with-a-long-name">integration-with-a-long-name</span>`) {
		t.Errorf("a job name must wrap below sm, truncate from sm and keep the full name in its title and text")
	}
	if !strings.Contains(out, `<span class="ml-auto shrink-0 whitespace-nowrap font-mono text-xs text-muted-foreground">1m 00s</span>`) {
		t.Errorf("the duration must stay on one line and show at every width")
	}
}

func TestActionsRun_LogLinesWrapOnPhones(t *testing.T) {
	out := render(t, pages.ActionsRun(view.ActionsRunData{
		Owner: "o", RepoName: "r", Number: 1, Status: "failure",
		Selected: &view.JobDetail{Name: "build", Status: "failure", Steps: []view.StepView{{
			Position: 1, Name: "Run", Status: "failure", Open: true,
			Lines: []view.LogLine{{No: 1, Spans: []view.LogSpan{{Text: "go test ./..."}}}},
		}}},
	}))
	for _, want := range []string{
		`class="min-w-max max-sm:min-w-0 `,
		`<span data-line class="pl-4 pr-4 whitespace-pre max-sm:whitespace-pre-wrap max-sm:wrap-anywhere max-sm:min-w-0">go test ./...</span>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("log missing %q", want)
		}
	}
}
