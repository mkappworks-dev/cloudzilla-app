package workflow

import (
	"regexp"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/glob"
)

// Pattern bytes times path bytes, about four seconds of matching: without it one pushed file could hold a CPU for hours.
const maxPathFilterWork = 1_000_000_000

type Event struct {
	Name string
	// The full ref for a push (refs/heads/x or refs/tags/x); unused otherwise.
	Ref    string
	Action string
	// Path filters match when there are none or PathsTruncated is set, so an unknown diff never skips a Run.
	ChangedPaths   []string
	PathsTruncated bool
}

func (t Triggers) Matches(e Event) bool {
	switch e.Name {
	case "push":
		return t.Push != nil && t.Push.matches(e.Ref) && (!t.HasPathFilter(e) || t.Push.matchesPaths(e))
	case "pull_request":
		if t.PullRequest == nil {
			return false
		}
		for _, ty := range t.PullRequest.Types {
			if ty == e.Action {
				return t.PullRequest.matchesPaths(e)
			}
		}
	case "merge_group":
		return t.MergeGroup
	case "workflow_dispatch":
		return t.Dispatch
	case "schedule":
		return len(t.Schedule) > 0
	}
	return false
}

// Path filters never apply to a tag.
func (t Triggers) HasPathFilter(e Event) bool {
	switch e.Name {
	case "push":
		return t.Push != nil && t.Push.set() && !strings.HasPrefix(e.Ref, "refs/tags/")
	case "pull_request":
		return t.PullRequest != nil && t.PullRequest.set()
	}
	return false
}

func (f PathFilter) set() bool { return len(f.Paths) > 0 || len(f.PathsIgnore) > 0 }

func (f PathFilter) matchesPaths(e Event) bool {
	if !f.set() || len(e.ChangedPaths) == 0 || e.PathsTruncated {
		return true
	}
	patterns, ignore := f.Paths, false
	if len(f.PathsIgnore) > 0 {
		patterns, ignore = f.PathsIgnore, true
	}
	if totalLen(patterns)*totalLen(e.ChangedPaths) > maxPathFilterWork {
		return true
	}
	list := compilePatterns(patterns, true)
	for _, p := range e.ChangedPaths {
		if list.match(p) != ignore {
			return true
		}
	}
	return false
}

func totalLen(ss []string) int {
	n := 0
	for _, s := range ss {
		n += len(s)
	}
	return n
}

func (p *PushTrigger) matches(ref string) bool {
	switch {
	case strings.HasPrefix(ref, "refs/heads/"):
		if len(p.Branches) == 0 {
			return len(p.Tags) == 0
		}
		return matchPatterns(p.Branches, strings.TrimPrefix(ref, "refs/heads/"))
	case strings.HasPrefix(ref, "refs/tags/"):
		if len(p.Tags) == 0 {
			return len(p.Branches) == 0
		}
		return matchPatterns(p.Tags, strings.TrimPrefix(ref, "refs/tags/"))
	}
	return false
}

// MatchRefPatterns matches a branch or tag name, without refs/heads/ or refs/tags/, as on.push.branches does.
func MatchRefPatterns(patterns []string, name string) bool { return matchPatterns(patterns, name) }

// ValidRefPattern is false for a pattern that no branch or tag name can match.
func ValidRefPattern(p string) bool {
	name := strings.TrimPrefix(p, "!")
	_, err := glob.Compile(name, false)
	return err == nil && name != "" && !strings.ContainsAny(name, "[]\\ ~^:\t\r\n")
}

func matchPatterns(patterns []string, name string) bool {
	return compilePatterns(patterns, false).match(name)
}

type pattern struct {
	re  *regexp.Regexp
	neg bool
}

type patternList []pattern

func compilePatterns(patterns []string, filePaths bool) patternList {
	out := make(patternList, len(patterns))
	for i, p := range patterns {
		name, neg := strings.CutPrefix(p, "!")
		out[i] = pattern{globRegexp(name, filePaths), neg}
	}
	return out
}

func (l patternList) match(name string) bool {
	matched := false
	for _, p := range l {
		if matched == p.neg && p.re.MatchString(name) {
			matched = !p.neg
		}
	}
	return matched
}

func globRegexp(pattern string, filePath bool) *regexp.Regexp {
	re, err := glob.Compile(pattern, filePath)
	if err != nil {
		return regexp.MustCompile(`^\b$`)
	}
	return re
}
