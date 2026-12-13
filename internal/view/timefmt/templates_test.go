package timefmt

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Files whose .Format( calls are not timestamps shown to a user, or chart axes with their own layout.
var formatAllowlist = map[string]string{
	"components/heatmap.templ":     "",
	"components/date_picker.templ": "",
	"pages/repo.templ":             `.Format("Jan")`,
}

func TestTemplatesDoNotFormatTimes(t *testing.T) {
	root := os.DirFS("..")
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".templ" {
			return err
		}
		src, err := fs.ReadFile(root, path)
		if err != nil {
			return err
		}
		allowed, listed := formatAllowlist[path]
		for i, line := range strings.Split(string(src), "\n") {
			if !strings.Contains(line, ".Format(") {
				continue
			}
			if listed && (allowed == "" || strings.Contains(line, allowed)) {
				continue
			}
			t.Errorf("%s:%d formats a time directly; use a timefmt helper: %s", path, i+1, strings.TrimSpace(line))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
