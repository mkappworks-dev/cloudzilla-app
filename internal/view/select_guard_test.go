package view

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every select goes through components.Select so the arrow, height and radius stay one style.
func TestNoHandStyledSelects(t *testing.T) {
	raw := regexp.MustCompile(`(?m)^\s*<select[\s>]`)
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".templ") || filepath.Base(path) == "select.templ" {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if raw.Match(b) {
			t.Errorf("%s has a hand-written <select>; use components.Select", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
