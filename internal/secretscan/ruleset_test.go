package secretscan

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func collect(each func(string, []byte, int, func(Finding) bool) bool, content string) (out []Finding) {
	each("f", []byte(content), maxBlob, func(f Finding) bool {
		out = append(out, f)
		return true
	})
	return out
}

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

func TestEach_HasNoLimit(t *testing.T) {
	var b strings.Builder
	for i := range 60 {
		b.WriteString("AKIA" + "IOSFODNN7EXAAA" + string(rune('A'+i/26)) + string(rune('A'+i%26)) + "\n")
	}
	if n := len(collect(Default().Each, b.String())); n != 60 {
		t.Errorf("got %d findings, want 60", n)
	}
}

func TestScan_LongLineOfKeysStopsAtTheLimit(t *testing.T) {
	var b strings.Builder
	for i := 0; b.Len() < maxBlob-200; i++ {
		fmt.Fprintf(&b, "-----BEGIN PRIVATE KEY----- %s%06d ", strings.Repeat("MIIEvQIBADANBg ", 3), i)
	}
	var n int
	allocated := testing.Benchmark(func(b2 *testing.B) {
		for range b2.N {
			n = len(Default().Scan("f", []byte(b.String()), maxBlob))
		}
	}).AllocedBytesPerOp()
	if n != maxFindings {
		t.Errorf("got %d findings, want %d", n, maxFindings)
	}
	// Copying the value of every header would take about 200 MiB; the race detector alone adds some to the 16 of one scan.
	if allocated > 64<<20 {
		t.Errorf("allocated %d MiB, want at most 64", allocated>>20)
	}
}

func TestScan_StrictestModeWinsOnALine(t *testing.T) {
	rs := newRuleset(t, map[string]Setting{"aws_access_key_id": {Mode: Alert}, CustomType(1): {Mode: Block}},
		[]CustomRule{{ID: 1, Name: "any key", Expression: `AKIA[A-Z0-9]+`}})
	if got := scanModes(t, rs, "a.go", awsKey); got != "custom:1=block" {
		t.Errorf("got %q", got)
	}
}

func TestScan_DecoysDoNotHideABlockingRule(t *testing.T) {
	var b strings.Builder
	for i := range 120 {
		fmt.Fprintf(&b, "token = \"q8Zr2LxV7nTb4WmK9c%03d\"\nczp_%064x\n", i, i)
	}
	b.WriteString(awsKey)
	counts := map[string]int{}
	for _, f := range Default().Scan("f", []byte(b.String()), maxBlob) {
		counts[f.Type]++
	}
	if counts["aws_access_key_id"] != 1 || counts["generic_api_key"] != maxFindings || counts[CloudzillaToken] != maxFindings {
		t.Errorf("got %v", counts)
	}
}

func TestCustomRule_ManyMatchesOnALine(t *testing.T) {
	rs := newRuleset(t, nil, []CustomRule{{ID: 1, Name: "Acme", Expression: `acme_(\w*)`}})
	decoys := strings.Repeat("acme_x ", 200) + "acme_12345678"
	var values []string
	keep := func(f Finding) bool { values = append(values, f.Value); return true }
	if !rs.Each("f", []byte(decoys), maxBlob, keep) || len(values) != 1 {
		t.Errorf("short line: values = %q, want the last match", values)
	}
	long := decoys + strings.Repeat(" ", maxBlob-len(decoys))
	if rs.Each("f", []byte(long), maxBlob, keep) {
		t.Error("a line past the work limit is reported as complete")
	}
}
