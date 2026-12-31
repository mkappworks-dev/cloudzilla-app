package service

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

func TestPullFiles_MatchesGetPullDiff(t *testing.T) {
	t.Parallel()
	svc, work, workDir, bareDir := mergeabilityTestRepo(t, "alice", "stats")
	renameDefaultToMain(t, work)

	commitFile(t, work, workDir, "edit.txt", "a\nb\nc\n", "init")
	createBranch(t, work, "feature")
	commitFile(t, work, workDir, "edit.txt", "a\nB\nc\nd", "feature: edit, drop trailing newline")
	commitFile(t, work, workDir, "empty.txt", "", "feature: add empty file")
	commitFile(t, work, workDir, "blob.bin", "\x00\x01", "feature: add binary file")
	checkout(t, work, "main")
	commitFile(t, work, workDir, "main.txt", "m\n", "main: diverge")
	pushBranch(t, work, "main")
	pushBranch(t, work, "feature")

	objects := filepath.Join(bareDir, "objects")
	before := filesUnder(t, objects)
	listed, err := svc.PullFiles(context.Background(), FullViewOf("alice", "stats"), "main", "feature")
	if err != nil {
		t.Fatalf("PullFiles: %v", err)
	}
	var written []string
	for path := range filesUnder(t, objects) {
		if !before[path] {
			written = append(written, path)
		}
	}
	if len(written) > 0 {
		sort.Strings(written)
		t.Errorf("PullFiles wrote into objects/: %s", strings.Join(written, ", "))
	}
	// main.txt landed on main after feature branched off, so it isn't counted.
	if got, want := PathsOf(listed), []DiffPaths{{"blob.bin", "blob.bin"}, {"edit.txt", "edit.txt"}, {"empty.txt", "empty.txt"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("PullFiles = %+v, want %+v", got, want)
	}

	diff, err := svc.GetPullDiff(context.Background(), FullViewOf("alice", "stats"), "main", "feature")
	if err != nil {
		t.Fatalf("GetPullDiff: %v", err)
	}
	if diff.TotalAdded != 2 || diff.TotalDeleted != 1 {
		t.Errorf("totals = +%d -%d, want +2 -1", diff.TotalAdded, diff.TotalDeleted)
	}
	for i, f := range diff.Files {
		f.IsBinary, f.Added, f.Deleted, f.Hunks, f.NewLines = false, 0, 0, nil, 0
		if !reflect.DeepEqual(listed[i], f) {
			t.Errorf("listed %+v, want %+v", listed[i], f)
		}
	}
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return n
}

func filesUnder(t *testing.T, dir string) map[string]bool {
	t.Helper()
	paths := map[string]bool{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		paths[rel] = true
		return err
	})
	if err != nil {
		t.Fatalf("walk %s: %v", dir, err)
	}
	return paths
}

type pullRepo struct {
	svc  *CodeService
	repo *gogit.Repository
}

func newPullRepo(t *testing.T) *pullRepo {
	t.Helper()
	root := t.TempDir()
	repo, err := gogit.PlainInit(filepath.Join(root, "alice", "pulls.git"), true)
	if err != nil {
		t.Fatalf("init bare repo: %v", err)
	}
	return &pullRepo{svc: NewCodeService(czconfig.GitConfig{ReposRoot: root}), repo: repo}
}

func (r *pullRepo) commit(t *testing.T, branch, path, content string) {
	t.Helper()
	if _, err := r.svc.CommitFile(context.Background(), FullViewOf("alice", "pulls"), branch, path, []byte(content), tipTestAuthor, "Add "+path); err != nil {
		t.Fatalf("commit %s on %s: %v", path, branch, err)
	}
}

func newDivergedPull(t *testing.T) *pullRepo {
	t.Helper()
	r := newPullRepo(t)
	r.commit(t, "main", "a.txt", "one\n")
	if err := r.svc.CreateBranch(context.Background(), FullViewOf("alice", "pulls"), "feature", "main"); err != nil {
		t.Fatalf("create feature: %v", err)
	}
	r.commit(t, "feature", "a.txt", "one\ntwo\n")
	r.commit(t, "main", "b.txt", "b\n")
	return r
}

func (r *pullRepo) mergeMainIntoFeature(t *testing.T) plumbing.Hash {
	t.Helper()
	merged := branchTip(t, r.repo, "main")
	if _, err := r.svc.ThreeWayMergePullRequest(context.Background(), FullViewOf("alice", "pulls"), "feature", "main", merged, tipTestAuthor, ""); err != nil {
		t.Fatalf("merge main into feature: %v", err)
	}
	return merged
}

func fileSummaries(d *PRDiffResult) []string {
	var out []string
	for _, f := range d.Files {
		path := f.DisplayPath()
		switch {
		case f.IsNew:
			path += " (new)"
		case f.IsDelete:
			path += " (deleted)"
		}
		out = append(out, fmt.Sprintf("%s +%d -%d", path, f.Added, f.Deleted))
	}
	sort.Strings(out)
	return out
}

func TestGetPullDiff_BaseMovedOn(t *testing.T) {
	t.Parallel()
	r := newDivergedPull(t)

	d, err := r.svc.GetPullDiff(context.Background(), FullViewOf("alice", "pulls"), "main", "feature")
	if err != nil {
		t.Fatalf("GetPullDiff: %v", err)
	}
	if got, want := fileSummaries(d), []string{"a.txt +1 -0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("files = %q, want %q", got, want)
	}
	if d.TotalAdded != 1 || d.TotalDeleted != 0 {
		t.Errorf("totals = +%d -%d, want +1 -0", d.TotalAdded, d.TotalDeleted)
	}
}

func TestGetPullDiff_AfterMergingBaseIntoHead(t *testing.T) {
	t.Parallel()
	r := newDivergedPull(t)
	r.mergeMainIntoFeature(t)
	r.commit(t, "main", "c.txt", "c\n")

	d, err := r.svc.GetPullDiff(context.Background(), FullViewOf("alice", "pulls"), "main", "feature")
	if err != nil {
		t.Fatalf("GetPullDiff: %v", err)
	}
	if got, want := fileSummaries(d), []string{"a.txt +1 -0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("files = %q, want %q", got, want)
	}
}

func TestGetPullDiff_UnrelatedHistoriesDiffTheTips(t *testing.T) {
	t.Parallel()
	r := newPullRepo(t)
	r.commit(t, "main", "a.txt", "one\n")
	r.commit(t, "orphan", "b.txt", "b\n")

	d, err := r.svc.GetPullDiff(context.Background(), FullViewOf("alice", "pulls"), "main", "orphan")
	if err != nil {
		t.Fatalf("GetPullDiff: %v", err)
	}
	if got, want := fileSummaries(d), []string{"a.txt (deleted) +0 -1", "b.txt (new) +1 -0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("files = %q, want %q", got, want)
	}
}
