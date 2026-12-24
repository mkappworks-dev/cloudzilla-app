package workflow

import (
	"strings"
	"testing"
)

const outputsWorkflow = `on: push
jobs:
  build:
    runs-on: linux
    outputs:
      version: ${{ steps.v.outputs.version }}
      fixed: x
    steps:
      - id: v
        run: a
      - run: b
        env: {V: "${{ steps.v.outputs.version }}"}
        if: steps.v.outputs.version != ''
    artifacts:
      - {name: "a-${{ steps.v.outputs.version }}", path: b}
  deploy:
    needs: build
    if: needs.build.outputs.version != ''
    runs-on: linux
    env: {V: "${{ needs.build.outputs.version }}"}
    services:
      db: {image: x, env: {V: "${{ needs.build.outputs.fixed }}"}}
    steps: [{run: c}]
`

func TestParse_Outputs(t *testing.T) {
	w, errs := Parse("w.yml", []byte(outputsWorkflow))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	build, deploy := w.Jobs[0], w.Jobs[1]
	if build.Steps[0].ID != "v" || len(build.Outputs) != 2 || build.Outputs["fixed"] != "x" || build.ReadsNeedsOutputs {
		t.Errorf("build = %+v", build)
	}
	if !deploy.ReadsNeedsOutputs || !deploy.If.ReadsNeedsOutputs() || build.Steps[1].If.ReadsNeedsOutputs() {
		t.Errorf("deploy = %+v", deploy)
	}
}

func TestParse_OutputErrorsNameTheLine(t *testing.T) {
	for name, tt := range map[string]struct {
		old, new string
		line     int
		want     string
	}{
		"unknown step in outputs":   {"steps.v.outputs.version }}\n      fixed", "steps.x.outputs.version }}\n      fixed", 6, `no step with the id "x"`},
		"unknown step in an if":     {"if: steps.v", "if: steps.x", 13, `no step with the id "x"`},
		"unknown step in artifacts": {"a-${{ steps.v", "a-${{ steps.x", 15, `no step with the id "x"`},
		"a step's own output":       {"run: a", "run: '${{ steps.v.outputs.a }}'", 10, "has not run yet"},
		"a later step":              {"        run: a", "        run: '${{ steps.w.outputs.a }}'\n      - {id: w, run: x}", 10, "has not run yet"},
		"steps in the job's if":     {"if: needs.build.outputs.version", "if: steps.v.outputs.version", 18, "can only be used in a step"},
		"steps in the job's env":    {"env: {V: \"${{ needs.build.outputs.version", "env: {V: \"${{ steps.v.outputs.version", 20, "can only be used in a step"},
		"undeclared output":         {"needs.build.outputs.fixed", "needs.build.outputs.other", 22, `job "build" has no output "other"`},
		"a job not in needs":        {"    needs: build\n", "    needs: []\n", 18, `does not list "build" in needs`},
		"needs at the top":          {"on: push\n", "on: push\nenv: {A: '${{ needs.build.outputs.version }}'}\n", 2, "inside a job"},
		"steps at the top":          {"on: push\n", "on: push\nenv: {A: '${{ steps.v.outputs.version }}'}\n", 2, "inside a job"},
		"an output in the name":     {"    needs: build\n", "    needs: build\n    name: ${{ needs.build.outputs.version }}\n", 18, "name can't use needs.build"},
		"an output as the image":    {"    needs: build\n", "    needs: build\n    container: ${{ needs.build.outputs.version }}\n", 18, "container can't use needs.build"},
		"an output as a label":      {"    needs: build\n", "    needs: build\n    runs-on: ['${{ needs.build.outputs.version }}']\n", 18, "runs-on can't use needs.build"},
		"an output in a path":       {"path: b}", "path: '${{ steps.v.outputs.version }}'}", 15, "artifact path can't use steps.v"},
		"a bad id":                  {"id: v\n", "id: 1v\n", 9, "start with a letter"},
		"an expression as id":       {"id: v\n", "id: ${{ github.sha }}\n", 9, "can't hold an expression"},
		"a duplicate id":            {"      - run: b", "      - id: v\n        run: b", 11, `duplicate step id "v"`},
		"a bad output name":         {"fixed: x", "a.b: x", 7, "output name"},
		"a list of outputs":         {"      version: ${{ steps.v.outputs.version }}\n      fixed: x\n", "      - a\n", 6, "outputs must be a mapping"},
	} {
		t.Run(name, func(t *testing.T) {
			if !strings.Contains(outputsWorkflow, tt.old) {
				t.Fatalf("the workflow has no %q", tt.old)
			}
			_, errs := Parse("w.yml", []byte(strings.Replace(outputsWorkflow, tt.old, tt.new, 1)))
			for _, e := range errs {
				if e.Line == tt.line && strings.Contains(e.Message, tt.want) {
					return
				}
			}
			t.Errorf("no error at line %d with %q in %v", tt.line, tt.want, errs)
		})
	}
}

func TestInterpolate_Outputs(t *testing.T) {
	ctx := Context{NeedsOutputs: map[string]map[string]string{"a": {"x": "1"}}, Steps: map[string]map[string]string{"s-1": {"y_z": "2"}}}
	got, err := Interpolate("${{ needs.a.outputs.x }}${{ steps.s-1.outputs.y_z }}${{ needs.b.outputs.x }}${{ steps.s-1.outputs.none }}.", ctx)
	if err != nil || got != "12." {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestExpressions_CannotMultiplyALargeOutput(t *testing.T) {
	ctx := Context{NeedsOutputs: map[string]map[string]string{"a": {"x": strings.Repeat("x", 1<<20)}}}
	nested := "'' == '1'"
	for range 6 {
		nested = "format('{0}', needs.a.outputs.x) == (" + nested + ")"
	}
	for _, src := range []string{"format('{0}{0}{0}{0}{0}', needs.a.outputs.x)", nested} {
		e, err := ParseExpr(src)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Eval(ctx); err != errResultTooLarge {
			t.Errorf("%.40s: err = %v", src, err)
		}
	}
	for _, op := range []string{"contains(needs.a.outputs.x, 'y')", "needs.a.outputs.x == 'y'"} {
		e, err := ParseExpr("!(" + strings.Repeat(op+" || ", 99) + op + ")")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Eval(ctx); err != errComparesTooMuch {
			t.Errorf("%s: err = %v", op, err)
		}
	}
	if _, err := Interpolate(strings.Repeat("${{ needs.a.outputs.x }}", 5), ctx); err != errResultTooLarge {
		t.Errorf("template: err = %v", err)
	}
	if out, err := Interpolate("${{ format('{0}{0}', needs.a.outputs.x) }}", ctx); err != nil || len(out) != 2<<20 {
		t.Errorf("2 MiB: %d bytes, %v", len(out), err)
	}
}
