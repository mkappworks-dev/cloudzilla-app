package runner

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

func cacheJob(run string) *runnerapi.JobSpec {
	spec := jobSpec(runnerapi.StepSpec{Run: run})
	spec.Caches = []runnerapi.CacheSpec{{Key: "go-${{ hashFiles('main.go') }}", Paths: []string{"dep"}, RestoreKeys: []string{"go-", "${{ matrix.none }}"}}}
	return spec
}

func stubArtifact(t *testing.T) {
	t.Helper()
	var body bytes.Buffer
	tw := tar.NewWriter(&body)
	if err := errors.Join(tw.WriteHeader(&tar.Header{Name: "dep/a", Typeflag: tar.TypeReg, Mode: 0o644}), tw.Close()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("STUB_DIR"), "artifact.tar"), body.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExecute_Cache(t *testing.T) {
	calls := stubDocker(t)
	stubArtifact(t)
	api := &fakeAPI{}
	run := func(spec *runnerapi.JobSpec) string {
		t.Helper()
		before := len(api.postedText(-1))
		newExecutor(api).Execute(context.Background(), spec)
		return api.postedText(-1)[before:]
	}

	if log := run(cacheJob("STUBFAIL")); api.result != "failure" || api.cacheKey != "" || !strings.Contains(log, "not found") {
		t.Fatalf("after a failure: %q saved %q, log %q", api.result, api.cacheKey, log)
	}
	if log := run(cacheJob("x")); api.result != "success" || len(api.cacheKey) != len("go-")+64 || !strings.Contains(log, "Cache saved as") {
		t.Fatalf("after a miss: %q saved %q, log %q", api.result, api.cacheKey, log)
	}
	if log := run(cacheJob("x")); !strings.Contains(log, "Cache restored from") || strings.Contains(log, "saved") {
		t.Errorf("an exact hit: log %q", log)
	}

	saved := api.cacheKey
	next := cacheJob("x")
	next.Caches[0].Key = "go-next"
	if log := run(next); !strings.Contains(log, "restored from \""+saved) || !strings.Contains(log, `saved as "go-next"`) {
		t.Errorf("a prefix hit: log %q", log)
	}

	cs := calls()
	step := slices.IndexFunc(cs, func(c call) bool { return c[0] == "exec" && !c.has("-i") })
	first := slices.IndexFunc(cs, func(c call) bool { return c[0] == "exec" })
	if first < 0 || step < 0 || first > step {
		t.Errorf("calls %d and %d are out of order", first, step)
	}
}

func TestExecute_ACacheNeverFailsTheJob(t *testing.T) {
	for name, tt := range map[string]struct {
		api  *fakeAPI
		tune func(*runnerapi.JobSpec)
		want string
	}{
		"storage is down": {&fakeAPI{cacheErr: &StatusError{Code: 503}}, func(*runnerapi.JobSpec) {}, "not saved: the server answered 503"},
		"offline":         {&fakeAPI{cacheErr: errors.New("connection refused")}, func(*runnerapi.JobSpec) {}, "connection refused"},
		"fork":            {&fakeAPI{cacheErr: &StatusError{Code: 403, Msg: `{"error":"a fork pull request's Run has no cache"}`}}, func(*runnerapi.JobSpec) {}, "a fork pull request's Run has no cache"},
		"a secret in the key": {&fakeAPI{}, func(s *runnerapi.JobSpec) {
			s.Secrets, s.Caches[0].Key = map[string]string{"S": "hunter2"}, "k-${{ needs.a.outputs.x }}"
			s.NeedsOutputs = map[string]map[string]string{"a": {"x": "hunter2"}}
		}, "Cache 1 skipped: the value holds a secret"},
		"a secret from env": {&fakeAPI{}, func(s *runnerapi.JobSpec) {
			s.Secrets, s.Env, s.Caches[0].Key = map[string]string{"S": "hunter2"}, map[string]string{"E": "${{ secrets.S }}"}, "k-${{ env.E }}"
		}, "Cache 1 skipped: the value holds a secret"},
		"a secret that is a common word": {&fakeAPI{}, func(s *runnerapi.JobSpec) {
			s.Secrets, s.Caches[0].Key = map[string]string{"S": "go"}, "go-1"
		}, "saved as"},
		"too many patterns": {&fakeAPI{}, func(s *runnerapi.JobSpec) {
			s.Caches[0].Key = "${{ hashFiles('a'" + strings.Repeat(", 'a'", maxHashPatterns) + ") }}"
		}, "at most 100 patterns"},
		"a bad path":  {&fakeAPI{}, func(s *runnerapi.JobSpec) { s.Caches[0].Paths = []string{"${{ github.actor }}/../../x"} }, "must be inside the checkout"},
		"no file":     {&fakeAPI{}, func(s *runnerapi.JobSpec) { s.Caches[0].Key = "k${{ hashFiles('nope', 'x') }}" }, "hashFiles: no file matches nope, x\n"},
		"bad context": {&fakeAPI{}, func(s *runnerapi.JobSpec) { s.Caches[0].Key = "${{ secrets.X }}" }, "Cache 1 skipped"},
	} {
		t.Run(name, func(t *testing.T) {
			stubDocker(t)
			stubArtifact(t)
			spec := cacheJob("x")
			tt.tune(spec)
			newExecutor(tt.api).Execute(context.Background(), spec)
			if log := tt.api.postedText(-1); tt.api.result != "success" || !strings.Contains(log, tt.want) || strings.Contains(log, "hunter2") {
				t.Errorf("result %q %q, log %q", tt.api.result, tt.api.message, log)
			}
		})
	}
}
