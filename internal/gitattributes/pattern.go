package gitattributes

import (
	"slices"
	"strings"
)

// pattern works on whole path segments, so that its cost grows with the lengths and not with the number of stars.
type pattern struct {
	never bool
	// basename is a pattern without a slash, which matches at any depth.
	basename bool
	segments []segment
}

type segment struct {
	text string
	// any stands for "**", any number of folders.
	any     bool
	literal bool
	// suffix is what follows a single leading star, as in "*.pb.go".
	suffix string
}

func compile(text string, steps *int) pattern {
	if text == "" || strings.HasSuffix(text, "/") {
		// It names folders only, and attributes belong to files.
		return pattern{never: true}
	}
	p := pattern{basename: !strings.Contains(text, "/")}
	for part := range slices.Values(split(strings.TrimPrefix(text, "/"), steps)) {
		s := segment{text: part, any: !p.basename && len(part) > 1 && strings.Trim(part, "*") == ""}
		s.literal = !strings.ContainsAny(part, `*?[\`)
		if rest, ok := strings.CutPrefix(part, "*"); ok && rest != "" && !strings.ContainsAny(rest, `*?[\`) {
			s.suffix = rest
		}
		p.segments = append(p.segments, s)
	}
	return p
}

// split leaves a slash inside brackets alone. An escaped slash is a slash.
func split(text string, steps *int) []string {
	var parts []string
	var part strings.Builder
	for i := 0; i < len(text); {
		width := 1
		switch c := text[i]; {
		case c == '/':
			parts = append(parts, part.String())
			part.Reset()
			i++
			continue
		case c == '\\' && i+1 < len(text):
			if text[i+1] == '/' {
				i++
				continue
			}
			width = 2
		case c == '[':
			n, _ := matchClass(text[i:], 0)
			if n == 0 {
				*steps -= len(text) - i
			} else {
				width = n
			}
		}
		part.WriteString(text[i : i+width])
		i += width
	}
	return append(parts, part.String())
}

func (p pattern) matches(path, base string, steps *int) bool {
	*steps--
	if p.never {
		return false
	}
	if p.basename {
		return p.segments[0].matches(base, steps)
	}
	if first := p.segments[0]; first.literal {
		// Most paths fail here, before they are split.
		if rest, ok := strings.CutPrefix(path, first.text); !ok || rest != "" && rest[0] != '/' {
			return false
		}
	}
	*steps -= len(path)
	return matchSegments(p.segments, strings.Split(path, "/"), steps)
}

func matchSegments(pattern []segment, path []string, steps *int) bool {
	p, at := 0, 0
	// Where to go on from when the last "**" has to take one more folder.
	retryP, retryAt := -1, 0
	for at < len(path) || p < len(pattern) {
		if *steps--; *steps < 0 {
			return false
		}
		if p < len(pattern) && pattern[p].any {
			if p == len(pattern)-1 {
				return at < len(path)
			}
			p++
			retryP, retryAt = p, at
			continue
		}
		if p < len(pattern) && at < len(path) && pattern[p].matches(path[at], steps) {
			p++
			at++
			continue
		}
		if retryP < 0 || retryAt >= len(path) {
			return false
		}
		retryAt++
		p, at = retryP, retryAt
	}
	return true
}

func (s segment) matches(name string, steps *int) bool {
	switch {
	case s.literal:
		*steps--
		return s.text == name
	case s.suffix != "":
		*steps--
		return strings.HasSuffix(name, s.suffix)
	}
	return glob(s.text, name, steps)
}

func glob(pattern, name string, steps *int) bool {
	p, n := 0, 0
	retryP, retryN := -1, 0
	for n < len(name) || p < len(pattern) {
		if *steps--; *steps < 0 {
			return false
		}
		if p < len(pattern) && pattern[p] == '*' {
			p++
			retryP, retryN = p, n
			continue
		}
		if p < len(pattern) && n < len(name) {
			width, ok := matchOne(pattern[p:], name[n])
			if width == 0 {
				*steps -= len(pattern)
				return false
			}
			*steps -= width
			if ok {
				p += width
				n++
				continue
			}
		}
		if retryP < 0 || retryN >= len(name) {
			return false
		}
		retryN++
		p, n = retryP, retryN
	}
	return true
}

// matchOne returns how much of the pattern stands for one byte, 0 when it is malformed.
func matchOne(pattern string, c byte) (width int, ok bool) {
	switch pattern[0] {
	case '?':
		return 1, true
	case '\\':
		if len(pattern) == 1 {
			return 0, false
		}
		return 2, pattern[1] == c
	case '[':
		return matchClass(pattern, c)
	}
	return 1, pattern[0] == c
}

// longestClass is the length of "xdigit:]".
const longestClass = 8

func matchClass(pattern string, c byte) (width int, ok bool) {
	i := 1
	negated := i < len(pattern) && (pattern[i] == '!' || pattern[i] == '^')
	if negated {
		i++
	}
	// A "]" that comes first stands for itself.
	for first := true; ; first = false {
		if i >= len(pattern) {
			return 0, false
		}
		if pattern[i] == ']' && !first {
			return i + 1, ok != negated
		}
		if strings.HasPrefix(pattern[i:], "[:") {
			name, _, closed := strings.Cut(pattern[i+2:min(len(pattern), i+2+longestClass)], ":]")
			if closed && !strings.Contains(name, "]") {
				in, known := posixClass(name, c)
				if !known {
					return 0, false
				}
				ok = ok || in
				i += len("[:") + len(name) + len(":]")
				continue
			}
		}
		low, next := classByte(pattern, i)
		if next == 0 {
			return 0, false
		}
		i = next
		high := low
		if i+1 < len(pattern) && pattern[i] == '-' && pattern[i+1] != ']' {
			if high, i = classByte(pattern, i+1); i == 0 {
				return 0, false
			}
		}
		ok = ok || low <= c && c <= high
	}
}

// classByte returns 0 as the next index when the pattern ends in an escape.
func classByte(pattern string, i int) (c byte, next int) {
	if pattern[i] == '\\' {
		if i++; i == len(pattern) {
			return 0, 0
		}
	}
	return pattern[i], i + 1
}

func posixClass(name string, c byte) (in, known bool) {
	lower, upper, digit := 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9'
	graph := '!' <= c && c <= '~'
	switch name {
	case "alnum":
		return lower || upper || digit, true
	case "alpha":
		return lower || upper, true
	case "blank":
		return c == ' ' || c == '\t', true
	case "cntrl":
		return c < ' ' || c == 0x7f, true
	case "digit":
		return digit, true
	case "graph":
		return graph, true
	case "lower":
		return lower, true
	case "print":
		return graph || c == ' ', true
	case "punct":
		return graph && !lower && !upper && !digit, true
	case "space":
		return c == ' ' || '\t' <= c && c <= '\r', true
	case "upper":
		return upper, true
	case "xdigit":
		return digit || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F', true
	}
	return false, false
}
