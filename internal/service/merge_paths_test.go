package service_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A merge that doesn't come through MergeService goes past the merge queue, the rules and the side effects.
func TestOnlyTheMergeServiceMovesABaseBranch(t *testing.T) {
	moves := regexp.MustCompile(`\.(MergePullRequest|ThreeWayMergePullRequest|SquashMergePullRequest|RebaseMergePullRequest|MergeStack|LandBuilt|landBuilt|moveBase)\(`)
	allowed := []string{
		"internal/service/merge_service.go", "internal/service/merge_stack.go", "internal/service/merge_queue_worker.go",
		"internal/service/code_service_merge.go", "internal/service/code_service_stack.go",
	}
	root := filepath.Join("..", "..")
	used := map[string]bool{}
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if call := moves.Find(src); call != nil {
				used[rel] = true
				if !slices.Contains(allowed, rel) {
					t.Errorf("%s calls %s): merge through MergeService instead", rel, call)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range allowed {
		if !used[name] {
			t.Errorf("%s moves no base branch any more: take it off the list", name)
		}
	}
}
