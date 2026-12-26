package secretscan

import (
	"errors"
	"strings"
	"testing"
)

func scanModes(t *testing.T, rs *Ruleset, path, content string) string {
	t.Helper()
	var out []string
	for _, f := range rs.Scan(path, []byte(content), maxBlob) {
		out = append(out, f.Type+"="+f.Mode.String())
	}
	return strings.Join(out, ",")
}

func newRuleset(t *testing.T, settings map[string]Setting, custom []CustomRule, paths ...PathMode) *Ruleset {
	t.Helper()
	rs, err := NewRuleset(settings, custom, paths)
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

func TestRuleset_ModesAndPaths(t *testing.T) {
	const aws = "aws_access_key_id"
	test, vendor := PathMode{"**/*_test.go", Alert}, PathMode{"vendor/**", Off}
	tests := []struct {
		name    string
		setting Setting
		path    string
		want    string
	}{
		{"block", Setting{Mode: Block}, "a.go", aws + "=block"},
		{"alert", Setting{Mode: Alert}, "a.go", aws + "=alert"},
		{"off", Setting{Mode: Off}, "a.go", ""},
		{"alert path lowers block", Setting{Mode: Block}, "x/a_test.go", aws + "=alert"},
		{"alert path does not raise off", Setting{Mode: Off}, "a_test.go", ""},
		{"off path", Setting{Mode: Block}, "vendor/a.go", ""},
		{"the lowest of two paths applies", Setting{Mode: Block}, "vendor/a_test.go", ""},
		{"a block floor ignores the path", Setting{Mode: Block, Floor: Block}, "vendor/a_test.go", aws + "=block"},
		{"an alert floor ignores an off path", Setting{Mode: Alert, Floor: Alert}, "vendor/a.go", aws + "=alert"},
		{"a mode above the floor falls to it", Setting{Mode: Block, Floor: Alert}, "vendor/a.go", aws + "=alert"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rs := newRuleset(t, map[string]Setting{aws: tt.setting}, nil, test, vendor)
			if got := scanModes(t, rs, tt.path, awsKey); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRuleset_CloudzillaTokenHasNoSetting(t *testing.T) {
	rs := newRuleset(t, map[string]Setting{CloudzillaToken: {Mode: Off}}, nil, PathMode{"**", Off})
	if got := scanModes(t, rs, "a.go", czpToken); got != "cloudzilla_token=block" {
		t.Errorf("got %q", got)
	}
}

func TestRuleset_StrictestRuleWinsForOneValue(t *testing.T) {
	line := `jwt_secret = "9fT3kQ8zLm2XvB7nRw4YpC1dHs6J"`
	for want, settings := range map[string]map[string]Setting{
		"jwt_secret=block":      nil,
		"generic_api_key=alert": {"jwt_secret": {Mode: Off}},
		"generic_api_key=block": {"jwt_secret": {Mode: Alert}, "generic_api_key": {Mode: Block}},
	} {
		if got := scanModes(t, newRuleset(t, settings, nil), "f", line); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestRuleset_CustomRules(t *testing.T) {
	rs := newRuleset(t, map[string]Setting{"custom:2": {Mode: Block}}, []CustomRule{
		{ID: 1, Name: "Acme key", Expression: `acme_[a-z0-9]{8}`},
		{ID: 2, Name: "Acme password", Expression: `acmepw=(\w+)`},
	})
	got := rs.Scan("f", []byte("acme_12345678\nacmepw=hunter2hunter2 acmepw=short"), maxBlob)
	if len(got) != 2 {
		t.Fatalf("got %+v, want two findings", got)
	}
	if f := got[0]; f.Type != "custom:1" || f.Label() != "Acme key" || f.Mode != Alert || f.Value != "acme_12345678" {
		t.Errorf("whole match: %+v label=%q mode=%v", f, f.Label(), f.Mode)
	}
	if f := got[1]; f.Line != 2 || f.Mode != Block || f.Value != "hunter2hunter2" {
		t.Errorf("group: %+v mode=%v", f, f.Mode)
	}
}

func TestNewRuleset_KeepsWhatIsValid(t *testing.T) {
	rs, err := NewRuleset(nil, []CustomRule{{ID: 1, Expression: "("}}, nil)
	if err == nil {
		t.Error("the broken rule is not reported")
	}
	if got := scanModes(t, rs, "f", awsKey); got != "aws_access_key_id=block" {
		t.Errorf("got %q", got)
	}
}

func TestCompileCustom_Refusals(t *testing.T) {
	for expr, want := range map[string]error{
		`a*`:                                  ErrExpressionEmpty,
		strings.Repeat("a", 501):              ErrExpressionLong,
		`([a-zé]{100}\d){9}([a-z]{100}\d){9}`: ErrExpressionComplex,
	} {
		if _, err := CompileCustom(expr); want != nil && !errors.Is(err, want) {
			t.Errorf("%.20s: %v, want %v", expr, err, want)
		}
	}
	if _, err := CompileCustom(`acme_[a-z`); err == nil || !strings.Contains(err.Error(), "missing closing ]") {
		t.Errorf("err = %v, want the reason", err)
	}
}

func TestScanAll_HasNoLimit(t *testing.T) {
	var b strings.Builder
	for i := range 60 {
		b.WriteString("AKIA" + "IOSFODNN7EXAAA" + string(rune('A'+i/26)) + string(rune('A'+i%26)) + "\n")
	}
	if n := len(Default().ScanAll("f", []byte(b.String()), maxBlob)); n != 60 {
		t.Errorf("got %d findings, want 60", n)
	}
}
