package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The marker is written as @@ so that the check doesn't count this file's samples.
func mark(s string) string { return strings.ReplaceAll(s, "@@", "DECISION") }

func TestDecisions(t *testing.T) {
	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"go":                     {"// @@: a stays.\n// Remove with b.\nfunc a() {}\n", []string{"@@: a stays. Remove with b."}},
		"adr":                    {"\t// @@ (ADR 0022): a.\n", []string{"@@ (ADR 0022): a."}},
		"after ordinary comment": {"// Doc.\n// @@: a.\n", []string{"@@: a."}},
		"two in a row":           {"// @@: a.\n// @@: b.\n", []string{"@@: a.", "@@: b."}},
		"ends at empty comment":  {"// @@: a.\n//\n// Other.\n", []string{"@@: a."}},
		"beside code":            {"x := 1 // @@: a.\n// Other.\n", []string{"@@: a."}},
		"css":                    {"/* @@: a\n * b. */\n.x { }\n", []string{"@@: a b."}},
		"css opened above":       {"/*\n * @@: a.\n */\n", []string{"@@: a."}},
		"css later in a block":   {"/* Doc.\n * @@: a.\n * b. */\n", []string{"@@: a. b."}},
		"html":                   {"<!-- @@: a\n     b. -->\n<p>c</p>", []string{"@@: a b."}},
		"sql":                    {"-- @@: a.\n-- b.\nSELECT 1;\n", []string{"@@: a. b."}},
		"yaml":                   {"  # @@: a.\n  key: 1\n", []string{"@@: a."}},
		"windows line ends":      {"// @@: a.\r\n// b.\r\n", []string{"@@: a. b."}},
		"not a marker":           {"// A @@: a.\n// @@S: b.\n// @@ c.\nconst s = \"@@: d\"\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			var want []string
			for _, w := range tc.want {
				want = append(want, mark(w))
			}
			if got := decisions(mark(tc.src)); !slices.Equal(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

func TestExplained(t *testing.T) {
	for body, want := range map[string]bool{
		"Decision removed: the lock order. Deletion takes no locks now.": true,
		"Text\r\n\r\n- Decision removed: a. b\r\nMore":                   true,
		"":                                   false,
		"Decision removed:":                  false,
		"Decision removed: the lock order":   false,
		"Decision removed: <what>. <why>":    false,
		"<!-- \nDecision removed: a. b\n-->": false,
		"No Decision removed: a. b":          false,
	} {
		if got := explained(body); got != want {
			t.Errorf("explained(%q) = %v, want %v", body, got, want)
		}
	}
}

func TestRemovedSince(t *testing.T) {
	const kept = "package a\n\n// @@: a stays.\n// Remove with b.\nfunc a() {}\n"
	for name, tc := range map[string]struct {
		files map[string]string
		want  int
	}{
		"untouched":           {map[string]string{"other.go": "package a\n"}, 0},
		"removed":             {map[string]string{"a.go": "package a\n\nfunc a() {}\n"}, 1},
		"file deleted":        {map[string]string{"a.go": ""}, 1},
		"changed":             {map[string]string{"a.go": strings.Replace(kept, "a stays", "a may go", 1)}, 1},
		"second line removed": {map[string]string{"a.go": strings.Replace(kept, "// Remove with b.\n", "", 1)}, 1},
		"code changed":        {map[string]string{"a.go": strings.Replace(kept, "func a()", "func b()", 1)}, 0},
		"rewrapped":           {map[string]string{"a.go": strings.Replace(kept, "stays.\n// Remove", "stays. Remove", 1)}, 0},
		"moved to a file":     {map[string]string{"a.go": "", "dir name/ü.templ": "\t// @@: a stays. Remove with b.\n"}, 0},
		"one of two removed":  {map[string]string{"two.sql": "-- @@: twice.\n"}, 1},
		"moved to markdown":   {map[string]string{"a.go": "", "a.md": kept}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			run := func(args ...string) {
				t.Helper()
				if _, err := git(dir, args...); err != nil {
					t.Fatal(err)
				}
			}
			commit := func(files map[string]string) {
				t.Helper()
				for path, src := range files {
					path = filepath.Join(dir, path)
					if src == "" {
						if err := os.Remove(path); err != nil {
							t.Fatal(err)
						}
						continue
					}
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(mark(src)), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				run("add", "-A")
				run("-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false", "commit", "-qm", "x")
			}
			run("init", "-q")
			commit(map[string]string{"a.go": kept, "two.sql": "-- @@: twice.\nSELECT 1;\n-- @@: twice.\n"})
			run("branch", "base")
			commit(tc.files)
			gone, err := removedSince(dir, "base")
			if err != nil {
				t.Fatal(err)
			}
			if len(gone) != tc.want {
				t.Errorf("reported %q, want %d", gone, tc.want)
			}
		})
	}
}
