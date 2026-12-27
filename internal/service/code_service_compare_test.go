package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	gogit "github.com/go-git/go-git/v5"
)

// The fork's commit lives only in the fork, and main moves on after the fork, so neither store alone can compare.
func TestCompare_ForkHeadReadsBothStoresWithoutWritingTheBase(t *testing.T) {
	r := newTipTestRepo(t)
	forkDir := filepath.Join(r.root, "bob", r.name+".git")
	if err := os.CopyFS(forkDir, os.DirFS(r.gitDir)); err != nil {
		t.Fatalf("copy fork: %v", err)
	}
	if _, err := r.svc.CommitFile(context.Background(), FullViewOf("bob", r.name), "feature", "fork.txt", []byte("fork\n"), tipTestAuthor, "Add fork.txt\n\nbody"); err != nil {
		t.Fatalf("commit in fork: %v", err)
	}
	r.commit(t, "main", "later.txt", "later\n")

	got, err := r.svc.Compare(context.Background(), FullViewOf(r.owner, r.name), FullViewOf("bob", r.name), "main", "feature")
	if err != nil {
		t.Fatalf("compare: %v", err)
	}
	if got.TotalCommits != 2 || len(got.Diff.Files) != 2 || got.Mergeability.HasConflicts {
		t.Errorf("commits=%d files=%d conflicts=%v, want 2, 2, false", got.TotalCommits, len(got.Diff.Files), got.Mergeability.HasConflicts)
	}
	tip, err := gogit.PlainOpen(forkDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.repo.CommitObject(branchTip(t, tip, "feature")); err == nil {
		t.Error("comparing copied the fork's commit into the base repository")
	}

	want := "Title (#7)\n\n* Add f.txt\n* Add fork.txt"
	if msg := DefaultSquashMessage("Title", 7, got.Commits); msg != want {
		t.Errorf("squash message = %q, want %q", msg, want)
	}
}
