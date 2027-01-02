package workflow

import (
	"slices"
	"strings"
	"testing"
)

func triggersFor(t *testing.T, on string) Triggers {
	t.Helper()
	return mustParse(t, on+"jobs:\n  a:\n    runs-on: x\n    steps:\n      - run: y\n").On
}

func TestPushBranchAndTagMatching(t *testing.T) {
	tests := []struct {
		name, on string
		ref      string
		want     bool
	}{
		{"no filters match a branch", "on: push\n", "refs/heads/anything", true},
		{"no filters match a tag", "on: push\n", "refs/tags/v1", true},
		{"literal branch", "on:\n  push:\n    branches: [main]\n", "refs/heads/main", true},
		{"literal branch miss", "on:\n  push:\n    branches: [main]\n", "refs/heads/dev", false},
		{"branches only ignores tags", "on:\n  push:\n    branches: [main]\n", "refs/tags/main", false},
		{"tags only ignores branches", "on:\n  push:\n    tags: ['v*']\n", "refs/heads/v1", false},
		{"tag glob", "on:\n  push:\n    tags: ['v*']\n", "refs/tags/v1.2", true},
		{"star stops at slash", "on:\n  push:\n    branches: ['feat/*']\n", "refs/heads/feat/a", true},
		{"star does not cross slash", "on:\n  push:\n    branches: ['feat/*']\n", "refs/heads/feat/a/b", false},
		{"double star crosses slash", "on:\n  push:\n    branches: ['feat/**']\n", "refs/heads/feat/a/b", true},
		{"double star matches whole name", "on:\n  push:\n    branches: ['**']\n", "refs/heads/a/b/c", true},
		{"single star alone skips slash refs", "on:\n  push:\n    branches: ['*']\n", "refs/heads/release/1", false},
		{"ref with a slash literal", "on:\n  push:\n    branches: ['release/1.x']\n", "refs/heads/release/1.x", true},
		{"dot is literal", "on:\n  push:\n    branches: ['v1.x']\n", "refs/heads/v1ax", false},
		{"negation excludes", "on:\n  push:\n    branches: ['release/**', '!release/old/**']\n", "refs/heads/release/old/1", false},
		{"negation keeps others", "on:\n  push:\n    branches: ['release/**', '!release/old/**']\n", "refs/heads/release/2", true},
		{"later positive re-includes", "on:\n  push:\n    branches: ['a/**', '!a/b', 'a/b']\n", "refs/heads/a/b", true},
		{"branches and tags either", "on:\n  push:\n    branches: [main]\n    tags: ['v*']\n", "refs/tags/v2", true},
		{"plus quantifier", "on:\n  push:\n    branches: ['v1+']\n", "refs/heads/v111", true},
		{"unrelated ref", "on: push\n", "refs/pull/1/head", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := triggersFor(t, tt.on).Matches(Event{Name: "push", Ref: tt.ref}); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestOnlyNegativePatternsRejected(t *testing.T) {
	e := firstError(t, "on:\n  push:\n    branches: ['!main']\njobs: {}\n")
	if e.Line != 3 {
		t.Errorf("got %v", e)
	}
}

func TestPullRequestAndDispatchMatching(t *testing.T) {
	pr := triggersFor(t, "on: pull_request\n")
	for action, want := range map[string]bool{"opened": true, "reopened": true, "synchronize": true, "closed": false} {
		if got := pr.Matches(Event{Name: "pull_request", Action: action}); got != want {
			t.Errorf("%s: got %v", action, got)
		}
	}
	narrow := triggersFor(t, "on:\n  pull_request:\n    types: [opened]\n")
	if narrow.Matches(Event{Name: "pull_request", Action: "synchronize"}) || !narrow.Matches(Event{Name: "pull_request", Action: "opened"}) {
		t.Error("types filter")
	}
	if pr.Matches(Event{Name: "push", Ref: "refs/heads/x"}) {
		t.Error("a pull_request-only workflow ignores pushes")
	}
	if pr.Matches(Event{Name: "workflow_dispatch"}) {
		t.Error("dispatch must be declared")
	}
	d := triggersFor(t, "on:\n  workflow_dispatch:\n")
	if !d.Matches(Event{Name: "workflow_dispatch", Ref: "refs/heads/any"}) {
		t.Error("dispatch matches")
	}
}

func TestMergeGroupMatching(t *testing.T) {
	queued := Event{Name: "merge_group", Ref: "refs/queue/7", Action: "checks_requested"}
	for _, on := range []string{"on: merge_group\n", "on: [push, merge_group]\n", "on:\n  merge_group:\n", "on:\n  merge_group:\n    types: [checks_requested]\n"} {
		if w := triggersFor(t, on); !w.Matches(queued) || w.HasPathFilter(queued) {
			t.Errorf("%q: %+v", on, w)
		}
	}
	if w := triggersFor(t, "on: [push, pull_request]\n"); w.Matches(queued) {
		t.Error("the event must be declared")
	}
}

func TestPathFilters(t *testing.T) {
	tests := []struct {
		name, filter string
		changed      []string
		truncated    bool
		want         bool
	}{
		{"one file matches", "paths: ['api/**']", []string{"docs/a.md", "api/x/y.go"}, false, true},
		{"no file matches", "paths: ['api/**']", []string{"docs/a.md"}, false, false},
		{"negated file does not count", "paths: ['api/**', '!api/docs/**']", []string{"api/docs/a.md"}, false, false},
		{"another file beside a negated one", "paths: ['api/**', '!api/docs/**']", []string{"api/docs/a.md", "api/a.go"}, false, true},
		{"star stops at a slash", "paths: ['*.go']", []string{"api/a.go"}, false, false},
		{"leading double star covers the root", "paths: ['**/*.md']", []string{"README.md"}, false, true},
		{"leading double star covers a subdirectory", "paths: ['**/*.md']", []string{"a/b/c.md"}, false, true},
		{"inner double star covers no directory", "paths: ['a/**/b.go']", []string{"a/b.go"}, false, true},
		{"double star keeps the directory boundary", "paths: ['**/b.go']", []string{"xb.go"}, false, false},
		{"non-ASCII pattern", "paths: ['docs/é*.md']", []string{"docs/été.md"}, false, true},
		{"newline in a file name", "paths: ['api/**']", []string{"api/a\nb.go"}, false, true},
		{"every file ignored", "paths-ignore: ['docs/**', '*.md']", []string{"docs/a", "README.md"}, false, false},
		{"one file not ignored", "paths-ignore: ['docs/**']", []string{"docs/a", "main.go"}, false, true},
		{"negated ignore", "paths-ignore: ['docs/**', '!docs/api.md']", []string{"docs/api.md"}, false, true},
		{"nothing known to have changed", "paths: ['api/**']", nil, false, true},
		{"truncated", "paths: ['api/**']", []string{"docs/a.md"}, true, true},
	}
	events := map[string]Event{
		"push":         {Name: "push", Ref: "refs/heads/main"},
		"pull_request": {Name: "pull_request", Action: "opened"},
	}
	for _, tt := range tests {
		for name, ev := range events {
			t.Run(name+" "+tt.name, func(t *testing.T) {
				ev.ChangedPaths, ev.PathsTruncated = tt.changed, tt.truncated
				tr := triggersFor(t, "on:\n  "+name+":\n    "+tt.filter+"\n")
				if got := tr.Matches(ev); got != tt.want {
					t.Errorf("got %v, want %v", got, tt.want)
				}
				if !tr.HasPathFilter(ev) {
					t.Error("HasPathFilter is false")
				}
			})
		}
	}
}

func TestPathFiltersCombineWithRefFilters(t *testing.T) {
	tr := triggersFor(t, "on:\n  push:\n    branches: [main]\n    tags: ['v*']\n    paths: ['api/**']\n")
	docs := []string{"docs/a.md"}
	if tr.Matches(Event{Name: "push", Ref: "refs/heads/main", ChangedPaths: docs}) {
		t.Error("a matching branch with no matching path runs")
	}
	if tr.Matches(Event{Name: "push", Ref: "refs/heads/dev", ChangedPaths: []string{"api/a.go"}}) {
		t.Error("a matching path on another branch runs")
	}
	if !tr.Matches(Event{Name: "push", Ref: "refs/tags/v1", ChangedPaths: docs}) {
		t.Error("a tag must ignore path filters")
	}
}

func TestPathFilterTooExpensiveToMatchRuns(t *testing.T) {
	f := PathFilter{Paths: []string{strings.Repeat("**a", 100_000)}}
	if !f.matchesPaths(Event{ChangedPaths: slices.Repeat([]string{strings.Repeat("a/", 500) + "b"}, 3000)}) {
		t.Error("the filter was applied")
	}
}

func TestRepeatedEventInAListStillParses(t *testing.T) {
	if tr := triggersFor(t, "on: [push, push]\n"); !tr.Matches(Event{Name: "push", Ref: "refs/heads/main"}) {
		t.Error("push does not match")
	}
}
