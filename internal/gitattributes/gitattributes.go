// Package gitattributes reads the attributes of .gitattributes files that change how Cloudzilla shows a file. go-git's
// own package panics on ordinary lines such as "dist/ linguist-generated", so it can't read what people push.
package gitattributes

import (
	"strings"
)

const (
	FileName = ".gitattributes"

	// MaxFileBytes is for the caller to check before it reads a file.
	MaxFileBytes = 512 << 10
	// As in Git, which ignores longer lines.
	maxLineBytes = 2048
	maxRules     = 10_000
	maxAssigns   = 50_000
)

type Attributes struct {
	// DiffOff is "-diff" alone: "diff=<driver>" asks for a diff made in another way.
	DiffOff   bool
	Generated bool
	// Vendored is nil when no line says either way.
	Vendored *bool
	Language string
}

type state uint8

const (
	unspecified state = iota
	set
	unset
	valued
)

type assignment struct {
	name  string
	state state
	value string
}

const (
	diff      = "diff"
	generated = "linguist-generated"
	vendored  = "linguist-vendored"
	language  = "linguist-language"
)

func wanted(name string) bool {
	return name == diff || name == generated || name == vendored || name == language
}

type rule struct {
	pattern pattern
	assigns []assignment
}

// Set holds the files of one commit.
type Set struct {
	// By folder, "" for the root.
	files  map[string][]rule
	macros map[string][]assignment
	rules  int
	// assigns counts those kept, in rules and in macros.
	assigns int
	steps   int
}

// New takes the most work that parsing and matching may do together. A step is about a byte looked at.
func New(steps int) *Set {
	return &Set{files: map[string][]rule{}, macros: map[string][]assignment{"binary": {{name: diff, state: unset}}}, steps: steps}
}

// Add takes the file of a folder. The root's comes first, because only it can define macros.
func (s *Set) Add(dir, src string) {
	if s.steps -= len(src); s.Spent() {
		return
	}
	var lines []line
	for text := range strings.Lines(strings.TrimPrefix(src, "\ufeff")) {
		// Cloned, or one short rule would keep its whole file in memory.
		l, ok := parseLine(strings.Clone(text))
		if !ok {
			continue
		}
		if l.macro == "" {
			lines = append(lines, l)
			continue
		}
		if dir == "" && s.hasRoom(len(l.assigns)) {
			s.macros[l.macro] = l.assigns
		}
	}
	var rules []rule
	for _, l := range lines {
		kept := s.relevant(l.assigns)
		if len(kept) == 0 {
			continue
		}
		if !s.hasRoom(len(kept)) {
			break
		}
		rules = append(rules, rule{compile(l.pattern, &s.steps), kept})
	}
	if len(rules) > 0 {
		s.files[dir] = rules
	}
}

func (s *Set) hasRoom(assigns int) bool {
	s.rules++
	s.assigns += assigns
	if s.rules > maxRules || s.assigns > maxAssigns {
		// Else the rules kept would depend on the order in which the files are added.
		s.steps = -1
	}
	return !s.Spent()
}

func (s *Set) relevant(assigns []assignment) []assignment {
	var kept []assignment
	for _, a := range assigns {
		if _, macro := s.macros[a.name]; macro || wanted(a.name) {
			kept = append(kept, a)
		}
	}
	return kept
}

func (s *Set) Spent() bool { return s.steps < 0 }

// Charge is for the caller's own work, such as reading the files.
func (s *Set) Charge(steps int) { s.steps -= steps }

// LookupSteps is the cost of finding a folder by its path, which has to be hashed.
func LookupSteps(dir string) int { return 1 + len(dir)/16 }

// Of answers for a file, and false once the set has used up its steps. The caller then has to drop the earlier answers
// too, or which files they cover would depend on the order it asked in.
func (s *Set) Of(path string) (Attributes, bool) {
	if s.Spent() {
		return Attributes{}, false
	}
	if len(s.files) == 0 {
		return Attributes{}, true
	}
	s.steps -= len(path)
	base := path[strings.LastIndexByte(path, '/')+1:]
	var found map[string]assignment
	for dir, more := parent(path); ; dir, more = parent(dir) {
		s.steps -= LookupSteps(dir)
		rules := s.files[dir]
		below := path
		if dir != "" {
			below = path[len(dir)+1:]
		}
		for i := len(rules) - 1; i >= 0; i-- {
			if !rules[i].pattern.matches(below, base, &s.steps) {
				continue
			}
			if found == nil {
				found = map[string]assignment{}
			}
			s.take(found, rules[i].assigns)
		}
		if s.Spent() {
			return Attributes{}, false
		}
		if !more {
			break
		}
	}
	return answer(found), true
}

// take keeps what is found already, since the search goes from the line that counts most to the one that counts least.
func (s *Set) take(found map[string]assignment, assigns []assignment) {
	for i := len(assigns) - 1; i >= 0; i-- {
		a := assigns[i]
		s.steps--
		if _, known := found[a.name]; known {
			continue
		}
		body, macro := s.macros[a.name]
		if !macro && !wanted(a.name) {
			continue
		}
		found[a.name] = a
		if macro && a.state == set {
			s.take(found, body)
		}
	}
}

func answer(found map[string]assignment) Attributes {
	out := Attributes{DiffOff: found[diff].state == unset}
	if on := boolean(found[generated]); on != nil {
		out.Generated = *on
	}
	out.Vendored = boolean(found[vendored])
	if l := found[language]; l.state == valued {
		out.Language = l.value
	}
	return out
}

// boolean takes "=false" for unset, as Linguist does.
func boolean(a assignment) *bool {
	if a.state == unspecified {
		return nil
	}
	on := a.state == set || a.state == valued && a.value != "false"
	return &on
}

// parent returns false for a path at the root, whose folder is "".
func parent(path string) (string, bool) {
	i := strings.LastIndexByte(path, '/')
	if i < 0 {
		return "", false
	}
	return path[:i], true
}

const blank = " \t\r\n"

type line struct {
	pattern, macro string
	assigns        []assignment
}

func parseLine(text string) (line, bool) {
	text = strings.Trim(text, blank)
	if text == "" || text[0] == '#' || len(text) >= maxLineBytes {
		return line{}, false
	}
	name, rest, quoted := unquote(text)
	if !quoted {
		end := strings.IndexAny(text, blank)
		if end < 0 {
			return line{}, false
		}
		name, rest = text[:end], text[end:]
	}
	l := line{pattern: name}
	if macro, ok := strings.CutPrefix(name, "[attr]"); ok {
		if macro = strings.TrimLeft(macro, blank); !validName(macro) {
			return line{}, false
		}
		l.macro = macro
	} else if strings.HasPrefix(name, "!") {
		return line{}, false
	}
	for _, field := range strings.Fields(rest) {
		a, ok := parseAssignment(field)
		if !ok {
			return line{}, false
		}
		l.assigns = append(l.assigns, a)
	}
	return l, true
}

func parseAssignment(field string) (assignment, bool) {
	name, value, hasValue := strings.Cut(field, "=")
	a := assignment{name: name, state: set}
	switch {
	case name != "" && name[0] == '-':
		a.name, a.state = name[1:], unset
	case name != "" && name[0] == '!':
		a.name, a.state = name[1:], unspecified
	case hasValue:
		a.state, a.value = valued, value
	}
	return a, validName(a.name)
}

func validName(name string) bool {
	if name == "" || name[0] == '-' {
		return false
	}
	for i := range len(name) {
		c := name[i]
		if c != '-' && c != '.' && c != '_' && (c < '0' || c > '9') && (c|0x20 < 'a' || c|0x20 > 'z') {
			return false
		}
	}
	return true
}

// unquote reads a C-style quoted name, which Git writes for one with spaces or other bytes.
func unquote(text string) (name, rest string, ok bool) {
	if text[0] != '"' {
		return "", "", false
	}
	var out strings.Builder
	for i := 1; i < len(text); i++ {
		switch c := text[i]; c {
		case '"':
			return out.String(), text[i+1:], true
		case '\\':
			if i++; i == len(text) {
				return "", "", false
			}
			if at := strings.IndexByte(`abfnrtv\"`, text[i]); at >= 0 {
				out.WriteByte("\a\b\f\n\r\t\v\\\""[at])
				continue
			}
			if i+2 >= len(text) || text[i] < '0' || text[i] > '3' || !octal(text[i+1]) || !octal(text[i+2]) {
				return "", "", false
			}
			out.WriteByte((text[i]-'0')<<6 | (text[i+1]-'0')<<3 | (text[i+2] - '0'))
			i += 2
		default:
			out.WriteByte(c)
		}
	}
	return "", "", false
}

func octal(c byte) bool { return '0' <= c && c <= '7' }
