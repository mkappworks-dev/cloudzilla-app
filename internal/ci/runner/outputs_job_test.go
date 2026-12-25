package runner

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
)

func stubOutputs(t *testing.T, position, body string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("STUB_DIR"), "files")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, position+".out"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExecute_OutputsReachLaterStepsAndTheResult(t *testing.T) {
	stubDocker(t)
	stubOutputs(t, "0", "version=1.2\nempty=\n")
	stubOutputs(t, "2", "after=yes\n")
	api := &fakeAPI{}
	spec := jobSpec(
		runnerapi.StepSpec{ID: "v", Run: "x", Env: map[string]string{"GITHUB_OUTPUT": "/etc/passwd"}},
		runnerapi.StepSpec{Run: "STUBFAIL", If: "steps.v.outputs.version == '1.2'", Env: map[string]string{"V": "${{ steps.v.outputs.version }}", "N": "${{ needs.a.outputs.n }}"}},
		runnerapi.StepSpec{ID: "late", Run: "y", If: "always()"},
	)
	spec.NeedsOutputs = map[string]map[string]string{"a": {"n": "up"}}
	spec.Outputs = map[string]string{"version": "v${{ steps.v.outputs.version }}", "empty": "${{ steps.v.outputs.empty }}",
		"late": "${{ steps.late.outputs.after }}", "failed": "${{ failure() }}"}
	newExecutor(api).Execute(context.Background(), spec)

	if want := map[string]string{"version": "v1.2", "late": "yes", "failed": "true"}; api.result != "failure" || !maps.Equal(api.outputs, want) {
		t.Errorf("result %q %q, outputs %v, want %v", api.result, api.message, api.outputs, want)
	}
	if env := stubFile(t, "1.env"); !strings.Contains(env, "export V='1.2'\n") || !strings.Contains(env, "export N='up'\n") {
		t.Errorf("env = %q", env)
	}
	if env := stubFile(t, "0.env"); !strings.Contains(env, "export GITHUB_OUTPUT='/workspace/home/.cz-step/0.out'\n") {
		t.Errorf("a workflow moved GITHUB_OUTPUT: %q", env)
	}
}

func TestExecute_AnOutputWithASecretIsLeftOut(t *testing.T) {
	calls := stubDocker(t)
	stubOutputs(t, "0", "s=pre-hunter2\nt=czw_minted\nok=1\n")
	api := &fakeAPI{}
	spec := jobSpec(runnerapi.StepSpec{ID: "v", Run: "x"}, runnerapi.StepSpec{Run: "y", WorkingDirectory: "${{ steps.v.outputs.s }}"})
	spec.Secrets, spec.WorkflowToken = map[string]string{"S": "hunter2"}, "czw_minted"
	spec.Outputs = map[string]string{"s": "${{ steps.v.outputs.s }}", "t": "${{ steps.v.outputs.t }}", "ok": "${{ steps.v.outputs.ok }}"}
	spec.Artifacts = []runnerapi.ArtifactSpec{{Name: "a-${{ steps.v.outputs.s }}", Path: "x"}}
	newExecutor(api).Execute(context.Background(), spec)

	if !maps.Equal(api.outputs, map[string]string{"ok": "1"}) {
		t.Errorf("outputs = %v", api.outputs)
	}
	if log := api.postedText(-1); !strings.Contains(log, `Output "s" is left out: it holds a secret`) || !strings.Contains(log, `Output "t" is left out`) {
		t.Errorf("log = %q", log)
	}
	if !strings.Contains(api.message, "working-directory: the value holds a secret") || len(api.artifacts) != 0 {
		t.Errorf("message %q, artifacts %v", api.message, api.artifacts)
	}
	for _, c := range calls() {
		if strings.Contains(strings.Join(c, " "), "hunter2") {
			t.Errorf("a secret is in the arguments: %q", c)
		}
	}
}

func TestExecute_OutputsThatFailTheJob(t *testing.T) {
	half := strings.Repeat("x", maxOutputBytes*2/3)
	for name, tt := range map[string]struct{ first, second, output, want string }{
		"one file too large":       {"a=" + half + half, "", "", "step 1 (step): the job's outputs are larger than 1 MiB"},
		"two files too large":      {"a=" + half, "a=" + half, "", "step 2 (step): the job's outputs are larger than 1 MiB"},
		"an output that repeats":   {"a=" + half, "", "${{ steps.v.outputs.a }}${{ steps.v.outputs.a }}", "the job's outputs are larger than 1 MiB"},
		"a file that is malformed": {"nonsense", "", "", "step 1 (step): GITHUB_OUTPUT line 1: want name=value"},
	} {
		t.Run(name, func(t *testing.T) {
			stubDocker(t)
			stubOutputs(t, "0", tt.first)
			stubOutputs(t, "1", tt.second)
			api := &fakeAPI{}
			spec := jobSpec(runnerapi.StepSpec{ID: "v", Run: "x"}, runnerapi.StepSpec{ID: "w", Run: "x"})
			spec.Outputs = map[string]string{"o": tt.output}
			newExecutor(api).Execute(context.Background(), spec)
			if api.result != "failure" || !strings.HasPrefix(api.message, tt.want) || len(api.outputs) != 0 {
				t.Errorf("result %q %q, %d outputs", api.result, api.message, len(api.outputs))
			}
		})
	}
}

func TestStepEnv_IsBounded(t *testing.T) {
	env := map[string]string{}
	for _, k := range strings.Split("ABCDE", "") {
		env[k] = strings.Repeat("x", 1<<20)
	}
	spec := jobSpec(runnerapi.StepSpec{Run: "x", Env: env})
	if _, err := (&Executor{}).stepEnv(newJobState(context.Background(), spec, nil), spec.Steps[0]); err != workflow.ErrEnvTooLarge {
		t.Errorf("err = %v", err)
	}
}

func TestLastLines_NeverStartsInsideALine(t *testing.T) {
	for _, tt := range []struct {
		in   string
		max  int
		want string
	}{
		{"ab\ncd", 5, "ab\ncd"},
		{"secret\ncd\nef", 8, "cd\nef"},
		{strings.Repeat("s", 3000), 2048, "(a line of more than 2 KiB)"},
	} {
		if got := lastLines([]byte(tt.in), tt.max); got != tt.want {
			t.Errorf("lastLines(%.20q, %d) = %q, want %q", tt.in, tt.max, got, tt.want)
		}
	}
}
