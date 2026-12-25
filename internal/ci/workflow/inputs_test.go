package workflow

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func inputsSrc(body string) string {
	return "on:\n  workflow_dispatch:\n    inputs:\n" + body + "jobs:\n  a:\n    runs-on: x\n    steps:\n      - run: y\n"
}

func TestDispatchInputsParse(t *testing.T) {
	got := mustParse(t, inputsSrc(`      version:
        description: The version to release
        required: true
      dry-run: {type: boolean, default: true}
      target:
        type: choice
        options: [staging, production]
        default: staging
      count: {type: number, default: 3}
      bare:
`)).On.DispatchInputs
	p := func(s string) *string { return &s }
	want := []Input{
		{Name: "version", Type: "string", Description: "The version to release", Required: true},
		{Name: "dry-run", Type: "boolean", Default: p("true")},
		{Name: "target", Type: "choice", Options: []string{"staging", "production"}, Default: p("staging")},
		{Name: "count", Type: "number", Default: p("3")},
		{Name: "bare", Type: "string"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestDispatchInputErrors(t *testing.T) {
	var many strings.Builder
	for i := range 26 {
		fmt.Fprintf(&many, "      i%d:\n", i)
	}
	tests := []struct {
		name, body string
		line       int
		msg        string
	}{
		{"unknown type", "      env: {type: file}\n", 4, `input type "file" is not supported`},
		{"options on an environment", "      a:\n        type: environment\n        options: [x]\n", 6, "only a choice takes options"},
		{"environment default", "      a: {type: environment, default: a b}\n", 4, "default is not a valid environment name"},
		{"unknown key", "      a: {deprecationMessage: x}\n", 4, `unknown key "deprecationMessage"`},
		{"bad name", "      1st:\n", 4, `input name "1st" must start with a letter or _`},
		{"dotted name", "      a.b:\n", 4, `input name "a.b"`},
		{"duplicate", "      a:\n      a:\n", 5, `duplicate input "a"`},
		{"choice without options", "      a: {type: choice}\n", 4, "a choice needs options"},
		{"options on a string", "      a:\n        options: [x]\n", 5, "only a choice takes options"},
		{"default outside options", "      a:\n        type: choice\n        options: [x, y]\n        default: z\n", 7, "default must be one of: x, y"},
		{"boolean default", "      a: {type: boolean, default: maybe}\n", 4, "default must be true or false"},
		{"number default", "      a: {type: number, default: many}\n", 4, "default must be a number"},
		{"required not a boolean", "      a: {required: sometimes}\n", 4, "required must be true or false"},
		{"over the limit", many.String(), 4, "26 inputs is over the limit of 25"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := firstError(t, inputsSrc(tt.body))
			if e.Line != tt.line || !strings.Contains(e.Message, tt.msg) {
				t.Errorf("got line %d %q, want line %d %q", e.Line, e.Message, tt.line, tt.msg)
			}
		})
	}
}

func TestResolveInputs(t *testing.T) {
	declared := mustParse(t, inputsSrc(`      version: {required: true}
      note: {default: none}
      dry: {type: boolean, default: true}
      plain: {type: boolean}
      target: {type: choice, options: [staging, production]}
      count: {type: number, default: 3}
      limit: {type: number}
`)).On.DispatchInputs
	tests := []struct {
		name  string
		given map[string]string
		want  map[string]any
		errs  []string
	}{
		{"defaults", map[string]string{"version": "1"},
			map[string]any{"version": "1", "note": "none", "dry": true, "plain": false, "target": "", "count": 3.0, "limit": nil}, nil},
		{"given values win", map[string]string{"version": "1", "note": "hi", "dry": "false", "plain": "TRUE", "target": "production", "count": "1.5", "limit": "0"},
			map[string]any{"version": "1", "note": "hi", "dry": false, "plain": true, "target": "production", "count": 1.5, "limit": 0.0}, nil},
		{"an emptied field is not its default", map[string]string{"version": "1", "note": "", "count": ""},
			map[string]any{"version": "1", "note": "", "dry": true, "plain": false, "target": "", "count": nil, "limit": nil}, nil},
		{"every error at once", map[string]string{"dry": "perhaps", "target": "moon", "count": "NaN", "limit": "1e999", "note": "a\x00", "zz": "1", "aa": "2"}, nil, []string{
			"version is required", "note must not contain a NUL character", "dry must be true or false", "target must be one of: staging, production",
			"count must be a number", "limit must be a number", "aa is not an input of this workflow", "zz is not an input of this workflow"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, errs := ResolveInputs(declared, tt.given)
			var msgs []string
			for _, e := range errs {
				msgs = append(msgs, e.Message)
			}
			if !reflect.DeepEqual(msgs, tt.errs) {
				t.Errorf("errors\n got %q\nwant %q", msgs, tt.errs)
			}
			if tt.errs == nil && !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %#v\nwant %#v", got, tt.want)
			}
		})
	}
}

func TestInputsContext(t *testing.T) {
	ctx := Context{Inputs: map[string]any{"dry-run": false, "force": true, "count": 3.0, "limit": nil, "v": "1.2"}}
	for src, want := range map[string]string{
		"${{ inputs.dry-run }}": "false", "${{ inputs.force }}": "true", "${{ inputs.count }}": "3", "[${{ inputs.limit }}]": "[]",
		"v${{ inputs.v }}": "v1.2", "[${{ inputs.missing }}]": "[]",
	} {
		if got, err := Interpolate(src, ctx); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", src, got, err, want)
		}
	}
	for src, want := range map[string]bool{"inputs.dry-run": false, "inputs.force": true, "inputs.count == 3": true, "inputs.missing": false, "!inputs.dry-run": true} {
		e, err := ParseExpr(src)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := e.Bool(ctx); err != nil || got != want {
			t.Errorf("if: %s = %v, %v; want %v", src, got, err, want)
		}
	}
	if _, err := ParseExpr("github.event.inputs.v"); err == nil || !strings.Contains(err.Error(), "use inputs.<name>") {
		t.Errorf("github.event.inputs: %v", err)
	}
}

func TestResolveInputs_Environment(t *testing.T) {
	declared := mustParse(t, inputsSrc("      to: {type: environment, required: true, default: STAGING}\n")).On.DispatchInputs
	for _, tt := range []struct {
		names []string
		given map[string]string
		want  any
		err   string
	}{
		{[]string{"Production", "staging"}, nil, "staging", ""},
		{[]string{"Production", "staging"}, map[string]string{"to": "production"}, "Production", ""},
		{[]string{"Production"}, nil, nil, "to must be one of the environments: Production"},
		{nil, map[string]string{"to": "x"}, nil, "to needs an environment, and the repository has none"},
		{[]string{"Production"}, map[string]string{"to": ""}, nil, "to is required"},
	} {
		got, errs := ResolveInputs(WithEnvironments(declared, tt.names), tt.given)
		msg := ""
		if len(errs) > 0 {
			msg = errs[0].Message
		}
		if got["to"] != tt.want || msg != tt.err {
			t.Errorf("%v %v = %v %q, want %v %q", tt.names, tt.given, got["to"], msg, tt.want, tt.err)
		}
	}
}
