package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

// uploads builds UploadedFiles from path, content pairs.
func uploads(pairs ...string) []UploadedFile {
	var files []UploadedFile
	for i := 0; i < len(pairs); i += 2 {
		content := pairs[i+1]
		files = append(files, UploadedFile{Path: pairs[i], Open: func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(content)), nil
		}})
	}
	return files
}

func commitObject(t *testing.T, repo *gogit.Repository, h plumbing.Hash) (parents []plumbing.Hash) {
	t.Helper()
	c, err := repo.CommitObject(h)
	if err != nil {
		t.Fatalf("commit %s: %v", h, err)
	}
	return c.ParentHashes
}

func TestCommitFiles_CommitsEveryFileInOneCommit(t *testing.T) {
	r := newCollisionTestRepo(t)
	tip := branchTip(t, r.repo, "main")
	upd, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", uploads(
		"docs/img/a.png", "png\n",
		"docs/guide.md", "new guide\n",
		"notes/2026/12/x.md", "x\n",
		"top.txt", "top\n",
		"run.sh", "echo new\n",
	), tipTestAuthor, "Add 5 files")
	if err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	if upd.Branch != "main" || upd.Old != tip || upd.New != branchTip(t, r.repo, "main") {
		t.Errorf("RefUpdate = %+v, want main from %s to its tip", upd, tip)
	}
	if parents := commitObject(t, r.repo, upd.New); len(parents) != 1 || parents[0] != tip {
		t.Errorf("parents = %v, want [%s]", parents, tip)
	}
	r.expectEntries(t, "main", map[string]mergeFile{
		"docs/img/a.png":     {hash: r.blob(t, "png\n"), mode: filemode.Regular},
		"docs/guide.md":      {hash: r.blob(t, "new guide\n"), mode: filemode.Regular},
		"notes/2026/12/x.md": {hash: r.blob(t, "x\n"), mode: filemode.Regular},
		"top.txt":            {hash: r.blob(t, "top\n"), mode: filemode.Regular},
		"run.sh":             {hash: r.blob(t, "echo new\n"), mode: filemode.Executable},
		"src/lib/x.go":       {hash: r.blob(t, "x\n"), mode: filemode.Regular},
		"a.txt":              {hash: r.blob(t, "a\n"), mode: filemode.Regular},
	})
}

func TestCommitFiles_CleansPaths(t *testing.T) {
	r := newTipTestRepo(t)
	if _, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", uploads("/docs\\a.md/", "a\n"), tipTestAuthor, "Add"); err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	r.expectEntries(t, "main", map[string]mergeFile{"docs/a.md": {hash: r.blob(t, "a\n"), mode: filemode.Regular}})
}

func TestCommitFiles_RefusesABadBatchAndNamesThePaths(t *testing.T) {
	many := make([]string, 0, 2*(MaxUploadFiles+1))
	for i := 0; i <= MaxUploadFiles; i++ {
		many = append(many, fmt.Sprintf("f%d.txt", i), "x\n")
	}
	tests := []struct {
		name  string
		files []UploadedFile
		want  []BatchProblem
	}{
		{"no files", nil, []BatchProblem{{Reason: "choose at least one file"}}},
		{"101 files", uploads(many...), []BatchProblem{{Reason: "more than 100 files"}}},
		{"a duplicate", uploads("a/b.txt", "1", "c.txt", "2", "a\\b.txt", "3"), []BatchProblem{{Path: "a/b.txt", Reason: "is listed twice"}}},
		{"a file and a folder", uploads("a", "1", "a/b", "2"), []BatchProblem{{Path: "a", Reason: "is both a file and a folder in this upload"}}},
		{"a folder before its file", uploads("x/y/z", "1", "x/y", "2"), []BatchProblem{{Path: "x/y", Reason: "is both a file and a folder in this upload"}}},
		{"a .git segment", uploads("ok.txt", "1", "src/.git/config", "2"), []BatchProblem{{Path: "src/.git/config", Reason: `".git" is reserved for Git's own data`}}},
		{"a parent segment", uploads("../escape", "1"), []BatchProblem{{Path: "../escape", Reason: "isn't a valid path"}}},
		{"an empty path", uploads("", "1"), []BatchProblem{{Path: "", Reason: "has no name"}}},
		{"several problems", uploads("a", "1", "a", "2", ".git/x", "3"), []BatchProblem{
			{Path: "a", Reason: "is listed twice"},
			{Path: ".git/x", Reason: `".git" is reserved for Git's own data`},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTipTestRepo(t)
			opened := 0
			for i := range tt.files {
				open := tt.files[i].Open
				tt.files[i].Open = func() (io.ReadCloser, error) { opened++; return open() }
			}
			_, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", tt.files, tipTestAuthor, "Add")
			var batch *BatchInvalidError
			if !errors.Is(err, ErrBatchInvalid) || !errors.As(err, &batch) {
				t.Fatalf("err = %v, want ErrBatchInvalid", err)
			}
			if fmt.Sprint(batch.Problems) != fmt.Sprint(tt.want) {
				t.Errorf("problems = %v, want %v", batch.Problems, tt.want)
			}
			if opened != 0 {
				t.Errorf("opened %d files, want none before the paths are checked", opened)
			}
			if got := branchTip(t, r.repo, "main"); got != r.mainTip {
				t.Errorf("main = %s, want it left at %s", got, r.mainTip)
			}
		})
	}
}

func TestCommitFiles_NamesEveryCollisionWithTheBranch(t *testing.T) {
	r := newCollisionTestRepo(t)
	tip := branchTip(t, r.repo, "main")
	files := uploads("src/lib", "lib\n", "new.txt", "n\n", "a.txt/x", "x\n", "src/main.go/y", "y\n", "link", "l\n", "deps/lib/z", "z\n", "a.txt/w", "w\n")
	opened := 0
	for i := range files {
		open := files[i].Open
		files[i].Open = func() (io.ReadCloser, error) { opened++; return open() }
	}
	_, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", files, tipTestAuthor, "Add")
	var batch *BatchInvalidError
	if !errors.As(err, &batch) {
		t.Fatalf("err = %v, want a *BatchInvalidError", err)
	}
	want := []BatchProblem{
		{Path: "src/lib", Reason: "is a folder on this branch"},
		{Path: "a.txt", Reason: "is a file on this branch"},
		{Path: "src/main.go", Reason: "is a file on this branch"},
		{Path: "link", Reason: "is a symlink on this branch"},
		{Path: "deps/lib", Reason: "is a submodule on this branch"},
	}
	if fmt.Sprint(batch.Problems) != fmt.Sprint(want) {
		t.Errorf("problems = %v, want %v", batch.Problems, want)
	}
	if opened != 0 {
		t.Errorf("opened %d files, want none before the collisions are checked", opened)
	}
	if got := branchTip(t, r.repo, "main"); got != tip {
		t.Errorf("main = %s, want it left at %s", got, tip)
	}
}

func TestCommitFiles_RefusesAnUnchangedTree(t *testing.T) {
	r := newCollisionTestRepo(t)
	tip := branchTip(t, r.repo, "main")
	_, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", uploads("a.txt", "a\n", "docs/guide.md", "guide\n"), tipTestAuthor, "Add")
	if !errors.Is(err, ErrFileUnchanged) {
		t.Errorf("err = %v, want ErrFileUnchanged", err)
	}
	if got := branchTip(t, r.repo, "main"); got != tip {
		t.Errorf("main = %s, want it left at %s", got, tip)
	}
}

func TestCommitFiles_CommitsWhenOnlySomeFilesChange(t *testing.T) {
	r := newCollisionTestRepo(t)
	if _, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", uploads("a.txt", "a\n", "docs/guide.md", "guide v2\n"), tipTestAuthor, "Add"); err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	r.expectEntries(t, "main", map[string]mergeFile{"docs/guide.md": {hash: r.blob(t, "guide v2\n"), mode: filemode.Regular}})
}

func TestCommitFiles_RefusesAnOversizedFile(t *testing.T) {
	r := newTipTestRepo(t)
	big := UploadedFile{Path: "big.bin", Open: func() (io.ReadCloser, error) {
		return io.NopCloser(io.LimitReader(zeros{}, MaxUploadFileBytes+1)), nil
	}}
	_, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", append(uploads("small.txt", "s\n"), big), tipTestAuthor, "Add")
	var batch *BatchInvalidError
	if !errors.As(err, &batch) || fmt.Sprint(batch.Problems) != fmt.Sprint([]BatchProblem{{Path: "big.bin", Reason: "is larger than 25 MB"}}) {
		t.Errorf("err = %v, want big.bin is larger than 25 MB", err)
	}
	if got := branchTip(t, r.repo, "main"); got != r.mainTip {
		t.Errorf("main = %s, want it left at %s", got, r.mainTip)
	}
}

func TestCommitFiles_RefusesABatchOverTheTotal(t *testing.T) {
	r := newTipTestRepo(t)
	var files []UploadedFile
	for i := 0; i < 5; i++ {
		files = append(files, UploadedFile{Path: fmt.Sprintf("f%d.bin", i), Open: func() (io.ReadCloser, error) {
			return io.NopCloser(io.LimitReader(zeros{}, MaxUploadFileBytes)), nil
		}})
	}
	_, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", files, tipTestAuthor, "Add")
	var batch *BatchInvalidError
	if !errors.As(err, &batch) || fmt.Sprint(batch.Problems) != fmt.Sprint([]BatchProblem{{Reason: "the files add up to more than 100 MB"}}) {
		t.Errorf("err = %v, want the files add up to more than 100 MB", err)
	}
	if got := branchTip(t, r.repo, "main"); got != r.mainTip {
		t.Errorf("main = %s, want it left at %s", got, r.mainTip)
	}
}

func TestCommitFiles_LeavesTheBranchWhenAFileFailsToOpen(t *testing.T) {
	r := newTipTestRepo(t)
	files := append(uploads("ok.txt", "ok\n"), UploadedFile{Path: "gone.txt", Open: func() (io.ReadCloser, error) {
		return nil, errors.New("spool file vanished")
	}})
	if _, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", files, tipTestAuthor, "Add"); err == nil {
		t.Fatal("CommitFiles succeeded, want the open error")
	}
	if got := branchTip(t, r.repo, "main"); got != r.mainTip {
		t.Errorf("main = %s, want it left at %s", got, r.mainTip)
	}
}

// zeros reads as an endless run of zero bytes without allocating.
type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

// TestCommitFiles_HoldsOneFileAtATime commits four 25 MB files. Each one must be closed before the next opens, and
// by the time the last opens the heap must not still hold the first three.
func TestCommitFiles_HoldsOneFileAtATime(t *testing.T) {
	if testing.Short() {
		t.Skip("writes 100 MB of objects")
	}
	r := newTipTestRepo(t)
	runtime.GC()
	var base runtime.MemStats
	runtime.ReadMemStats(&base)

	open := 0
	var heapAtLast uint64
	var files []UploadedFile
	for i := 0; i < 4; i++ {
		files = append(files, UploadedFile{Path: fmt.Sprintf("big/%d.bin", i), Open: func() (io.ReadCloser, error) {
			if open != 0 {
				t.Errorf("file %d opened while %d others were open", i, open)
			}
			if i == 3 {
				runtime.GC()
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				heapAtLast = m.HeapAlloc
			}
			open++
			// A distinct first byte gives each file its own blob.
			return &countedReader{Reader: io.MultiReader(strings.NewReader(string(rune('a'+i))), io.LimitReader(zeros{}, MaxUploadFileBytes-1)), open: &open}, nil
		}})
	}
	if _, err := r.svc.CommitFiles(context.Background(), r.owner, r.name, "main", files, tipTestAuthor, "Add big files"); err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	if open != 0 {
		t.Errorf("%d files left open", open)
	}
	if grown := int64(heapAtLast) - int64(base.HeapAlloc); grown > 2*MaxUploadFileBytes {
		t.Errorf("heap grew %d MB by the last file, want under %d MB", grown>>20, 2*MaxUploadFileBytes>>20)
	}
	big, err := r.tipTree(t, "main").Tree("big")
	if err != nil || len(big.Entries) != 4 {
		t.Errorf("big/ = %v, %v, want 4 files", big, err)
	}
}

type countedReader struct {
	io.Reader
	open *int
}

func (c *countedReader) Close() error {
	*c.open--
	return nil
}

func TestCommitFilesOnNewBranch_BranchesFromTheTip(t *testing.T) {
	r := newTipTestRepo(t)
	upd, err := r.svc.CommitFilesOnNewBranch(context.Background(), r.owner, r.name, "main", "alice-patch-1", uploads("x/1.txt", "1\n", "x/2.txt", "2\n"), tipTestAuthor, "Add 2 files")
	if err != nil {
		t.Fatalf("CommitFilesOnNewBranch: %v", err)
	}
	if upd.Branch != "alice-patch-1" || !upd.Old.IsZero() || upd.New != branchTip(t, r.repo, "alice-patch-1") {
		t.Errorf("RefUpdate = %+v, want a created alice-patch-1", upd)
	}
	if parents := commitObject(t, r.repo, upd.New); len(parents) != 1 || parents[0] != r.mainTip {
		t.Errorf("parents = %v, want the main tip", parents)
	}
	if got := branchTip(t, r.repo, "main"); got != r.mainTip {
		t.Errorf("main = %s, want it left at %s", got, r.mainTip)
	}
	r.expectEntries(t, "alice-patch-1", map[string]mergeFile{
		"x/1.txt": {hash: r.blob(t, "1\n"), mode: filemode.Regular},
		"x/2.txt": {hash: r.blob(t, "2\n"), mode: filemode.Regular},
		"m.txt":   {hash: r.blob(t, "m\n"), mode: filemode.Regular},
	})
}

func TestCommitFilesOnNewBranch_RefusesATakenName(t *testing.T) {
	r := newTipTestRepo(t)
	_, err := r.svc.CommitFilesOnNewBranch(context.Background(), r.owner, r.name, "main", "feature", uploads("x.txt", "x\n"), tipTestAuthor, "Add")
	if !errors.Is(err, ErrBranchExists) {
		t.Errorf("err = %v, want ErrBranchExists", err)
	}
	if got := branchTip(t, r.repo, "feature"); got != r.featureTip {
		t.Errorf("feature = %s, want it left at %s", got, r.featureTip)
	}
}

func TestCommitFiles_MakesAnEmptyRepositorysFirstCommit(t *testing.T) {
	root := t.TempDir()
	svc := NewCodeService(czconfig.GitConfig{ReposRoot: root})
	repo, err := gogit.PlainInit(filepath.Join(root, "alice", "empty.git"), true)
	if err != nil {
		t.Fatal(err)
	}
	upd, err := svc.CommitFiles(context.Background(), "alice", "empty", "master", uploads("README.md", "hi\n", "docs/a.md", "a\n"), tipTestAuthor, "Add 2 files")
	if err != nil {
		t.Fatalf("CommitFiles: %v", err)
	}
	if upd.Branch != "master" || !upd.Old.IsZero() {
		t.Errorf("RefUpdate = %+v, want master created", upd)
	}
	if parents := commitObject(t, repo, upd.New); len(parents) != 0 {
		t.Errorf("parents = %v, want a root commit", parents)
	}
	if head, err := repo.Head(); err != nil || head.Hash() != upd.New {
		t.Errorf("HEAD = %v, %v, want the new commit", head, err)
	}
	c, _ := repo.CommitObject(upd.New)
	tree, _ := c.Tree()
	for _, p := range []string{"README.md", "docs/a.md"} {
		if _, err := tree.File(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}

func TestReplacedFiles_ListsOnlyPathsHoldingAFile(t *testing.T) {
	r := newCollisionTestRepo(t)
	ctx := context.Background()
	got, err := r.svc.ReplacedFiles(ctx, r.owner, r.name, "main", []string{"/a.txt", "new.txt", "src/lib", "src/main.go", "a.txt/x", "no/such/dir.txt", "link", "../a.txt"})
	if err != nil {
		t.Fatalf("ReplacedFiles: %v", err)
	}
	if want := []string{"/a.txt", "src/main.go"}; !slices.Equal(got, want) {
		t.Errorf("replaced = %q, want %q", got, want)
	}
}
