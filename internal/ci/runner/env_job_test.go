package runner

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

func TestExecute_EnvIsResolvedOnce(t *testing.T) {
	calls := stubDocker(t)
	stubOutputs(t, "0", "evil=${{ secrets.S }}\n")
	api := &fakeAPI{}
	spec := jobSpec(
		runnerapi.StepSpec{ID: "v", Run: "echo ${{ env.DIR }}", WorkingDirectory: "app/${{ env.DIR }}"},
		runnerapi.StepSpec{Run: "x", Env: map[string]string{"E": "${{ steps.v.outputs.evil }}", "D": "${{ env.DIR }}/x"}, If: "env.D == 'abc/x'"},
		runnerapi.StepSpec{Run: "x", Env: map[string]string{"E": "${{ secrets.S"}, If: "false"},
	)
	spec.Env, spec.Secrets = map[string]string{"DIR": "${{ github.sha }}"}, map[string]string{"S": "hunter2", "SHORT": "app"}
	newExecutor(api).Execute(context.Background(), spec)

	if api.result != "success" {
		t.Fatalf("result = %q %q", api.result, api.message)
	}
	if script := stubFile(t, "0.sh"); script != "echo abc" {
		t.Errorf("script = %q", script)
	}
	if ex := execs(calls()); len(ex) == 0 || !ex[0].has("--workdir=/workspace/src/app/abc") {
		t.Errorf("steps = %q", ex)
	}
	if env := stubFile(t, "1.env"); !strings.Contains(env, "export E='${{ secrets.S }}'\n") || !strings.Contains(env, "export D='abc/x'\n") {
		t.Errorf("env = %q", env)
	}
	if got := api.steps[len(api.steps)-1]; got != "2:skipped" {
		t.Errorf("a skipped step with a broken env: %q", got)
	}
}

func TestExecute_ABrokenEnvIsNotReadAsAFalseIf(t *testing.T) {
	calls := stubDocker(t)
	api := &fakeAPI{}
	spec := jobSpec(runnerapi.StepSpec{Run: "x", If: "env.DEPLOY == 'yes'", Env: map[string]string{"DEPLOY": "yes", "BAD": "${{ format('{1}', github.sha) }}"}})
	newExecutor(api).Execute(context.Background(), spec)
	if api.result != "failure" || !strings.Contains(api.message, "env BAD") || len(execs(calls())) != 0 {
		t.Errorf("result = %q %q", api.result, api.message)
	}
}

func TestExecute_ASecretInEnvStaysOutOfWorkingDirectory(t *testing.T) {
	calls := stubDocker(t)
	api := &fakeAPI{}
	spec := jobSpec(runnerapi.StepSpec{Run: "x", Env: map[string]string{"D": "${{ secrets.S }}"}, WorkingDirectory: "${{ env.D }}"})
	spec.Secrets = map[string]string{"S": "hunter2"}
	newExecutor(api).Execute(context.Background(), spec)
	if api.result != "failure" || !strings.Contains(api.message, "working-directory: the value holds a secret") || len(execs(calls())) != 0 {
		t.Errorf("result = %q %q", api.result, api.message)
	}
}

type stopOnSave struct {
	*fakeAPI
	stop func()
}

func (s stopOnSave) SaveCache(context.Context, int64, string, string, string, int64, io.Reader) (bool, error) {
	s.stop()
	return false, context.Canceled
}

func TestExecute_AStopAfterTheLastStepKeepsTheResult(t *testing.T) {
	stubDocker(t)
	stubArtifact(t)
	api := &fakeAPI{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := newExecutor(api)
	e.API = stopOnSave{api, cancel}
	e.Execute(ctx, cacheJob("x"))
	if ctx.Err() == nil || api.result != "success" {
		t.Errorf("stopped %v, result = %q %q", ctx.Err(), api.result, api.message)
	}
}

func TestClearCredentials(t *testing.T) {
	e := &Executor{Credentials: filepath.Join(t.TempDir(), "[c].credentials")}
	e.ClearCredentials()
	dir, err := e.credentialDir()
	if err != nil || filepath.Dir(dir) != e.Credentials {
		t.Fatalf("dir = %q, %v", dir, err)
	}
	other := filepath.Join(e.Credentials, "keep")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	e.ClearCredentials()
	left, err := os.ReadDir(e.Credentials)
	if err != nil || len(left) != 1 || left[0].Name() != "keep" {
		t.Errorf("left = %v, %v", left, err)
	}
}
