package secretscan

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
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

// HasPaths reports whether a finding's mode can depend on the directory it is in.
func (rs *Ruleset) HasPaths() bool { return len(rs.paths) > 0 }

// Scan returns at most 50 findings, one per value on a line.
func (rs *Ruleset) Scan(path string, content []byte, maxBytes int) []Finding {
	var out []Finding
	rs.each(path, content, maxBytes, false, func(f Finding) bool {
		if !slices.ContainsFunc(out, func(o Finding) bool { return o.Line == f.Line && o.Value == f.Value }) {
			out = append(out, f)
		}
		return len(out) < maxFindings
	})
	return out
}

// Each has no limit on findings, so a value it never yields is not a finding. It yields one at a time because the values
// of one blob can add up to hundreds of megabytes.
func (rs *Ruleset) Each(path string, content []byte, maxBytes int, yield func(Finding) bool) {
	rs.each(path, content, maxBytes, false, yield)
}

// EachUnfiltered ignores modes and paths and keeps the matches Scan rejects as placeholders or code. An alert stores only
// its value's hash, so this is how the value is found again to be masked.
func (rs *Ruleset) EachUnfiltered(path string, content []byte, maxBytes int, yield func(Finding) bool) {
	rs.each(path, content, maxBytes, true, yield)
}

func (rs *Ruleset) each(path string, content []byte, maxBytes int, unfiltered bool, yield func(Finding) bool) {
	if len(content) > maxBytes || bytes.IndexByte(content[:min(len(content), binarySniffBytes)], 0) >= 0 {
		return
	}
	rules := rs.active(path, unfiltered)
	for off, line := 0, 1; ; line++ {
		end := len(content)
		if nl := bytes.IndexByte(content[off:], '\n'); nl >= 0 {
			end = off + nl
		}
		for i := range rules {
			if !rules[i].each(path, content, off, end, line, unfiltered, yield) {
				return
			}
		}
		if end == len(content) {
			return
		}
		off = end + 1
	}
}

// active is the rules that apply to path, each with its mode there. The strictest come first, so the first finding of a
// value on a line has its strictest mode.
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
	slices.SortStableFunc(out, func(a, b boundRule) int { return cmp.Compare(b.setting.Mode, a.setting.Mode) })
	return out
}

func (r *boundRule) each(path string, content []byte, off, end, lineNumber int, unfiltered bool, yield func(Finding) bool) bool {
	line := content[off:end]
	limit := -1
	if r.custom {
		// Each match may read the rest of the line, so a long line could otherwise cost its length squared.
		limit = maxCustomOnLine
	}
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
		if !yield(Finding{Type: r.Type, Line: lineNumber, Value: value, Mode: r.setting.Mode, Name: r.name}) {
			return false
		}
	}
	return true
}
