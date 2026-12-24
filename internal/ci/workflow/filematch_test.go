package workflow

import "testing"

func TestPathMatcher(t *testing.T) {
	for _, tt := range []struct {
		patterns []string
		path     string
		want     bool
	}{
		{[]string{"go.sum"}, "go.sum", true},
		{[]string{"./go.sum"}, "go.sum", true},
		{[]string{"go.sum"}, "sub/go.sum", false},
		{[]string{"go.sum"}, "goxsum", false},
		{[]string{"**/go.sum"}, "go.sum", true},
		{[]string{"**/go.sum"}, "a/b/go.sum", true},
		{[]string{"**/go.sum"}, "a/xgo.sum", false},
		{[]string{"a/**/b.txt"}, "a/b.txt", true},
		{[]string{"a/**/b.txt"}, "a/x/y/b.txt", true},
		{[]string{"a**/b.txt"}, "ab.txt", false},
		{[]string{"*.lock"}, "sub/x.lock", false},
		{[]string{"**"}, "a/b", true},
		{[]string{"**/*.txt", "!vendor/**"}, "vendor/a.txt", false},
		{[]string{"!vendor/**", "**/*.txt"}, "vendor/a.txt", true},
		{[]string{"[bad"}, "x", false},
		{[]string{"**/+"}, "a", false},
		{[]string{"**/??"}, "a", false},
		{[]string{"a/**/+"}, "a/b", false},
		{[]string{"**/+", "go.sum"}, "go.sum", true},
		{nil, "x", false},
	} {
		if got := PathMatcher(tt.patterns)(tt.path); got != tt.want {
			t.Errorf("%q on %s = %v, want %v", tt.patterns, tt.path, got, tt.want)
		}
	}
}

func FuzzPathMatcher(f *testing.F) {
	for _, p := range []string{"**/+", "a/**/??", "!**/*+", "./**", "***/", "\\"} {
		f.Add(p, "a/b")
	}
	f.Fuzz(func(_ *testing.T, pattern, path string) { PathMatcher([]string{pattern})(path) })
}
