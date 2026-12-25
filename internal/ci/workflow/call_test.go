package workflow

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/jobgrant"
)

const calledDir = ".cloudzilla/workflows/"

func callJob(uses, rest string) string {
	return "on: push\njobs:\n  rel:\n    uses: " + uses + "\n" + rest
}

func called(trigger, jobs string) string {
	if trigger != "" {
		trigger = ":\n" + trigger
	} else {
		trigger = ":\n"
	}
	return "on:\n  workflow_call" + trigger + "jobs:\n" + jobs
}

const oneJob = "  b:\n    runs-on: x\n    steps: [{run: make}]\n"

func jobNames(w *Workflow) string {
	var out []string
	for _, j := range w.Jobs {
		out = append(out, j.Name)
	}
	return strings.Join(out, "; ")
}

func parseCalls(t *testing.T, files map[string]string, wf string) *Workflow {
	t.Helper()
	w, errs := parseUsing(files, wf)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	return w
}

func TestCall_ExpandsBelowTheCallingJob(t *testing.T) {
	files := map[string]string{
		calledDir + "r.yml": called("    inputs:\n      n: {type: number, default: 3}\n    outputs:\n      v: {value: \"${{ jobs.b.outputs.v }}\"}\n",
			"  b:\n    runs-on: x\n    outputs: {v: \"1\"}\n    env: {A: job}\n    steps: [{run: make}]\n  c:\n    needs: b\n    strategy: {matrix: {os: [l, m]}}\n    runs-on: x\n    steps: [{run: \"echo ${{ needs.b.outputs.v }}\"}]\n  d:\n    needs: c\n    uses: ./.cloudzilla/workflows/s.yml\n") + "env: {A: file, B: file}\n",
		calledDir + "s.yml": called("", oneJob),
	}
	w := parseCalls(t, files, callJob("./.cloudzilla/workflows/r.yml", "    strategy: {matrix: {ch: [x, y]}}\n    with: {n: \"${{ matrix.ch }}\"}\n  end:\n    needs: rel\n    runs-on: x\n    steps: [{run: \"${{ needs.rel.outputs.v }}\"}]\n")+"env: {TOP: caller}\n")
	want := "rel (x); rel (x) / b; rel (x) / c (l); rel (x) / c (m); rel (x) / d; rel (x) / d / b; rel (y); rel (y) / b; rel (y) / c (l); rel (y) / c (m); rel (y) / d; rel (y) / d / b; end"
	if got := jobNames(w); got != want {
		t.Fatalf("jobs %s", got)
	}
	call, b, c, deep := w.Jobs[0], w.Jobs[1], w.Jobs[2], w.Jobs[5]
	if call.Call == nil || call.Call.With["n"] != "${{ matrix.ch }}" || len(call.Call.Inputs) != 1 || call.Outputs["v"] != "${{ jobs.b.outputs.v }}" || call.Parent != "" {
		t.Errorf("call %+v", call)
	}
	if !maps.Equal(b.Env, map[string]string{"A": "job", "B": "file"}) || b.Parent != "rel (x)" || b.Secrets == nil {
		t.Errorf("called %+v", b)
	}
	if c.ID != "rel (x) / c" || !slices.Equal(c.Needs, []string{"rel (x) / b"}) || c.Check != "rel (x) / c (l)" {
		t.Errorf("%q needs %q, check %q", c.ID, c.Needs, c.Check)
	}
	if deep.Parent != "rel (x) / d" || w.Jobs[4].Parent != "rel (x)" {
		t.Errorf("parents %q, %q", deep.Parent, w.Jobs[4].Parent)
	}
}

func TestCall_Errors(t *testing.T) {
	local := "./.cloudzilla/workflows/r.yml"
	needIn := called("    inputs: {ch: {type: string, required: true}, flag: {type: boolean}}\n", oneJob)
	for name, tc := range map[string]struct{ file, wf, want string }{
		"no trigger":            {"on: push\njobs:\n" + oneJob, callJob(local, ""), "has no workflow_call trigger"},
		"missing input":         {needIn, callJob(local, ""), `requires the input "ch"`},
		"unknown input":         {needIn, callJob(local, "    with: {ch: a, x: b}\n"), `has no input "x"`},
		"wrong input":           {needIn, callJob(local, "    with: {ch: a, flag: maybe}\n"), "flag must be true or false"},
		"choice":                {called("    inputs: {a: {type: choice, options: [x]}}\n", oneJob), callJob(local, ""), "string, boolean and number"},
		"steps beside uses":     {called("", oneJob), callJob(local, "    runs-on: x\n"), `a job with uses takes no "runs-on"`},
		"environment":           {called("", oneJob), callJob(local, "    environment: p\n"), `takes no "environment"`},
		"secret in with":        {needIn, callJob(local, "    with: {ch: \"${{ secrets.A }}\"}\n"), "can't use secrets.A"},
		"token in with":         {needIn, callJob(local, "    with: {ch: \"${{ github.token }}\"}\n"), "can't use github.token"},
		"env in with":           {needIn, callJob(local, "    with: {ch: \"${{ env.A }}\"}\n"), "can't use env.A"},
		"unneeded needs":        {needIn, callJob(local, "    with: {ch: \"${{ needs.b.outputs.v }}\"}\n"), `does not list "b" in needs`},
		"concurrency":           {called("", oneJob) + "concurrency: a\n", callJob(local, ""), "sets concurrency"},
		"undeclared secret":     {called("", oneJob), callJob(local, "    secrets: {a: \"${{ secrets.A }}\"}\n"), `has no secret "a"`},
		"required secret":       {called("    secrets: {a: {required: true}}\n", oneJob), callJob(local, ""), `requires the secret "a"`},
		"composed secret":       {called("    secrets: {a: }\n", oneJob), callJob(local, "    secrets: {a: \"x${{ secrets.A }}\"}\n"), "must be exactly ${{ secrets.NAME }}"},
		"unhanded secret":       {called("", "  b:\n    runs-on: x\n    steps: [{run: \"${{ secrets.A }}\"}]\n"), callJob(local, ""), "secrets.A is neither declared"},
		"unhanded workflow env": {called("", oneJob) + "env: {X: \"${{ secrets.A }}\"}\n", callJob(local, ""), "secrets.A is neither declared"},
		"more permissions":      {called("", oneJob) + "permissions: {contents: write}\n", callJob(local, ""), "permission contents: write is more than the calling job has"},
		"more on a job":         {called("", "  b:\n    permissions: {issues: write}\n    runs-on: x\n    steps: [{run: x}]\n"), callJob(local, "    permissions: {issues: read}\n"), "permission issues: write"},
		"unknown output":        {called("    outputs: {v: {value: \"${{ jobs.b.outputs.v }}\"}}\n", oneJob), callJob(local, ""), `job "b" has no output "v"`},
		"unknown job":           {called("    outputs: {v: {value: \"${{ jobs.z.outputs.v }}\"}}\n", oneJob), callJob(local, ""), `there is no job "z"`},
		"jobs elsewhere":        {called("", "  b:\n    runs-on: x\n    steps: [{run: \"${{ jobs.b.outputs.v }}\"}]\n"), callJob(local, ""), "only be used in the outputs of workflow_call"},
		"cycle":                 {called("", "  b:\n    uses: ./.cloudzilla/workflows/r.yml\n"), callJob(local, ""), "uses cycle"},
		"read of an output":     {called("", oneJob), callJob(local, "  e:\n    needs: rel\n    runs-on: x\n    steps: [{run: \"${{ needs.rel.outputs.v }}\"}]\n"), `job "rel" has no output "v"`},
		"an action":             {called("", oneJob), callJob("./.cloudzilla/actions/x", ""), "a job calls a workflow file"},
	} {
		_, errs := parseUsing(map[string]string{calledDir + "r.yml": tc.file}, tc.wf)
		if len(errs) == 0 || !strings.Contains(fmt.Sprint(errs), tc.want) {
			t.Errorf("%s: %v, want %q", name, errs, tc.want)
		}
	}
}

func TestCall_SecretsKeepTheRepositorysNames(t *testing.T) {
	inner := called("    secrets: {deep: , tok: , missing: }\n", "  b:\n    runs-on: x\n    steps: [{run: \"${{ secrets.deep }}${{ secrets.missing }}${{ secrets.GITHUB_TOKEN }}\"}]\n")
	outer := func(secrets string) string {
		return called("    secrets: {key: }\n", "  c:\n    uses: ./.cloudzilla/workflows/s.yml\n    secrets: "+secrets+"\n")
	}
	run := func(outerSecrets, top string) map[string]string {
		t.Helper()
		w := parseCalls(t, map[string]string{calledDir + "r.yml": outer(outerSecrets), calledDir + "s.yml": inner}, callJob("./.cloudzilla/workflows/r.yml", top))
		return w.Jobs[len(w.Jobs)-1].Secrets
	}
	got := run("{deep: \"${{ secrets.key }}\", tok: \"${{ secrets.GITHUB_TOKEN }}\"}", "    secrets: {key: \"${{ secrets.PROD }}\"}\n")
	if !maps.Equal(got, map[string]string{"deep": "PROD", "tok": ""}) {
		t.Errorf("mapped %v", got)
	}
	if got := run("inherit", "    secrets: inherit\n"); got != nil {
		t.Errorf("inherited %v", got)
	}
	if got := run("inherit", "    secrets: {key: \"${{ secrets.PROD }}\"}\n"); !maps.Equal(got, map[string]string{"key": "PROD"}) {
		t.Errorf("inherited from a mapping %v", got)
	}
	_, errs := parseUsing(map[string]string{calledDir + "r.yml": outer("{deep: \"${{ secrets.other }}\"}"), calledDir + "s.yml": inner}, callJob("./.cloudzilla/workflows/r.yml", ""))
	if !strings.Contains(fmt.Sprint(errs), "secrets.other is neither declared") {
		t.Errorf("errors %v", errs)
	}
}

func TestCall_PermissionsAreHandedDown(t *testing.T) {
	files := map[string]string{
		calledDir + "r.yml": called("", "  b:\n    runs-on: x\n    steps: [{run: x}]\n  c:\n    uses: ./.cloudzilla/workflows/s.yml\n    permissions: {contents: read}\n"),
		calledDir + "s.yml": called("", oneJob),
	}
	w := parseCalls(t, files, "permissions: {contents: write, issues: read}\n"+callJob("./.cloudzilla/workflows/r.yml", ""))
	if got := w.Jobs[1].Permissions; !maps.Equal(got, jobgrant.Permissions{"contents": "write", "issues": "read"}) {
		t.Errorf("the called job has %v", got)
	}
	if got := w.Jobs[3].Permissions; !maps.Equal(got, jobgrant.Permissions{"contents": "read"}) {
		t.Errorf("one level down %v", got)
	}
	files[calledDir+"s.yml"] += "permissions: {issues: read}\n"
	if _, errs := parseUsing(files, "permissions: {contents: write, issues: read}\n"+callJob("./.cloudzilla/workflows/r.yml", "")); !strings.Contains(fmt.Sprint(errs), "permission issues: read") {
		t.Errorf("errors %v", errs)
	}
}

func TestCall_AnotherOwnersWorkflow(t *testing.T) {
	key := "other/ci/.cloudzilla/workflows/r.yml"
	uses := key + "@" + sha
	plain := called("    secrets: {a: }\n", oneJob)
	w := parseCalls(t, map[string]string{key: plain}, callJob(uses, "    secrets: {a: \"${{ secrets.A }}\"}\n"))
	if j := w.Jobs[1]; j.CacheNamespace != "other/ci" || len(j.Workflows) != 1 || j.Workflows[0].SHA != sha {
		t.Errorf("called %+v", j)
	}
	// Each owner on the way keeps its caches from the one before it.
	third := "third/ci/.cloudzilla/workflows/t.yml"
	w = parseCalls(t, map[string]string{key: called("", "  c:\n    uses: "+third+"@"+sha+"\n"), third: called("", oneJob)}, callJob(uses, ""))
	if j := w.Jobs[len(w.Jobs)-1]; j.CacheNamespace != "other/ci > third/ci" {
		t.Errorf("namespace %q", j.CacheNamespace)
	}
	back := called("", "  c:\n    uses: acme/ci/.cloudzilla/workflows/s.yml@"+sha+"\n")
	deploy := called("", "  b:\n    environment: prod\n    runs-on: x\n    steps: [{run: x}]\n")
	for name, tc := range map[string]struct {
		files map[string]string
		wf    string
		want  string
	}{
		"inherit":                {map[string]string{key: plain}, callJob(uses, "    secrets: inherit\n"), "only for a workflow of the same owner"},
		"environment":            {map[string]string{key: deploy}, callJob(uses, ""), "belongs to another owner"},
		"environment through it": {map[string]string{key: back, "acme/ci/.cloudzilla/workflows/s.yml": deploy}, callJob(uses, ""), "other/ci belongs to another owner"},
	} {
		if _, errs := parseUsing(tc.files, tc.wf); !strings.Contains(fmt.Sprint(errs), tc.want) {
			t.Errorf("%s: %v", name, errs)
		}
	}
	if w = parseCalls(t, map[string]string{"acme/ci/.cloudzilla/workflows/r.yml": deploy}, callJob("acme/ci/.cloudzilla/workflows/r.yml@"+sha, "")); w.Jobs[1].Environment != "prod" || w.Jobs[1].CacheNamespace != "" {
		t.Errorf("same owner %+v", w.Jobs[1])
	}
	_, errs := parseUsing(map[string]string{"acme/ci/.cloudzilla/workflows/r.yml": deploy}, callJob("acme/ci/.cloudzilla/workflows/r.yml@v1", ""))
	if !strings.Contains(fmt.Sprint(errs), "needs a full commit SHA") {
		t.Errorf("a tag on the way to an environment: %v", errs)
	}
}

func TestCall_AnUnmappedSecretIsAllowedWithAnEnvironment(t *testing.T) {
	w := parseCalls(t, map[string]string{calledDir + "r.yml": called("", "  b:\n    environment: prod\n    runs-on: x\n    steps: [{run: \"${{ secrets.ONLY_THERE }}\"}]\n")}, callJob("./.cloudzilla/workflows/r.yml", ""))
	if s := w.Jobs[1].Secrets; s == nil || len(s) != 0 {
		t.Errorf("secrets %v", s)
	}
}

func TestCall_Limits(t *testing.T) {
	chain := func(n int) map[string]string {
		files := map[string]string{}
		for i := 1; i <= n; i++ {
			files[fmt.Sprintf("%s%d.yml", calledDir, i)] = called("", fmt.Sprintf("  c:\n    uses: ./.cloudzilla/workflows/%d.yml\n", i+1))
		}
		files[fmt.Sprintf("%s%d.yml", calledDir, n)] = called("", oneJob)
		return files
	}
	first := callJob("./.cloudzilla/workflows/1.yml", "")
	if _, errs := parseUsing(chain(3), first); len(errs) > 0 {
		t.Errorf("4 levels: %v", errs)
	}
	if _, errs := parseUsing(chain(4), first); !strings.Contains(fmt.Sprint(errs), "nested 4 deep") {
		t.Errorf("5 levels: %v", errs)
	}

	fan := func(n int) string {
		jobs := ""
		for i := range n {
			jobs += fmt.Sprintf("  j%d:\n    runs-on: x\n    steps: [{run: x}]\n", i)
		}
		return called("", jobs)
	}
	twice := callJob("./.cloudzilla/workflows/r.yml", "  again:\n    uses: ./.cloudzilla/workflows/r.yml\n")
	if w := parseCalls(t, map[string]string{calledDir + "r.yml": fan(25)}, twice); len(w.Jobs) != 52 {
		t.Errorf("%d rows", len(w.Jobs))
	}
	if _, errs := parseUsing(map[string]string{calledDir + "r.yml": fan(26)}, twice); !strings.Contains(fmt.Sprint(errs), "52 jobs, the limit is 50") {
		t.Errorf("52 jobs: %v", errs)
	}
	calls := func(next string) string {
		jobs := ""
		for i := range 50 {
			jobs += fmt.Sprintf("  j%d:\n    uses: ./.cloudzilla/workflows/%s.yml\n", i, next)
		}
		return called("", jobs)
	}
	if _, errs := parseUsing(map[string]string{calledDir + "1.yml": calls("2"), calledDir + "2.yml": calls("3"), calledDir + "3.yml": fan(50)}, first); !strings.Contains(fmt.Sprint(errs), "job limit exceeded") {
		t.Errorf("fan-out: %v", errs)
	}
}

type pendingResolver struct{}

func (pendingResolver) Resolve(Uses, bool) (*Source, error) { return nil, ErrPending }

func TestCall_AnOutputOfACallThatIsNotLoadedYetIsNoError(t *testing.T) {
	mid := called("    outputs: {v: {value: \"${{ jobs.a.outputs.v }}\"}}\n", "  a:\n    uses: ./.cloudzilla/workflows/leaf.yml\n")
	if _, errs := ParseWithUses(calledDir+"mid.yml", []byte(mid), DefaultLimits, pendingResolver{}); slices.ContainsFunc(errs, func(e Error) bool { return !e.Pending }) {
		t.Errorf("errors: %v", errs)
	}
}

func TestCheck_KeepsMatrixValuesWithParentheses(t *testing.T) {
	w := parseCalls(t, nil, "on: push\njobs:\n  test:\n    name: Tests\n    strategy: {matrix: {os: [\"linux (x64)\", \"mac (x64)\"]}}\n    runs-on: x\n    steps: [{run: x}]\n")
	if w.Jobs[0].Check != "test (linux (x64))" || w.Jobs[1].Check != "test (mac (x64))" {
		t.Errorf("checks %q and %q", w.Jobs[0].Check, w.Jobs[1].Check)
	}
}
