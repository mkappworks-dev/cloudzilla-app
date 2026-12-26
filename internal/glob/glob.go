// Package glob compiles the path and ref patterns shared by Workflow filters and secret scanning.
package glob

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Compile follows GitHub's filter patterns: * stops at /, ** does not, ? and + apply to the preceding character. In a file path
// **/ also matches no directory at all, so **/*.md covers README.md; branch patterns never did that here.
func Compile(glob string, filePath bool) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("(?s)^")
	atSegment := true
	for i := 0; i < len(glob); {
		c, size := utf8.DecodeRuneInString(glob[i:])
		rest := glob[i:]
		switch {
		case filePath && atSegment && strings.HasPrefix(rest, "**/"):
			b.WriteString("(.*/)?")
			i += len("**/")
			continue
		case strings.HasPrefix(rest, "**"):
			b.WriteString(".*")
			size = len("**")
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?' || c == '+':
			b.WriteRune(c)
		default:
			b.WriteString(regexp.QuoteMeta(rest[:size]))
		}
		atSegment = c == '/'
		i += size
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// PathProblem completes the sentence "<pattern> …" for a pattern that cannot match a file in a repository.
func PathProblem(p string) string {
	if _, err := Compile(p, true); err != nil {
		return "is not a valid pattern"
	}
	if strings.ContainsAny(p, `[]\`) {
		return `uses [, ] or \, which are not supported (use * instead)`
	}
	if slices.ContainsFunc(strings.Split(p, "/"), func(seg string) bool { return seg == "" || seg == "." || seg == ".." }) {
		return "never matches: write it from the repository root, with no leading or trailing / (use dir/** for a directory)"
	}
	return ""
}
