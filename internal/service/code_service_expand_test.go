package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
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

// expandTestRepo diffs a 50-line app.go whose feature branch inserts a line after line 10 and edits line 40.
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

	diff, err := svc.GetPullDiff(context.Background(), "alice", "expand", "main", "feature")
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
	lines, err := svc.ContextLines(context.Background(), "alice", "expand", "feature", "app.go", f.NewBlob.String(), 20, 22, 1)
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
	if _, err := svc.ContextLines(context.Background(), "alice", "expand", "feature", "app.go", f.OldBlob.String(), 1, 2, 0); !errors.Is(err, ErrDiffStale) {
		t.Errorf("old blob: err = %v, want ErrDiffStale", err)
	}
	if _, err := svc.ContextLines(context.Background(), "alice", "expand", "feature", "app.go", f.NewBlob.String(), 50, 52, 1); !errors.Is(err, ErrLineRange) {
		t.Errorf("past the end: err = %v, want ErrLineRange", err)
	}
	if _, err := svc.ContextLines(context.Background(), "alice", "expand", "feature", "app.go", f.NewBlob.String(), 0, 2, 0); !errors.Is(err, ErrLineRange) {
		t.Errorf("line 0: err = %v, want ErrLineRange", err)
	}
	if _, err := svc.ContextLines(context.Background(), "alice", "expand", "feature", "app.go", f.NewBlob.String(), 51, 51, 1); err != nil {
		t.Errorf("last line: %v", err)
	}
}
