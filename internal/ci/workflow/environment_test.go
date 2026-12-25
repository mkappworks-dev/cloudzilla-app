package workflow

import (
	"strings"
	"testing"
)

const environmentJob = `on: push
jobs:
  build:
    runs-on: x
    outputs: {target: a}
    steps: [{run: a}]
  deploy:
    needs: build
    runs-on: x
    strategy: {matrix: {region: [eu, us]}}
    environment: NAME
    steps: [{id: s, run: a}]
`

func environmentSource(v string) string { return strings.Replace(environmentJob, "NAME", v, 1) }

func TestParse_EnvironmentForms(t *testing.T) {
	for src, want := range map[string][2]string{
		"production":                                 {"production", ""},
		"{name: production}":                         {"production", ""},
		"{name: p, url: https://example.test/x}":     {"p", "https://example.test/x"},
		"'${{ matrix.region }}'":                     {"${{ matrix.region }}", ""},
		"'${{ inputs.target }}'":                     {"${{ inputs.target }}", ""},
		"'${{ needs.build.outputs.target }}'":        {"${{ needs.build.outputs.target }}", ""},
		"'${{ needs.build.result }}'":                {"${{ needs.build.result }}", ""},
		"'${{ github.server_url }}'":                 {"${{ github.server_url }}", ""},
		"{name: p, url: '${{ steps.s.outputs.u }}'}": {"p", "${{ steps.s.outputs.u }}"},
	} {
		w, errs := Parse("w.yml", []byte(environmentSource(src)))
		if len(errs) > 0 {
			t.Errorf("%s: %v", src, errs)
			continue
		}
		j := w.Jobs[len(w.Jobs)-1]
		if j.Environment != want[0] || j.EnvironmentURL != want[1] {
			t.Errorf("%s = %q, %q", src, j.Environment, j.EnvironmentURL)
		}
		if j.ReadsNeedsOutputs || j.ReadsServerURL {
			t.Errorf("%s: the name, which the server resolves, asks for a newer runner", src)
		}
	}
}

func TestParse_EnvironmentErrorsNameTheLine(t *testing.T) {
	for src, want := range map[string]string{
		"":                                  "environment name",
		"''":                                "environment name",
		"-prod":                             "environment name",
		"a/b":                               "environment name",
		strings.Repeat("a", 101):            "environment name",
		"[a]":                               "environment must be a mapping",
		"{url: https://example.test}":       `environment requires "name"`,
		"{name: a, urls: b}":                `unknown key "urls"`,
		"'${{ env.X }}'":                    "environment name can't use env.X",
		"'${{ secrets.X }}'":                "environment name can't use secrets.X",
		"'${{ github.token }}'":             "environment name can't use github.token",
		"'${{ steps.s.outputs.u }}'":        "environment name can't use steps.s.outputs.u",
		"\"${{ hashFiles('a') }}\"":         "hashFiles()",
		"'${{ needs.build.outputs.nope }}'": `has no output "nope"`,
		"'${{ needs.other.outputs.nope }}'": "in needs",
		"{name: a, url: 'javascript:x'}":    "environment url must start with",
		"{name: a, url: '${{ steps.z.outputs.u }}'}": `no step with the id "z"`,
	} {
		e := firstError(t, environmentSource(src))
		if e.Line != 11 || !strings.Contains(e.Message, want) {
			t.Errorf("%s: line %d %q, want line 11 with %q", src, e.Line, e.Message, want)
		}
	}
}
