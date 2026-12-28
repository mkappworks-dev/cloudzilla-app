package workflow

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

type fakeResolver struct {
	files map[string]string
	calls int
}

func (f *fakeResolver) Resolve(u Uses, wantWorkflow bool) (*Source, error) {
	f.calls++
	o := u.Origin
	key := u.Path
	if !u.Local {
		o.SHA = strings.Repeat("a", 40)
		if u.Pinned() {
			o.SHA = u.Ref
		}
	}
	if !o.Own() {
		key = o.Name() + "/" + u.Path
	}
	content, ok := f.files[strings.TrimSuffix(key, "/")]
	if !ok {
		return nil, errors.New("not found")
	}
	file := u.Path
	if !wantWorkflow {
		file = strings.TrimPrefix(u.Path+"/action.yml", "/")
	}
	return &Source{Origin: o, File: file, Content: []byte(content), SameOwner: o.Own() || o.Host == "" && o.Owner == "acme"}, nil
}

func stepsWorkflow(jobKeys, steps string) string {
	return "on: push\njobs:\n  a:\n    runs-on: x\n" + jobKeys + "    steps:\n" + steps
}

func parseUsing(files map[string]string, wf string) (*Workflow, []Error) {
	return ParseWithUses("w.yml", []byte(wf), DefaultLimits, &fakeResolver{files: files})
}

func composite(head, steps string) string {
	return head + "runs:\n  using: composite\n  steps:\n" + steps
}

const (
	sha    = "0123456789abcdef0123456789abcdef01234567"
	echoes = "    - {run: echo, shell: sh}\n"
)

func TestParseUses(t *testing.T) {
	outside := Origin{Host: "git.example", Owner: "o", Repo: "r", SHA: sha}
	for _, tc := range []struct {
		in       string
		from     Origin
		workflow bool
		origin   Origin
		path     string
		err      string
	}{
		{in: "./.cloudzilla/actions/setup", path: ".cloudzilla/actions/setup"},
		{in: "./.cloudzilla/actions/setup/", path: ".cloudzilla/actions/setup"},
		{in: "acme/ci@v1", origin: Origin{Owner: "acme", Repo: "ci"}},
		{in: "acme/ci/a/b@feat/x", origin: Origin{Owner: "acme", Repo: "ci"}, path: "a/b"},
		{in: "https://Git.Example/o/r/dir@" + sha, origin: Origin{Host: "git.example", Owner: "o", Repo: "r"}, path: "dir"},
		{in: "https://git.example:8443/o/r@v1", origin: Origin{Host: "git.example:8443", Owner: "o", Repo: "r"}},
		{in: "p/q@v1", from: outside, origin: Origin{Host: "git.example", Owner: "p", Repo: "q"}},
		{in: "./anywhere", from: outside, origin: outside, path: "anywhere"},
		{in: "./.cloudzilla/workflows/w.yml", workflow: true, path: ".cloudzilla/workflows/w.yml"},
		{in: "https://git.example/o/r/.github/workflows/w.yaml@v1", workflow: true, origin: Origin{Host: "git.example", Owner: "o", Repo: "r"}, path: ".github/workflows/w.yaml"},

		{in: "docker://alpine", err: "docker:// is not supported"},
		{in: "http://git.example/o/r@v1", err: "https://"},
		{in: "https://user:pw@git.example/o/r@v1", err: "not a host name"},
		{in: "https://git.example/o/r?x=1@v1", err: "not a name"},
		{in: "https://git.example/o@v1", err: "owner and a repository"},
		{in: "acme/ci", err: "needs a @ref"},
		{in: "ci@v1", err: "owner and a repository"},
		{in: "acme/ci@", err: "not a branch"},
		{in: "acme/ci@a..b", err: "not a branch"},
		{in: "acme/ci@-x", err: "not a branch"},
		{in: "acme/ci/../x@v1", err: "valid part of a path"},
		{in: "acme/ci//x@v1", err: "valid part of a path"},
		{in: "./../x", err: "valid part of a path"},
		{in: "./scripts/setup", err: "must be in .cloudzilla/actions/"},
		{in: "./.cloudzilla/actions/setup@v1", err: "takes no @ref"},
		{in: "./.cloudzilla/workflows/w.yml", err: "called by a job"},
		{in: "./.cloudzilla/actions/setup", workflow: true, err: "belongs on a step"},
		{in: "acme/ci/.github/workflows/w.yml@v1", workflow: true, err: "must be in .cloudzilla/workflows/"},
		{in: strings.Repeat("a", 2000) + "/b@v1", err: "over the limit"},
	} {
		u, err := parseUses(tc.in, tc.from, tc.workflow)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s: got %v, want %q", tc.in, err, tc.err)
			}
			continue
		}
		if err != nil || u.Origin != tc.origin || u.Path != tc.path {
			t.Errorf("%s: got %+v, %v", tc.in, u, err)
		}
	}
}

func TestUses_ExpandsNestedActions(t *testing.T) {
	files := map[string]string{
		".cloudzilla/actions/outer": composite(`name: Outer
inputs:
  version: {required: true}
  mode: {default: "${{ github.ref_name }}"}
outputs:
  path: {value: "${{ steps.in.outputs.dir }}"}
`, `    - {run: first, shell: sh}
    - id: in
      uses: acme/ci/inner@v1
      with: {v: "${{ inputs.version }}"}
    - {run: last, shell: bash}
`),
		"acme/ci/inner": composite("inputs: {v: {}}\noutputs: {dir: {value: \"${{ steps.s.outputs.d }}\"}}\n",
			"    - {id: s, run: inner, shell: sh, env: {U: \"${{ github.server_url }}\"}}\n"),
	}
	w, errs := parseUsing(files, stepsWorkflow("    defaults: {run: {working-directory: sub}}\n", `      - run: before
      - id: o
        uses: ./.cloudzilla/actions/outer
        timeout-minutes: 5
        with: {version: "${{ secrets.V }}"}
      - run: echo ${{ steps.o.outputs.path }}
`))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	j := w.Jobs[0]
	var got []string
	for _, s := range j.Steps {
		got = append(got, fmt.Sprintf("%.6s %d %s", s.Run, s.Frame, s.WorkingDirectory))
	}
	if want := []string{"before -1 sub", "first 0 ", "inner 1 ", "last 0 ", "echo $ -1 sub"}; !reflect.DeepEqual(got, want) {
		t.Errorf("steps %q, want %q", got, want)
	}
	if len(j.Frames) != 2 || j.Frames[0].Parent != -1 || j.Frames[1].Parent != 0 {
		t.Fatalf("frames %+v", j.Frames)
	}
	f := j.Frames[0]
	if f.ID != "o" || f.Name != "Outer" || f.TimeoutMinutes != 5 || f.With["version"] != "${{ secrets.V }}" || f.Defaults["mode"] != "${{ github.ref_name }}" {
		t.Errorf("outer frame %+v", f)
	}
	if f := j.Frames[1]; f.Origin.Repo != "ci" || f.Path != "inner" {
		t.Errorf("inner frame %+v", f)
	}
	if !j.ReadsServerURL {
		t.Error("a server_url read inside an action is not noted")
	}
}

func TestUses_NamesInAnOutsideFileFollowIt(t *testing.T) {
	files := map[string]string{
		"git.example/o/r":     composite("", "    - uses: ./sub\n    - uses: p/q@v1\n"),
		"git.example/o/r/sub": composite("", echoes),
		"git.example/p/q":     composite("", echoes),
	}
	w, errs := parseUsing(files, stepsWorkflow("", "      - uses: https://git.example/o/r@"+sha+"\n"))
	if len(errs) > 0 || len(w.Jobs[0].Frames) != 3 {
		t.Fatalf("%v", errs)
	}
	if o := w.Jobs[0].Frames[1].Origin; o.SHA != sha {
		t.Errorf("./ in an outside file resolved to %+v", o)
	}
}

func TestUses_Errors(t *testing.T) {
	const local = ".cloudzilla/actions/a"
	const call = "      - uses: ./.cloudzilla/actions/a\n"
	for name, tc := range map[string]struct {
		action, steps string
		file          string
		line          int
		want          string
	}{
		"node":             {"runs:\n  using: node24\n  main: x.js\n", call, local, 2, `"node24", and only composite`},
		"docker":           {"runs:\n  using: docker\n  image: x\n", call, local, 2, `"docker", and only composite`},
		"secret":           {composite("", "    - {run: \"${{ secrets.X }}\", shell: sh}\n"), call, local, 4, "can't read secrets.X"},
		"token":            {composite("", "    - {run: \"${{ github.token }}\", shell: sh}\n"), call, local, 4, "can't read github.token"},
		"matrix":           {composite("", "    - {run: \"${{ matrix.x }}\", shell: sh}\n"), call, local, 4, "can't read matrix.x"},
		"needs":            {composite("", "    - {run: \"${{ needs.b.result }}\", shell: sh}\n"), call, local, 4, "can't read needs.b.result"},
		"hashFiles":        {composite("", "    - {run: \"${{ hashFiles('x') }}\", shell: sh}\n"), call, local, 4, "hashFiles()"},
		"secret default":   {composite("inputs:\n  k:\n    default: ${{ secrets.X }}\n", echoes), call, local, 3, "can't read secrets.X"},
		"steps default":    {composite("inputs:\n  k:\n    default: ${{ inputs.X }}\n", echoes), call, local, 3, "default can't use inputs.X"},
		"no shell":         {composite("", "    - run: x\n"), call, local, 4, `requires "shell"`},
		"inner timeout":    {composite("", "    - {run: x, shell: sh, timeout-minutes: 1}\n"), call, local, 4, "timeout-minutes"},
		"no runs":          {"name: x\n", call, local, 1, `"runs" is required`},
		"no steps":         {"runs:\n  using: composite\n", call, local, 2, "steps must not be empty"},
		"unknown key":      {composite("foo: 1\n", echoes), call, local, 1, `unknown key "foo"`},
		"later step":       {composite("", "    - {run: \"${{ steps.z.outputs.a }}\", shell: sh}\n    - {id: z, run: x, shell: sh}\n"), call, local, 4, "has not run yet"},
		"unknown with":     {composite("", echoes), call + "        with: {nope: 1}\n", "w.yml", 7, `has no input "nope"`},
		"missing input":    {composite("inputs: {k: {required: true}}\n", echoes), call, "w.yml", 6, `requires the input "k"`},
		"unknown output":   {composite("", echoes), "      - {id: s, uses: ./.cloudzilla/actions/a}\n      - run: ${{ steps.s.outputs.no }}\n", "w.yml", 7, `has no output "no"`},
		"uses and run":     {composite("", echoes), call + "        run: x\n", "w.yml", 7, `takes no "run"`},
		"uses and shell":   {composite("", echoes), call + "        shell: sh\n", "w.yml", 7, `takes no "shell"`},
		"with alone":       {"", "      - run: x\n        with: {a: b}\n", "w.yml", 7, `"with" needs "uses"`},
		"expression":       {"", "      - uses: a/b@${{ github.ref }}\n", "w.yml", 6, "can't hold an expression"},
		"not found":        {"", "      - uses: actions/checkout@v4\n", "w.yml", 6, "not found"},
		"path in workflow": {"", "      - run: ${{ github.action_path }}\n", "w.yml", 6, "only be used in an action"},
		"cycle":            {composite("", "    - uses: ./.cloudzilla/actions/a\n"), call, local, 4, "a/action.yml -> .cloudzilla/actions/a/action.yml"},
	} {
		t.Run(name, func(t *testing.T) {
			_, errs := parseUsing(map[string]string{local: tc.action}, stepsWorkflow("", tc.steps))
			if tc.file == local {
				tc.file += "/action.yml"
			}
			if len(errs) != 1 || errs[0].File != tc.file || errs[0].Line != tc.line || !strings.Contains(errs[0].Message, tc.want) {
				t.Errorf("got %v, want %s:%d %q", errs, tc.file, tc.line, tc.want)
			}
		})
	}
}

func TestUses_EnvironmentNeedsCommits(t *testing.T) {
	files := map[string]string{
		"acme/ci":                  composite("", echoes),
		".cloudzilla/actions/ok":   composite("", "    - uses: acme/ci@"+sha+"\n"),
		".cloudzilla/actions/deep": composite("", "    - uses: acme/ci@v1\n"),
	}
	for uses, want := range map[string]string{
		"./.cloudzilla/actions/ok":   "",
		"acme/ci@" + sha:             "",
		"acme/ci@v1":                 `needs a full commit SHA in uses "acme/ci@v1"`,
		"./.cloudzilla/actions/deep": `needs a full commit SHA in uses "acme/ci@v1"`,
	} {
		_, errs := parseUsing(files, stepsWorkflow("    environment: production\n", "      - uses: "+uses+"\n"))
		if want == "" && len(errs) > 0 || want != "" && (len(errs) != 1 || errs[0].Line != 7 || !strings.Contains(errs[0].Message, want)) {
			t.Errorf("%s: got %v, want %q", uses, errs, want)
		}
	}
}

func TestUses_Limits(t *testing.T) {
	nested := func(n int) map[string]string {
		files := map[string]string{}
		for i := 1; i < n; i++ {
			files[fmt.Sprintf(".cloudzilla/actions/a%d", i)] = composite("", fmt.Sprintf("    - uses: ./.cloudzilla/actions/a%d\n", i+1))
		}
		files[fmt.Sprintf(".cloudzilla/actions/a%d", n)] = composite("", echoes)
		return files
	}
	wide := func(n int) (map[string]string, string) {
		files, steps := map[string]string{}, ""
		for i := range n {
			files[fmt.Sprintf(".cloudzilla/actions/a%d", i)] = composite("", echoes)
			steps += fmt.Sprintf("      - uses: ./.cloudzilla/actions/a%d\n", i)
		}
		return files, steps
	}
	check := func(name string, files map[string]string, steps, want string) {
		t.Helper()
		_, errs := parseUsing(files, stepsWorkflow("", steps))
		if want == "" && len(errs) > 0 || want != "" && (len(errs) == 0 || !strings.Contains(errs[0].Message, want)) {
			t.Errorf("%s: got %v, want %q", name, errs, want)
		}
	}
	first := "      - uses: ./.cloudzilla/actions/a1\n"
	check("5 levels", nested(5), first, "")
	check("6 levels", nested(6), first, "nested 5 deep")
	files, steps := wide(20)
	check("20 sources", files, steps, "")
	files, steps = wide(21)
	check("21 sources", files, steps, "may use 20")
	check("200 steps", map[string]string{".cloudzilla/actions/a1": composite("", strings.Repeat(echoes, 100))}, first+first, "")
	check("201 steps", map[string]string{".cloudzilla/actions/a1": composite("", strings.Repeat(echoes, 100))}, first+first+"      - run: x\n", "step limit exceeded")

	bomb := nested(5)
	for i := 1; i < 5; i++ {
		name := fmt.Sprintf(".cloudzilla/actions/a%d", i)
		bomb[name] = composite("", strings.Repeat(fmt.Sprintf("    - uses: ./.cloudzilla/actions/a%d\n", i+1), 200))
	}
	check("200^4 steps", bomb, first, "step limit exceeded")
}

func TestUses_ALaterJobAfterTheLimitsIsNotExpanded(t *testing.T) {
	files := map[string]string{".cloudzilla/actions/a1": composite("", strings.Repeat(echoes, 100))}
	call := "      - uses: ./.cloudzilla/actions/a1\n"
	second := "  b:\n    runs-on: x\n    steps:\n" + call
	for name, first := range map[string]string{
		"step limit":  strings.Repeat(call, 4),
		"error limit": strings.Repeat("      - nope: x\n", maxErrors+5),
	} {
		if _, errs := parseUsing(files, stepsWorkflow("", first)+second); len(errs) == 0 {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestUses_FailedLookupsCountTowardTheLimit(t *testing.T) {
	steps := ""
	for i := range 60 {
		steps += fmt.Sprintf("      - uses: acme/missing@v%d\n", i%30)
	}
	r := &fakeResolver{}
	if _, errs := ParseWithUses("w.yml", []byte(stepsWorkflow("", steps)), DefaultLimits, r); len(errs) == 0 || r.calls != maxSources {
		t.Errorf("%d lookups, %d errors", r.calls, len(errs))
	}
}

func TestUses_RefusedWithoutAResolver(t *testing.T) {
	_, errs := Parse("w.yml", []byte(stepsWorkflow("", "      - uses: a/b@v1\n")))
	if len(errs) == 0 || !strings.Contains(errs[0].Message, `"uses" is not supported`) {
		t.Errorf("got %v", errs)
	}
}

func TestUses_AWorkflowWithoutItIsUnchanged(t *testing.T) {
	wf := []byte(matrixWorkflow("        a: [1,2]\n"))
	plain, errs := Parse("w.yml", wf)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	r := &fakeResolver{}
	using, errs := ParseWithUses("w.yml", wf, DefaultLimits, r)
	if len(errs) > 0 || r.calls != 0 || !reflect.DeepEqual(plain, using) {
		t.Errorf("%v, %d calls", errs, r.calls)
	}
}

func TestWrittenUses(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		want    []string
	}{
		"workflow": {"on: push\njobs:\n  call: {uses: ./w.yml}\n  a:\n    env: {uses: no}\n    steps: [{run: 'uses: no'}, {uses: o/r@v1}] # uses: no\n", []string{"./w.yml", "o/r@v1"}},
		"action":   {composite("name: x\n", "    - &s {uses: ./a}\n    - *s\n"), []string{"./a", "./a"}},
		"invalid":  {"jobs: [", nil},
		"scalars":  {"jobs: {a: 1, b: {steps: 2}, c: {uses: [x]}}\nruns: 3\n", nil},
		"empty":    {"", nil},
	} {
		if got := WrittenUses([]byte(tc.content)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
