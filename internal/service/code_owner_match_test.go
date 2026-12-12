package service

import (
	"slices"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestCodeOwnerMatches(t *testing.T) {
	tests := []struct {
		pattern, file string
		want          bool
	}{
		{"*", "a/b.go", true},
		{"*.go", "a/b.go", true},
		{"*.go", "b.txt", false},
		{"/*.go", "a/b.go", false},
		{"/*.go", "b.go", true},
		{"docs/", "docs/a.md", true},
		{"docs/", "docs/x/a.md", true},
		{"docs/", "a/docs/x.md", true},
		{"/docs/", "a/docs/x.md", false},
		{"docs", "docs/a.md", true},
		{"src/**", "src/a/b.go", true},
		{"src/**", "lib/src/b.go", false},
		{"**/b.go", "x/y/b.go", true},
		{"docs/*", "docs/a.md", true},
		{"docs/*", "docs/x/a.md", false},
		{"[", "a", false},
	}
	for _, tc := range tests {
		if got := codeOwnerMatches(tc.pattern, tc.file); got != tc.want {
			t.Errorf("codeOwnerMatches(%q, %q) = %v, want %v", tc.pattern, tc.file, got, tc.want)
		}
	}
}

func TestOwnerSets_LastMatchingRuleOwnsAPath(t *testing.T) {
	rules := []model.CodeOwnerRule{
		{Pattern: "*", Owners: []string{"anyone"}},
		{Pattern: "docs/", Owners: []string{"ada", "org/docs"}},
	}
	got := ownerSets(rules, []string{"docs/a.md", "main.go", "docs/b.md"})
	want := [][]string{{"ada", "org/docs"}, {"anyone"}}
	if len(got) != 2 || !slices.Equal(got[0], want[0]) || !slices.Equal(got[1], want[1]) {
		t.Errorf("ownerSets = %v, want %v", got, want)
	}
}
