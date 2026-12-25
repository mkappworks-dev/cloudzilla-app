package runner

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
)

func stubPath(t *testing.T, position, body string) {
	t.Helper()
	dir := filepath.Join(os.Getenv("STUB_DIR"), "files")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, position+".path"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func framedSpec(frames []runnerapi.FrameSpec, steps ...runnerapi.StepSpec) *runnerapi.JobSpec {
	spec := jobSpec(steps...)
	spec.Frames = frames
	return spec
}

func wantSteps(t *testing.T, api *fakeAPI, result string, want ...string) {
	t.Helper()
	got := slices.DeleteFunc(slices.Clone(api.steps), func(s string) bool { return strings.HasSuffix(s, ":running") })
	if api.result != result || !slices.Equal(got, want) {
		t.Errorf("%q %q, steps %v, want %q %v", api.result, api.message, got, result, want)
	}
}

func wantIn(t *testing.T, what, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%s lacks %q: %q", what, w, got)
		}
	}
}

func TestActions_InputsOutputsAndNestedCalls(t *testing.T) {
	stubDocker(t)
	stubOutputs(t, "0", "v=${{ secrets.S }}\n")
	stubOutputs(t, "2", "dir=/opt/x\n")
	api := &fakeAPI{}
	spec := framedSpec([]runnerapi.FrameSpec{
		{ID: "call", Name: "Outer", Path: ".cloudzilla/actions/outer", With: map[string]string{"text": "${{ steps.a.outputs.v }}", "secret": "${{ secrets.S }}"},
			Defaults: map[string]string{"ref": "${{ github.ref_name }}"}, Env: map[string]string{"FROM": "caller"},
			Outputs: map[string]string{"path": "${{ steps.in.outputs.dir }}/bin"}},
		{Parent: 1, ID: "in", Name: "Inner", With: map[string]string{"t": "${{ inputs.text }}"}, Outputs: map[string]string{"dir": "${{ steps.s.outputs.dir }}"}},
	},
		runnerapi.StepSpec{ID: "a", Run: "x"},
		runnerapi.StepSpec{Frame: 1, Run: "echo ${{ inputs.ref }} ${{ env.FROM }} ${{ github.action_path }}", Env: map[string]string{"T": "${{ inputs.text }}", "S": "${{ inputs.secret }}", "OUT": "${{ steps.a.outputs.v }}"}},
		runnerapi.StepSpec{Frame: 2, ID: "s", Run: "y", Env: map[string]string{"T": "${{ inputs.t }}", "NO": "${{ inputs.text }}"}},
		runnerapi.StepSpec{Run: "echo [${{ steps.call.outputs.path }}] [${{ steps.s.outputs.dir }}] [${{ inputs.text }}] [${{ env.FROM }}]"},
	)
	spec.Secrets = map[string]string{"S": "hunter2"}
	newExecutor(api).Execute(context.Background(), spec)

	wantSteps(t, api, "success", "0:success", "1:success", "2:success", "3:success")
	wantIn(t, "the action's env", stubFile(t, "1.env"), "export T='${{ secrets.S }}'\n", "export S='hunter2'\n", "export OUT=''\n", "export FROM='caller'\n",
		"export GITHUB_ACTION_PATH='/workspace/src/.cloudzilla/actions/outer'\n")
	wantIn(t, "the action's script", stubFile(t, "1.sh"), "echo main caller /workspace/src/.cloudzilla/actions/outer")
	wantIn(t, "the nested action's env", stubFile(t, "2.env"), "export T='${{ secrets.S }}'\n", "export NO=''\n", "export FROM='caller'\n")
	wantIn(t, "the caller's script", stubFile(t, "3.sh"), "echo [/opt/x/bin] [] [] []")
	if strings.Contains(stubFile(t, "3.env"), "GITHUB_ACTION_PATH") {
		t.Error("GITHUB_ACTION_PATH is set outside an action")
	}
}

func TestActions_SkippedAndFailedCalls(t *testing.T) {
	call := func(f runnerapi.FrameSpec, steps ...runnerapi.StepSpec) *fakeAPI {
		stubDocker(t)
		api := &fakeAPI{}
		f.Name = "Act"
		newExecutor(api).Execute(context.Background(), framedSpec([]runnerapi.FrameSpec{f, {Parent: 1, Name: "Deep"}}, steps...))
		return api
	}
	api := call(runnerapi.FrameSpec{If: "false", ID: "c", Outputs: map[string]string{"o": "x"}}, runnerapi.StepSpec{Frame: 1, Run: "x"}, runnerapi.StepSpec{Frame: 2, Run: "x", If: "always()"},
		runnerapi.StepSpec{Run: "y"})
	wantSteps(t, api, "success", "0:skipped", "1:skipped", "2:success")

	api = call(runnerapi.FrameSpec{}, runnerapi.StepSpec{Frame: 1, Run: "STUBFAIL"}, runnerapi.StepSpec{Frame: 1, Run: "x"}, runnerapi.StepSpec{Frame: 2, Run: "x"},
		runnerapi.StepSpec{Frame: 1, Run: "x", If: "failure()"}, runnerapi.StepSpec{Run: "y"}, runnerapi.StepSpec{Run: "z", If: "failure()"})
	wantSteps(t, api, "failure", "0:failure", "1:skipped", "2:skipped", "3:success", "4:skipped", "5:success")
	wantIn(t, "the message", api.message, "step 1 (step): exited with code 3")

	api = call(runnerapi.FrameSpec{If: "always()"}, runnerapi.StepSpec{Run: "STUBFAIL"}, runnerapi.StepSpec{Frame: 1, Run: "x"}, runnerapi.StepSpec{Frame: 1, Run: "x", If: "failure()"})
	wantSteps(t, api, "failure", "0:failure", "1:success", "2:skipped")

	api = call(runnerapi.FrameSpec{Env: map[string]string{"X": "${{ format('{9}', 'a') }}"}}, runnerapi.StepSpec{Frame: 1, Run: "x"}, runnerapi.StepSpec{Frame: 1, Run: "x"}, runnerapi.StepSpec{Run: "y"})
	wantSteps(t, api, "failure", "0:failure", "1:skipped", "2:skipped")
}

func TestActions_ACallTimesOutAsAWhole(t *testing.T) {
	stubDocker(t)
	api := &fakeAPI{}
	e := newExecutor(api)
	e.Minute = 150 * time.Millisecond
	spec := framedSpec([]runnerapi.FrameSpec{{Name: "Slow", TimeoutMinutes: 2}}, runnerapi.StepSpec{Frame: 1, Run: "STUBHANG"},
		runnerapi.StepSpec{Frame: 1, Run: "x", If: "always()"}, runnerapi.StepSpec{Run: "y", If: "always()"})
	spec.TimeoutMinutes = 200
	e.Execute(context.Background(), spec)
	if api.result != "failure" || !strings.Contains(api.message, "Slow timed out after 2 minutes") || !slices.Contains(api.steps, "1:skipped") {
		t.Errorf("%q %q %v", api.result, api.message, api.steps)
	}
}

func TestActions_FilesGoStraightIntoTheContainer(t *testing.T) {
	calls := stubDocker(t)
	var archive bytes.Buffer
	gz := gzip.NewWriter(&archive)
	tw := tar.NewWriter(gz)
	for _, h := range []*tar.Header{{Name: "action.yml", Size: 1, Mode: 0o644, Typeflag: tar.TypeReg}, {Name: "bin/run.sh", Size: 1, Mode: 0o755, Typeflag: tar.TypeReg},
		{Name: "link", Linkname: "bin/run.sh", Typeflag: tar.TypeSymlink}} {
		_ = tw.WriteHeader(h)
		if h.Size > 0 {
			_, _ = tw.Write([]byte("x"))
		}
	}
	_, _ = tw.Close(), gz.Close()
	api := &fakeAPI{actions: [][]byte{archive.Bytes()}}
	spec := framedSpec([]runnerapi.FrameSpec{{Name: "Tool", Action: 1, Path: "bin"}}, runnerapi.StepSpec{Frame: 1, Run: "x"})
	spec.Actions = []string{"acme/ci@0123456"}
	newExecutor(api).Execute(context.Background(), spec)
	wantSteps(t, api, "success", "0:success")
	wantIn(t, "the env", stubFile(t, "0.env"), "export GITHUB_ACTION_PATH='/workspace/actions/1/bin'\n")
	wantIn(t, "the log", api.postedText(jobOutput), "Downloading acme/ci@0123456")
	f, err := os.Open(filepath.Join(os.Getenv("STUB_DIR"), "cp-1"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	got := map[string]int64{}
	for tr := tar.NewReader(f); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		got[h.Name] = h.Mode
	}
	if got["actions/1/bin/run.sh"] != 0o777 || got["actions/1/action.yml"] != 0o666 || got["actions/1/link"] == 0 || got["actions/1/bin/"] != 0o777 {
		t.Errorf("archive %v", got)
	}
	for _, c := range calls() {
		if strings.Contains(strings.Join(c, " "), "czj_secret") {
			t.Errorf("a token is in an argument: %q", c)
		}
	}

	stubDocker(t)
	api = &fakeAPI{}
	newExecutor(api).Execute(context.Background(), spec)
	if api.result != "failure" || !strings.Contains(api.message, "download acme/ci@0123456: no such action") {
		t.Errorf("%q %q", api.result, api.message)
	}
}

func TestActions_AHostileArchiveIsRefused(t *testing.T) {
	for _, name := range []string{"../x", "/etc/x", "a/../../x", ""} {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		_ = tw.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644})
		_, _ = tw.Close(), gz.Close()
		if err := retarAction(&b, io.Discard, "actions/1"); err == nil {
			t.Errorf("%q was accepted", name)
		}
	}
}

func TestActions_InvalidFramesAreRefused(t *testing.T) {
	stubDocker(t)
	for name, spec := range map[string]*runnerapi.JobSpec{
		"own parent": framedSpec([]runnerapi.FrameSpec{{Parent: 1}}, runnerapi.StepSpec{Run: "x"}),
		"no action":  framedSpec([]runnerapi.FrameSpec{{Action: 1}}, runnerapi.StepSpec{Run: "x"}),
		"no frame":   framedSpec(nil, runnerapi.StepSpec{Run: "x", Frame: 1}),
		"below zero": framedSpec(nil, runnerapi.StepSpec{Run: "x", Frame: -1}),
	} {
		api := &fakeAPI{}
		newExecutor(api).Execute(context.Background(), spec)
		if api.result != "failure" || !strings.Contains(api.message, "the server sent") {
			t.Errorf("%s: %q %q", name, api.result, api.message)
		}
	}
}

func TestGitHubPath(t *testing.T) {
	stubDocker(t)
	stubPath(t, "0", "/opt/a\n/opt/b\r\n\n")
	stubPath(t, "1", "/opt/it's\n")
	api := &fakeAPI{}
	newExecutor(api).Execute(context.Background(), jobSpec(runnerapi.StepSpec{Run: "x"}, runnerapi.StepSpec{Run: "y", Env: map[string]string{"GITHUB_PATH": "/etc/x"}}, runnerapi.StepSpec{Run: "z"}))
	wantSteps(t, api, "success", "0:success", "1:success", "2:success")
	wantIn(t, "the first step", stubFile(t, "0.env"), "export GITHUB_PATH='/workspace/home/.cz-step/0.path'\n")
	wantIn(t, "the second step", stubFile(t, "1.env"), `export PATH='/opt/b:/opt/a'"${PATH:+:$PATH}"`, "export GITHUB_PATH='/workspace/home/.cz-step/1.path'\n")
	wantIn(t, "the third step", stubFile(t, "2.env"), `export PATH='/opt/it'\''s:/opt/b:/opt/a'"${PATH:+:$PATH}"`)

	for _, bad := range []string{"bin\n", "/a:/b\n", "/a\x00b\n", "~/bin\n", strings.Repeat("/x\n", 20<<10)} {
		stubDocker(t)
		stubPath(t, "0", bad)
		api := &fakeAPI{}
		newExecutor(api).Execute(context.Background(), jobSpec(runnerapi.StepSpec{Run: "x"}))
		if api.result != "failure" || !strings.Contains(api.message, "GITHUB_PATH") {
			t.Errorf("%.10q: %q %q", bad, api.result, api.message)
		}
	}
}
