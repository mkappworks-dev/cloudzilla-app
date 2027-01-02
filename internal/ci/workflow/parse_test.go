package workflow

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
)

func mustParse(t *testing.T, src string) *Workflow {
	t.Helper()
	w, errs := Parse("wf.yml", []byte(src))
	if len(errs) > 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	return w
}

func firstError(t *testing.T, src string) Error {
	t.Helper()
	w, errs := Parse("wf.yml", []byte(src))
	if len(errs) == 0 {
		t.Fatalf("expected an error, got workflow %+v", w)
	}
	if w != nil {
		t.Fatalf("workflow must be nil when there are errors")
	}
	return errs[0]
}

const minimal = `
on: push
jobs:
  a:
    runs-on: linux
    steps:
      - run: echo hi
`

func TestParseMinimal(t *testing.T) {
	w := mustParse(t, minimal)
	if len(w.Jobs) != 1 || w.Jobs[0].ID != "a" || w.Jobs[0].Name != "a" {
		t.Fatalf("jobs = %+v", w.Jobs)
	}
	if w.Jobs[0].TimeoutMinutes != 60 {
		t.Errorf("default timeout = %d, want 60", w.Jobs[0].TimeoutMinutes)
	}
	if w.Jobs[0].Steps[0].Run != "echo hi" {
		t.Errorf("run = %q", w.Jobs[0].Steps[0].Run)
	}
	if w.Name != "wf.yml" {
		t.Errorf("default name = %q", w.Name)
	}
}

func TestParseRealWorldShellOnly(t *testing.T) {
	data, err := os.ReadFile("testdata/shell-only.yml")
	if err != nil {
		t.Fatal(err)
	}
	w, errs := Parse(".cloudzilla/workflows/ci.yml", data)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	if w.Name != "CI" || w.Env["CGO_ENABLED"] != "0" {
		t.Errorf("name/env = %q %v", w.Name, w.Env)
	}
	if w.Concurrency == nil || w.Concurrency.Group != "ci-${{ github.ref }}" || !w.Concurrency.CancelInProgress {
		t.Errorf("concurrency = %+v", w.Concurrency)
	}
	var names []string
	for _, j := range w.Jobs {
		names = append(names, j.Name)
	}
	want := "lint, Test (1.22, linux), Test (1.23, linux), Test (1.23, darwin), deploy"
	if got := strings.Join(names, ", "); got != want {
		t.Errorf("job names\n got %s\nwant %s", got, want)
	}
	if got := w.Jobs[len(w.Jobs)-1].Artifacts; len(got) != 1 || got[0].Name != "dist" || got[0].Path != "dist/" {
		t.Errorf("artifacts = %+v", got)
	}
	if got := w.Jobs[0].Steps[1].Shell; got != "bash" {
		t.Errorf("shell = %q", got)
	}
}

func TestSupportedKeys(t *testing.T) {
	tests := []struct {
		name  string
		src   string
		check func(*Workflow) error
	}{
		{"name", "name: Build\n" + minimal, func(w *Workflow) error {
			return eq(w.Name, "Build")
		}},
		{"on scalar", minimal, func(w *Workflow) error {
			return eq(w.On.Push != nil, true)
		}},
		{"on list", "on: [push, pull_request]\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: y\n", func(w *Workflow) error {
			return eq(w.On.Push != nil && w.On.PullRequest != nil, true)
		}},
		{"on workflow_dispatch", "on:\n  workflow_dispatch:\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: y\n", func(w *Workflow) error {
			return eq(w.On.Dispatch, true)
		}},
		{"pull_request default types", "on: pull_request\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: y\n", func(w *Workflow) error {
			return eq(strings.Join(w.On.PullRequest.Types, ","), "opened,reopened,synchronize")
		}},
		{"env", "env:\n  A: 1\n  B: true\n" + minimal, func(w *Workflow) error {
			return eq(fmt.Sprint(w.Env), "map[A:1 B:true]")
		}},
		{"concurrency string", "concurrency: g\n" + minimal, func(w *Workflow) error {
			return eq(w.Concurrency.Group, "g")
		}},
		{"job name", strings.Replace(minimal, "    runs-on", "    name: Pretty\n    runs-on", 1), func(w *Workflow) error {
			return eq(w.Jobs[0].Name, "Pretty")
		}},
		{"runs-on list", strings.Replace(minimal, "runs-on: linux", "runs-on: [linux, gpu]", 1), func(w *Workflow) error {
			return eq(strings.Join(w.Jobs[0].RunsOn, ","), "linux,gpu")
		}},
		{"job env and container and timeout", strings.Replace(minimal, "    steps:", "    env: {K: v}\n    container: alpine:3\n    timeout-minutes: 5\n    steps:", 1), func(w *Workflow) error {
			j := w.Jobs[0]
			return eq(j.Env["K"]+j.Container+fmt.Sprint(j.TimeoutMinutes), "valpine:35")
		}},
		{"step keys", `
on: push
jobs:
  a:
    runs-on: x
    steps:
      - name: s
        run: r
        env: {E: "1"}
        if: always()
        timeout-minutes: 3
        working-directory: sub
        shell: sh
`, func(w *Workflow) error {
			s := w.Jobs[0].Steps[0]
			return eq(fmt.Sprintf("%s %v %v %d %s %s", s.Name, s.Env, s.If != nil, s.TimeoutMinutes, s.WorkingDirectory, s.Shell), "s map[E:1] true 3 sub sh")
		}},
		{"push filters", "on:\n  push:\n    branches: [main]\n    tags: ['v*']\n" + strings.TrimPrefix(minimal, "\non: push\n"), func(w *Workflow) error {
			return eq(fmt.Sprint(w.On.Push.Branches, w.On.Push.Tags), "[main] [v*]")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := mustParse(t, tt.src)
			if err := tt.check(w); err != nil {
				t.Error(err)
			}
		})
	}
}

func eq[T comparable](got, want T) error {
	if got != want {
		return fmt.Errorf("got %v, want %v", got, want)
	}
	return nil
}

func TestRejectedAndUnknownKeys(t *testing.T) {
	step := "      - run: x\n"
	tests := []struct {
		name string
		src  string
		line int
		msg  string
	}{
		{"step uses", "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - uses: actions/checkout@v4\n", 6, `key "uses" is not supported`},
		{"job uses (reusable workflow)", "on: push\njobs:\n  a:\n    uses: ./.cloudzilla/workflows/x.yml\n", 4, `key "uses" is not supported`},
		{"push paths and paths-ignore", "on:\n  push:\n    paths: ['a']\n    paths-ignore: ['b']\njobs: {}\n", 4, "push takes paths or paths-ignore, not both"},
		{"pull_request paths and paths-ignore", "on:\n  pull_request:\n    paths-ignore: ['b']\n    paths: ['a']\njobs: {}\n", 4, "pull_request takes paths or paths-ignore, not both"},
		{"only negative paths", "on:\n  push:\n    paths: ['!a']\njobs: {}\n", 3, "paths needs at least one pattern"},
		{"paths that cannot compile", "on:\n  push:\n    paths: ['api/**+']\njobs: {}\n", 3, `"api/**+" is not a valid pattern`},
		{"paths with a trailing slash", "on:\n  push:\n    paths: ['api/']\njobs: {}\n", 3, `"api/" never matches`},
		{"paths with a leading slash", "on:\n  push:\n    paths: ['/api/**']\njobs: {}\n", 3, `"/api/**" never matches`},
		{"paths with a dot segment", "on:\n  push:\n    paths-ignore: ['a', '!./api/**']\njobs: {}\n", 3, `"!./api/**" never matches`},
		{"paths with a character class", "on:\n  push:\n    paths: ['**/*.[jt]s']\njobs: {}\n", 3, "are not supported (use * instead)"},
		{"paths on workflow_dispatch", "on:\n  workflow_dispatch:\n    paths: ['a']\njobs: {}\n", 3, `unknown key "paths"`},
		{"pull_request_target", "on: pull_request_target\njobs: {}\n", 1, `key "pull_request_target" is not supported`},
		{"unsupported permission", "permissions:\n  contents: read\n  id-token: write\n" + minimal, 3, `permission "id-token" is not supported`},
		{"unknown permission", "on: push\njobs:\n  a:\n    permissions: {content: read}\n    runs-on: x\n    steps:\n" + step, 4, `unknown permission "content" (use contents, issues,`},
		{"unknown permission level", "permissions:\n  contents: admin\n" + minimal, 2, `permission "contents" must be read, write or none`},
		{"permission level that is a list", "permissions:\n  contents: [read]\n" + minimal, 2, `permission "contents" must be read, write or none`},
		{"duplicate permission", "permissions:\n  contents: read\n  contents: write\n" + minimal, 3, `duplicate key "contents"`},
		{"unknown permission set", "permissions: all\n" + minimal, 1, "permissions must be read-all, write-all or a mapping"},
		{"empty permissions key", "permissions:\n" + minimal, 1, "permissions must be read-all, write-all or a mapping"},
		{"long working-directory", "defaults:\n  run:\n    working-directory: " + strings.Repeat("d", 5000) + "\n" + minimal, 3, "working-directory is over the limit of 4096 bytes"},
		{"unknown key in defaults", "defaults:\n  shell: bash\n" + minimal, 2, `unknown key "shell"`},
		{"unknown key in defaults.run", "on: push\njobs:\n  a:\n    runs-on: x\n    defaults:\n      run:\n        env: {}\n    steps:\n" + step, 7, `unknown key "env"`},
		{"unknown default shell", "defaults:\n  run:\n    shell: pwsh\n" + minimal, 3, `shell must be "sh" or "bash"`},
		{"unknown top-level", "colour: red\n" + minimal, 1, `unknown key "colour"`},
		{"unknown job key", "on: push\njobs:\n  a:\n    runs-on: x\n    retries: 3\n    steps:\n" + step, 5, `unknown key "retries"`},
		{"unknown step key", "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: x\n        with: foo\n", 7, `unknown key "with"`},
		{"unknown event", "on: release\njobs: {}\n", 1, `unknown key "release"`},
		{"inputs on push", "on:\n  push:\n    inputs: {}\njobs: {}\n", 3, `unknown key "inputs"`},
		{"bad merge_group type", "on:\n  merge_group:\n    types: [destroyed]\njobs: {}\n", 3, `merge_group type "destroyed" is not supported`},
		{"merge_group paths", "on:\n  merge_group:\n    paths: ['a']\njobs: {}\n", 3, `unknown key "paths"`},
		{"bad pull_request type", "on:\n  pull_request:\n    types: [closed]\njobs: {}\n", 3, `pull_request type "closed" is not supported`},
		{"bad shell", "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: x\n        shell: pwsh\n", 7, `shell must be "sh" or "bash"`},
		{"step without run", "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - name: only\n", 6, `step requires "run"`},
		{"missing runs-on", "on: push\njobs:\n  a:\n    steps:\n" + step, 3, `job "a": runs-on is required`},
		{"missing on", "jobs:\n  a:\n    runs-on: x\n    steps:\n" + step, 1, `"on" is required`},
		{"no jobs", "on: push\n", 1, `"jobs" is required`},
		{"timeout not number", "on: push\njobs:\n  a:\n    runs-on: x\n    timeout-minutes: soon\n    steps:\n" + step, 5, `timeout-minutes must be a positive integer`},
		{"artifact without path", "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n" + step + "    artifacts:\n      - name: n\n", 8, `artifact requires "path"`},
		{"yaml syntax", "on: [push\njobs: {}\n", 0, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := firstError(t, tt.src)
			if tt.line != 0 && e.Line != tt.line {
				t.Errorf("line = %d, want %d (%v)", e.Line, tt.line, e)
			}
			if !strings.Contains(e.Message, tt.msg) {
				t.Errorf("message = %q, want it to contain %q", e.Message, tt.msg)
			}
			if e.File != "wf.yml" || e.Column < 1 {
				t.Errorf("file/column = %q/%d", e.File, e.Column)
			}
		})
	}
}

func TestEmptyStepsAndDuplicateJobs(t *testing.T) {
	e := firstError(t, "on: push\njobs:\n  a:\n    runs-on: x\n    steps: []\n")
	if e.Line != 5 || !strings.Contains(e.Message, `job "a": steps must not be empty`) {
		t.Errorf("got %v", e)
	}
	e = firstError(t, "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: x\n  a:\n    runs-on: x\n    steps:\n      - run: x\n")
	if e.Line != 7 || !strings.Contains(e.Message, `duplicate job id "a"`) {
		t.Errorf("got %v", e)
	}
}

func TestDuplicateJobNames(t *testing.T) {
	const head = "on: push\njobs:\n"
	const body = "    runs-on: x\n    steps:\n      - run: x\n"
	tests := map[string]string{
		"same name:":     head + "  a:\n    name: test\n" + body + "  b:\n    name: test\n" + body,
		"id vs name:":    head + "  a:\n" + body + "  b:\n    name: a\n" + body,
		"matrix values":  head + "  a:\n    strategy:\n      matrix:\n        os: [x, x]\n" + body,
		"matrix include": head + "  a:\n    strategy:\n      matrix:\n        include:\n          - os: x\n          - os: x\n" + body,
	}
	for name, src := range tests {
		t.Run(name, func(t *testing.T) {
			e := firstError(t, src)
			if !strings.Contains(e.Message, "duplicate job name") || e.Line == 0 {
				t.Errorf("got %v", e)
			}
		})
	}
}

func TestErrorString(t *testing.T) {
	e := Error{File: "f.yml", Line: 3, Column: 5, Message: "boom"}
	if e.Error() != "f.yml:3:5: boom" {
		t.Errorf("got %q", e.Error())
	}
}

func TestExpandedSizeLimits(t *testing.T) {
	const jobs = "jobs:\n  a:\n    runs-on: x\n    steps:\n      - run: y\n"
	aliases := func(size, n int) string {
		return "[&a \"" + strings.Repeat("x", size) + "\"" + strings.Repeat(", *a", n) + "]"
	}
	const expanded, list = "with its YAML aliases expanded", "is over the limit of 64 KiB"
	for name, tc := range map[string]struct{ doc, want string }{
		"paths":           {"on:\n  push:\n    paths: " + aliases(1000, 100) + "\n" + jobs, "paths " + list},
		"options":         {"on:\n  workflow_dispatch:\n    inputs:\n      v:\n        type: choice\n        options: " + aliases(1000, 100) + "\n" + jobs, "options " + list},
		"huge paths":      {"on:\n  push:\n    paths: " + aliases(500_000, 100_000) + "\n" + jobs, expanded},
		"bad templates":   {"on:\n  push:\n    paths: [&a \"${{" + strings.Repeat("x", 500_000) + "\"" + strings.Repeat(", *a", 100_000) + "]\n" + jobs, expanded},
		"another key":     {"on: push\n" + strings.Replace(jobs, "runs-on: x", "runs-on: "+aliases(500_000, 100_000), 1), expanded},
		"alias to itself": {"on: &a [*a]\n" + jobs, expanded},
	} {
		if _, errs := Parse("ci.yml", []byte(tc.doc)); len(errs) != 1 || !strings.Contains(errs[0].Message, tc.want) {
			t.Errorf("%s: %d errors, want one with %q", name, len(errs), tc.want)
		}
	}
}

func TestLongNamesCannotMultiplyInErrorsOrJobs(t *testing.T) {
	long := strings.Repeat("x", 500_000)
	job := func(keys string) string {
		return "on: push\njobs:\n  ? a" + long + "\n  : runs-on: x\n" + keys + "    steps:\n      - run: y\n"
	}
	var manyAxes, manyJobs strings.Builder
	for i := range 50_000 {
		fmt.Fprintf(&manyAxes, "        a%d: [1]\n", i)
		fmt.Fprintf(&manyJobs, "  j%d: {}\n", i)
	}
	for name, tc := range map[string]struct{ doc, want string }{
		"unknown needs":   {job("    needs: [" + strings.Repeat("b, ", 100_000) + "b]\n"), "job \"axxx"},
		"matrix values":   {job("    strategy:\n      matrix:\n        v: [" + strings.Repeat("1, ", 1500) + "1]\n"), "job limit exceeded"},
		"matrix includes": {job("    strategy:\n      matrix:\n        include: [" + strings.Repeat("{v: 1}, ", 50_000) + "{v: 1}]\n"), "matrix is over the limit"},
		"matrix axes":     {job("    strategy:\n      matrix:\n" + manyAxes.String()), "matrix is over the limit of 20 axes"},
		"repeated cycle":  {job("    needs: ["+strings.Repeat("b, ", 100_000)+"b]\n") + "  b:\n    runs-on: x\n    needs: [a" + long + "]\n    steps:\n      - run: y\n", "needs cycle"},
		"too many jobs":   {"on: push\njobs:\n" + manyJobs.String(), "job limit exceeded"},
	} {
		_, errs := Parse("ci.yml", []byte(tc.doc))
		size := 0
		for _, e := range errs {
			size += len(e.Message)
		}
		if len(errs) == 0 || size > 200_000 || !strings.HasPrefix(errs[0].Message, tc.want) {
			t.Errorf("%s: %d errors of %d bytes, want few that start with %q", name, len(errs), size, tc.want)
		}
	}
}

func TestDefaults_StepBeatsJobBeatsWorkflowKeyByKey(t *testing.T) {
	w := mustParse(t, `
on: push
jobs:
  inherits:
    runs-on: x
    steps:
      - run: a
      - run: b
        shell: sh
      - run: c
        working-directory: step
  overrides:
    runs-on: x
    steps:
      - run: a
      - run: b
        shell: bash
        working-directory: step
    defaults:
      run: {working-directory: job}
defaults:
  run:
    shell: bash
    working-directory: wf
`)
	want := [][][2]string{
		{{"bash", "wf"}, {"sh", "wf"}, {"bash", "step"}},
		{{"bash", "job"}, {"bash", "step"}},
	}
	for i, j := range w.Jobs {
		for k, st := range j.Steps {
			if got := [2]string{st.Shell, st.WorkingDirectory}; got != want[i][k] {
				t.Errorf("job %s step %d = %v, want %v", j.ID, k, got, want[i][k])
			}
		}
	}
}

func TestPermissions_AJobReplacesTheWorkflow(t *testing.T) {
	const jobs = `
jobs:
  inherits:
    runs-on: x
    steps: [{run: a}]
  narrows:
    runs-on: x
    permissions: {issues: write, contents: none}
    steps: [{run: a}]
  nothing:
    runs-on: x
    permissions: {}
    steps: [{run: a}]
  all:
    runs-on: x
    permissions: write-all
    steps: [{run: a}]
`
	for _, tt := range []struct {
		head string
		want []string
	}{
		{"on: push", []string{"contents: read, packages: read", "issues: write", "none", "contents: write, issues: write, pull-requests: write, statuses: write, actions: write, packages: write"}},
		{"on: push\npermissions: {contents: write}", []string{"contents: write", "issues: write", "none", ""}},
		{"on: push\npermissions: read-all", []string{"contents: read, issues: read, pull-requests: read, statuses: read, actions: read, packages: read", "", "", ""}},
	} {
		for i, j := range mustParse(t, tt.head+jobs).Jobs {
			if got := jobgrant.Effective(j.Permissions).String(); tt.want[i] != "" && got != tt.want[i] {
				t.Errorf("%s: job %s = %q, want %q", tt.head, j.ID, got, tt.want[i])
			}
		}
	}
}

func TestWorkingDirectory_RefusesSecrets(t *testing.T) {
	const job = "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: x\n"
	for _, name := range []string{"secrets.X", "github.token"} {
		for line, src := range map[int]string{7: job + "        working-directory: a/${{ " + name + " }}\n", 1: "defaults: {run: {working-directory: '${{ " + name + " }}'}}\n" + job} {
			if e := firstError(t, src); e.Line != line || !strings.Contains(e.Message, "working-directory can't use "+name) {
				t.Errorf("%s: %v, want line %d", name, e, line)
			}
		}
	}
}

func TestReadsToken(t *testing.T) {
	const job = "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: x\n"
	for name, tt := range map[string]struct {
		src           string
		token, secret bool
	}{
		"neither":                              {job + "        env: {A: '${{ secrets.OTHER }}'}\n", false, false},
		"step env":                             {job + "        env: {A: 'x ${{ github.token }}'}\n", true, false},
		"inside a function":                    {job + "        if: contains(format('{0}', secrets.GITHUB_TOKEN), 'a') || !github.token\n", true, true},
		"workflow env":                         {"env: {A: '${{ secrets.GITHUB_TOKEN }}'}\n" + job, false, true},
		"workflow env declared after the jobs": {job + "env: {A: '${{ github.token }}'}\n", true, false},
	} {
		if j := mustParse(t, tt.src).Jobs[0]; j.ReadsToken != tt.token || j.ReadsTokenSecret != tt.secret {
			t.Errorf("%s: github.token %v, secrets.GITHUB_TOKEN %v", name, j.ReadsToken, j.ReadsTokenSecret)
		}
	}
	e, err := ParseExpr("github.token != ''")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Bool(Context{GitHub: map[string]string{}}); err == nil || !strings.Contains(err.Error(), "only available on the runner") {
		t.Errorf("the server resolved github.token: %v", err)
	}
}
