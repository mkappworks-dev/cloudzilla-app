package runner

import (
	"context"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
)

func TestExecute_WorkflowToken(t *testing.T) {
	stubDocker(t)
	api := &fakeAPI{}
	spec := jobSpec(
		runnerapi.StepSpec{Run: "x", Env: map[string]string{"A": "${{ github.token }}", "B": "${{ secrets.GITHUB_TOKEN }}"}},
		runnerapi.StepSpec{Run: "y"},
	)
	spec.GitHub["server_url"] = "https://cz.test"
	// The stub prints the container's name, so a token equal to it shows up in the output.
	spec.WorkflowToken, spec.Permissions = "cz-job-7", jobgrant.Permissions{"issues": "write", "contents": "read"}
	newExecutor(api).Execute(context.Background(), spec)

	if api.result != "success" {
		t.Fatalf("result = %q %q", api.result, api.message)
	}
	env := stubFile(t, "0.env")
	for _, want := range []string{"export A='cz-job-7'\n", "export B='cz-job-7'\n", "export GITHUB_SERVER_URL='https://cz.test'\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("env lacks %q: %q", want, env)
		}
	}
	if env := stubFile(t, "1.env"); strings.Contains(env, "cz-job-7") {
		t.Errorf("a step that did not ask for the token got it: %q", env)
	}
	if got := api.postedText(-1); got != "Workflow token permissions: contents: read, issues: write\n" {
		t.Errorf("opening line = %q", got)
	}
	if api.logs[0].step != -1 {
		t.Errorf("the permissions are not the first line: %+v", api.logs)
	}
	if got := api.postedText(0); got != "ran in ***\n" {
		t.Errorf("step log = %q", got)
	}
}

func TestExecute_AStoredGitHubTokenSecretWins(t *testing.T) {
	stubDocker(t)
	spec := jobSpec(runnerapi.StepSpec{Run: "x", Env: map[string]string{"B": "${{ secrets.GITHUB_TOKEN }}"}})
	spec.WorkflowToken, spec.Secrets = "czw_minted", map[string]string{"GITHUB_TOKEN": "stored"}
	newExecutor(&fakeAPI{}).Execute(context.Background(), spec)
	if env := stubFile(t, "0.env"); !strings.Contains(env, "export B='stored'\n") {
		t.Errorf("env = %q", env)
	}
}

func TestExecute_WorkingDirectoryNeverHoldsASecret(t *testing.T) {
	calls := stubDocker(t)
	api := &fakeAPI{}
	spec := jobSpec(runnerapi.StepSpec{Run: "x", WorkingDirectory: "../${{ secrets.TOKEN }}"}, runnerapi.StepSpec{Run: "x", If: "always()", WorkingDirectory: "${{ github.token }}"})
	spec.WorkflowToken, spec.Secrets = "czw_minted", map[string]string{"TOKEN": "hunter2"}
	newExecutor(api).Execute(context.Background(), spec)
	if api.result != "failure" || strings.Contains(api.message, "hunter2") || !strings.Contains(api.message, "working-directory: secrets.TOKEN") {
		t.Errorf("result = %q %q", api.result, api.message)
	}
	if ex := execs(calls()); len(ex) != 0 {
		t.Errorf("a step ran: %q", ex)
	}
}
