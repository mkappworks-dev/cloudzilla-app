package workflow

import "strings"

// PathMatcher matches slash-separated paths as the path filters of `on:` do.
func PathMatcher(patterns []string) func(path string) bool {
	globs := make([]string, len(patterns))
	for i, p := range patterns {
		glob, neg := strings.CutPrefix(p, "!")
		globs[i] = strings.TrimPrefix(glob, "./")
		if neg {
			globs[i] = "!" + globs[i]
		}
	}
	return compilePatterns(globs, true).match
}
