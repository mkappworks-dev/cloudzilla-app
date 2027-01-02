package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
)

func numberedLines(from, to int, edit map[int]string) string {
	var b strings.Builder
	for n := from; n <= to; n++ {
		if s, ok := edit[n]; ok {
			b.WriteString(s)
		} else {
			fmt.Fprintf(&b, "line %d", n)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

func expandTestRepo(t *testing.T) (*CodeService, *FileDiff) {
	t.Helper()
	svc, work, workDir, _ := mergeabilityTestRepo(t, "alice", "expand")
	renameDefaultToMain(t, work)
	commitFile(t, work, workDir, "app.go", numberedLines(1, 50, nil), "init")
	createBranch(t, work, "feature")
	commitFile(t, work, workDir, "app.go", numberedLines(1, 10, nil)+"inserted\n"+numberedLines(11, 50, map[int]string{40: "edited"}), "feature")
	checkout(t, work, "main")
	pushBranch(t, work, "main")
	pushBranch(t, work, "feature")

	diff, err := svc.GetPullDiff(context.Background(), FullViewOf("alice", "expand"), "main", "feature")
	if err != nil {
		t.Fatalf("GetPullDiff: %v", err)
	}
	if len(diff.Files) != 1 {
		t.Fatalf("files = %d, want 1", len(diff.Files))
	}
	return svc, &diff.Files[0]
}

func TestGetPullDiff_CountsNewLines(t *testing.T) {
	t.Parallel()
	_, f := expandTestRepo(t)
	if f.NewLines != 51 {
		t.Errorf("NewLines = %d, want 51", f.NewLines)
	}
}

func TestContextLines_NumbersBothSides(t *testing.T) {
	t.Parallel()
	svc, f := expandTestRepo(t)
	// Between the hunks the new side runs one ahead of the old.
	lines, err := svc.ContextLines(context.Background(), FullViewOf("alice", "expand"), "feature", "app.go", f.NewBlob.String(), "", 20, 22, 1)
	if err != nil {
		t.Fatalf("ContextLines: %v", err)
	}
	want := []DiffLine{
		{Type: "ctx", Content: "line 19", OldNum: 19, NewNum: 20},
		{Type: "ctx", Content: "line 20", OldNum: 20, NewNum: 21},
		{Type: "ctx", Content: "line 21", OldNum: 21, NewNum: 22},
	}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines, want %d", len(lines), len(want))
	}
	for i, l := range lines {
		if l.HTML == "" {
			t.Errorf("line %d not highlighted", l.NewNum)
		}
		l.HTML = ""
		if l != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, l, want[i])
		}
	}
}

func TestContextLines_RefusesAStaleBlobAndLinesPastTheEnd(t *testing.T) {
	t.Parallel()
	svc, f := expandTestRepo(t)
	if _, err := svc.ContextLines(context.Background(), FullViewOf("alice", "expand"), "feature", "app.go", f.OldBlob.String(), "", 1, 2, 0); !errors.Is(err, ErrDiffStale) {
		t.Errorf("old blob: err = %v, want ErrDiffStale", err)
	}
	if _, err := svc.ContextLines(context.Background(), FullViewOf("alice", "expand"), "feature", "app.go", f.NewBlob.String(), "", 50, 52, 1); !errors.Is(err, ErrLineRange) {
		t.Errorf("past the end: err = %v, want ErrLineRange", err)
	}
	if _, err := svc.ContextLines(context.Background(), FullViewOf("alice", "expand"), "feature", "app.go", f.NewBlob.String(), "", 0, 2, 0); !errors.Is(err, ErrLineRange) {
		t.Errorf("line 0: err = %v, want ErrLineRange", err)
	}
	if _, err := svc.ContextLines(context.Background(), FullViewOf("alice", "expand"), "feature", "app.go", f.NewBlob.String(), "", 51, 51, 1); err != nil {
		t.Errorf("last line: %v", err)
	}
}

func TestCommitContextLines_ReadsOnlyAFullCommitSHA(t *testing.T) {
	t.Parallel()
	svc, f := expandTestRepo(t)
	read := func(sha string) error {
		_, err := svc.CommitContextLines(context.Background(), FullViewOf("alice", "expand"), sha, "app.go", f.NewBlob.String(), "", 20, 22, 1)
		return err
	}
	if err := read(f.NewCommit); err != nil {
		t.Errorf("full SHA: %v", err)
	}
	if err := read(f.OldCommit); !errors.Is(err, ErrDiffStale) {
		t.Errorf("a commit with another version: err = %v, want ErrDiffStale", err)
	}
	for _, sha := range []string{"feature", f.NewCommit[:10], strings.Repeat("e", 40), ""} {
		if err := read(sha); !errors.Is(err, plumbing.ErrObjectNotFound) {
			t.Errorf("%q: err = %v, want ErrObjectNotFound", sha, err)
		}
	}
}

func TestContextLines_LargeFiles(t *testing.T) {
	t.Parallel()
	svc, work, workDir, _ := mergeabilityTestRepo(t, "alice", "large")
	renameDefaultToMain(t, work)
	const line = "0123456789abcdef\n"
	commitFile(t, work, workDir, "big.txt", strings.Repeat(line, smallDiffBytes/len(line)+1), "big")
	commitFile(t, work, workDir, "huge.txt", strings.Repeat(line, maxDiffFileBytes/len(line)+1), "huge")
	pushBranch(t, work, "main")
	head, err := work.Head()
	if err != nil {
		t.Fatal(err)
	}
	commit, err := work.CommitObject(head.Hash())
	if err != nil {
		t.Fatal(err)
	}
	read := func(ctx context.Context, path string) error {
		file, err := commit.File(path)
		if err != nil {
			t.Fatal(err)
		}
		_, err = svc.ContextLines(ctx, FullViewOf("alice", "large"), "main", path, file.Hash.String(), "", 1, 2, 0)
		return err
	}

	ctx, free := HoldDiffSlot(t.Context())
	defer free()
	if err := read(ctx, "huge.txt"); !errors.Is(err, ErrDiffTooLarge) {
		t.Errorf("a file over the limit of a diff: err = %v, want ErrDiffTooLarge", err)
	}
	if err := read(ctx, "big.txt"); err != nil {
		t.Errorf("a large file: %v", err)
	}
	over, done := HoldDiffSlot(t.Context())
	done()
	if err := read(over, "big.txt"); !errors.Is(err, errDiffSlotOver) {
		t.Errorf("a large file without a slot: err = %v, want errDiffSlotOver", err)
	}
}
