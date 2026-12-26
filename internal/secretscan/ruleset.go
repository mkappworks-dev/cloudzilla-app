package secretscan

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/glob"
)

const (
	MaxExpression   = 500
	MinCustomValue  = 8
	customPrefix    = "custom:"
	maxProgram      = 1000
	maxCustomOnLine = maxFindings
)

// Setting is a rule's resolved mode. No path takes a finding below Floor.
type Setting struct{ Mode, Floor Mode }

type CustomRule struct {
	ID         int64
	Name       string
	Expression string
}

type PathMode struct {
	Glob string
	Mode Mode
}

func CustomType(id int64) string { return customPrefix + strconv.FormatInt(id, 10) }

func IsCustomType(t string) bool { return strings.HasPrefix(t, customPrefix) }

// Ruleset is immutable, so scans may share one.
type Ruleset struct {
	rules []boundRule
	paths []boundPath
}

type boundRule struct {
	Rule
	custom  bool
	name    string
	setting Setting
}

type boundPath struct {
	re   *regexp.Regexp
	mode Mode
}

var defaultRules = mustRuleset()

func mustRuleset() *Ruleset {
	r, err := NewRuleset(nil, nil, nil)
	if err != nil {
		panic(err)
	}
	return r
}

// Default is the built-in rules at their default modes, with no paths.
func Default() *Ruleset { return defaultRules }

func DefaultMode(ruleType string) Mode {
	for _, r := range builtin {
		if r.Type == ruleType {
			return r.Mode
		}
	}
	return Alert
}

// NewRuleset keeps the default mode of a rule that settings leaves out. An invalid rule or glob is left out and
// reported: the ruleset is still usable without it.
func NewRuleset(settings map[string]Setting, custom []CustomRule, paths []PathMode) (*Ruleset, error) {
	var errs []error
	rs := &Ruleset{}
	bind := func(r Rule, name string) {
		s, ok := settings[r.Type]
		if !ok {
			s.Mode = r.Mode
		}
		if r.Type == CloudzillaToken {
			s = Setting{Mode: Block, Floor: Block}
		}
		rs.rules = append(rs.rules, boundRule{Rule: r, custom: IsCustomType(r.Type), name: name, setting: s})
	}
	for _, r := range builtin {
		bind(r, "")
	}
	for _, c := range custom {
		re, err := CompileCustom(c.Expression)
		if err != nil {
			errs = append(errs, fmt.Errorf("custom rule %d: %w", c.ID, err))
			continue
		}
		bind(Rule{Type: CustomType(c.ID), Mode: Alert, Re: re, Group: min(re.NumSubexp(), 1), accept: longEnough}, c.Name)
	}
	for _, p := range paths {
		re, err := glob.Compile(p.Glob, true)
		if err != nil {
			errs = append(errs, fmt.Errorf("path %q: %w", p.Glob, err))
			continue
		}
		rs.paths = append(rs.paths, boundPath{re, p.Mode})
	}
	return rs, errors.Join(errs...)
}

var (
	ErrExpressionLong    = fmt.Errorf("the pattern is longer than %d characters", MaxExpression)
	ErrExpressionEmpty   = errors.New("the pattern matches an empty string")
	ErrExpressionComplex = errors.New("the pattern is too complex; use smaller repeat counts")
)

// CompileCustom's error is written for the person who typed the expression.
func CompileCustom(expr string) (*regexp.Regexp, error) {
	if len(expr) > MaxExpression {
		return nil, ErrExpressionLong
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		var se *syntax.Error
		if errors.As(err, &se) {
			return nil, fmt.Errorf("%s: %s", se.Code, se.Expr)
		}
		return nil, err
	}
	if re.MatchString("") {
		return nil, ErrExpressionEmpty
	}
	// Matching costs the program's size times the line's length, on every line of every push.
	parsed, err := syntax.Parse(expr, syntax.Perl)
	if err != nil {
		return nil, err
	}
	prog, err := syntax.Compile(parsed.Simplify())
	if err != nil {
		return nil, err
	}
	if len(prog.Inst) > maxProgram {
		return nil, ErrExpressionComplex
	}
	return re, nil
}

func longEnough(m match) bool { return len(m.value) >= MinCustomValue }

// PathMode is the most a path lets a rule without a floor do.
func (rs *Ruleset) PathMode(path string) Mode {
	mode := Block
	for _, p := range rs.paths {
		if p.mode < mode && p.re.MatchString(path) {
			mode = p.mode
		}
	}
	return mode
}

// Scan returns at most 50 findings.
func (rs *Ruleset) Scan(path string, content []byte, maxBytes int) []Finding {
	return rs.scan(path, content, maxBytes, maxFindings, false)
}

// ScanAll has no limit on findings, so a value missing from it is not a finding.
func (rs *Ruleset) ScanAll(path string, content []byte, maxBytes int) []Finding {
	return rs.scan(path, content, maxBytes, 0, false)
}

// ScanUnfiltered ignores modes and paths, keeps the matches Scan rejects as placeholders or code, and repeats a value
// each rule finds. An alert stores only its value's hash, so this is how the value is found again to be masked.
func (rs *Ruleset) ScanUnfiltered(path string, content []byte, maxBytes int) []Finding {
	return rs.scan(path, content, maxBytes, 0, true)
}

func (rs *Ruleset) scan(path string, content []byte, maxBytes, limit int, unfiltered bool) []Finding {
	if len(content) > maxBytes || bytes.IndexByte(content[:min(len(content), binarySniffBytes)], 0) >= 0 {
		return nil
	}
	rules := rs.active(path, unfiltered)
	var out []Finding
	for off, i := 0, 1; ; i++ {
		end := len(content)
		if nl := bytes.IndexByte(content[off:], '\n'); nl >= 0 {
			end = off + nl
		}
		start := len(out)
		for _, r := range rules {
			for _, value := range r.values(path, content, off, end, unfiltered) {
				f := Finding{Type: r.Type, Line: i, Value: value, Mode: r.setting.Mode, Name: r.name}
				if unfiltered {
					out = append(out, f)
				} else {
					out = addStrongest(out, start, f)
				}
			}
		}
		if limit > 0 && len(out) >= limit {
			return out[:limit]
		}
		if end == len(content) {
			return out
		}
		off = end + 1
	}
}

// active is the rules that apply to path, each with its mode there.
func (rs *Ruleset) active(path string, unfiltered bool) []boundRule {
	if unfiltered {
		return rs.rules
	}
	most := rs.PathMode(path)
	out := make([]boundRule, 0, len(rs.rules))
	for _, r := range rs.rules {
		r.setting.Mode = max(min(r.setting.Mode, most), r.setting.Floor)
		if r.setting.Mode != Off {
			out = append(out, r)
		}
	}
	return out
}

func (r *boundRule) values(path string, content []byte, off, end int, unfiltered bool) []string {
	line := content[off:end]
	limit := -1
	if r.custom {
		// Each match may read the rest of the line, so a long line could otherwise cost its length squared.
		limit = maxCustomOnLine
	}
	var out []string
	for _, m := range r.Re.FindAllSubmatchIndex(line, limit) {
		from := m[2*r.Group]
		if from < 0 {
			continue
		}
		value := string(line[from:m[2*r.Group+1]])
		if r.spanEnd != nil {
			value = spanValue(content[off+m[0]:], r.spanEnd)
		}
		quoted := from > 0 && (line[from-1] == '"' || line[from-1] == '\'')
		if !unfiltered && r.accept != nil && !r.accept(match{path: path, value: value, quoted: quoted}) {
			continue
		}
		out = append(out, value)
	}
	return out
}

// addStrongest keeps one finding per value on a line: the first of the strictest mode.
func addStrongest(found []Finding, lineStart int, f Finding) []Finding {
	for i := lineStart; i < len(found); i++ {
		if found[i].Value == f.Value {
			if f.Mode > found[i].Mode {
				found[i] = f
			}
			return found
		}
	}
	return append(found, f)
}
