package runner

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeTree(t *testing.T, dir string, files [][2]string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(dir, f[0])
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f[1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestHashFiles(t *testing.T) {
	files := [][2]string{{"go.sum", "root"}, {"b/go.sum", "b"}, {"a/go.sum", "a"}, {"a-b/go.sum", "ab"}, {"main.go", "x"}, {".git/go.sum", "git"}}
	one, two := t.TempDir(), t.TempDir()
	writeTree(t, one, files)
	slices.Reverse(files)
	writeTree(t, two, files)
	outside := filepath.Join(t.TempDir(), "secret")
	writeTree(t, filepath.Dir(outside), [][2]string{{"secret", "s"}})
	if err := os.Symlink(outside, filepath.Join(two, "link.sum")); err != nil {
		t.Fatal(err)
	}
	hash := func(dir string, patterns ...string) string {
		t.Helper()
		h, err := hashFiles(t.Context(), dir, patterns)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}

	// sha256(sha256("root")), so a change of algorithm can't slip in and empty every cache.
	const root = "ef722c9187a4f1abbd33861281a782f22d2dd9882045f4eb2e65294d3d825298"
	if got := hash(one, "go.sum"); got != root {
		t.Errorf("go.sum = %s", got)
	}
	all := hash(one, "**/go.sum")
	if all == root || all != hash(two, "**/go.sum") || all != hash(one, "b/go.sum", "**/go.sum") {
		t.Error("the hash depends on the order on disk or of the patterns")
	}
	for _, p := range []string{"none", "link.sum", ".git/go.sum"} {
		if got := hash(two, p); got != "" {
			t.Errorf("%s = %q, want no match", p, got)
		}
	}
	if hash(one, "**/go.sum", "!b/**") == all {
		t.Error("an excluded file still counts")
	}
	writeTree(t, one, [][2]string{{"b/go.sum", "changed"}})
	if hash(one, "**/go.sum") == all {
		t.Error("a changed file keeps the hash")
	}
}
