package view_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var apiPathStart = regexp.MustCompile(`/api/\w*`)

// The unversioned paths can go at 1.0 only if no page of ours calls them.
func TestPagesCallTheVersionedAPI(t *testing.T) {
	root := filepath.Join("..", "..")
	versioned := 0
	for _, dir := range []string{"internal/view", "internal/handler", "cmd/server/frontend/static"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			name := d.Name()
			switch filepath.Ext(name) {
			case ".go", ".templ", ".js":
			default:
				return nil
			}
			// error_handler.go tells API requests from pages, the runner's included.
			if strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, ".min.js") || name == "error_handler.go" {
				return nil
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(src), "\n") {
				for _, m := range apiPathStart.FindAllString(line, -1) {
					if m != "/api/v1" {
						t.Errorf("%s:%d uses %s; call /api/v1", path, i+1, m)
						continue
					}
					versioned++
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if versioned < 100 {
		t.Fatalf("found %d /api/v1 paths; the scan looks broken", versioned)
	}
}
