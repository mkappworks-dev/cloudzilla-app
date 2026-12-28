package service

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	gitobj "github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func removeFile(t *testing.T, work *gogit.Repository, path string) {
	t.Helper()
	wt, err := work.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("remove "+path, &gogit.CommitOptions{Author: &gitobj.Signature{Name: "T", Email: "t@example.com"}}); err != nil {
		t.Fatal(err)
	}
}

func mergeByHand(t *testing.T, work *gogit.Repository, dir, path, content string, parents ...plumbing.Hash) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	wt, err := work.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add(path); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("merge main", &gogit.CommitOptions{Author: &gitobj.Signature{Name: "T", Email: "t@example.com"}, Parents: parents}); err != nil {
		t.Fatal(err)
	}
}

func TestChangedSince(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc, work, dir, _ := mergeabilityTestRepo(t, "alice", "since")
	push := func(from string) {
		t.Helper()
		err := work.Push(&gogit.PushOptions{RemoteName: "bare", RefSpecs: []gitconfig.RefSpec{gitconfig.RefSpec("+refs/heads/" + from + ":refs/heads/feature")}})
		if err != nil {
			t.Fatal(err)
		}
	}
	since := func(reviewed string) ([]string, bool) {
		t.Helper()
		head, _, err := svc.ResolveRef(ctx, FullViewOf("alice", "since"), "feature")
		if err != nil {
			t.Fatal(err)
		}
		stats, err := svc.PullDiffStats(ctx, FullViewOf("alice", "since"), "main", "feature")
		if err != nil {
			t.Fatal(err)
		}
		changes, known, err := svc.ChangedSince(ctx, FullViewOf("alice", "since"), model.ReviewedCommit{SHA: reviewed}, "main", head.Hash.String(), stats.Files)
		if err != nil {
			t.Fatal(err)
		}
		var changed []string
		for _, c := range changes {
			switch {
			case c.Dropped:
				changed = append(changed, c.Path+" dropped")
			case c.ReviewedAs != c.Path:
				changed = append(changed, c.ReviewedAs+" > "+c.Path)
			default:
				changed = append(changed, c.Path)
			}
		}
		return changed, known
	}
	check := func(name string, reviewed plumbing.Hash, want ...string) {
		t.Helper()
		if got, known := since(reviewed.String()); !known || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: ChangedSince = %v, %v; want %v", name, got, known, want)
		}
	}
	tip := func() plumbing.Hash {
		t.Helper()
		head, err := work.Head()
		if err != nil {
			t.Fatal(err)
		}
		return head.Hash()
	}

	const shared = "2\n3\n4\n5\n6\n7\n8\n"
	renameDefaultToMain(t, work)
	commitFile(t, work, dir, "shared.txt", "1\n"+shared+"9\n", "init")
	commitFile(t, work, dir, "old.txt", "bye\n", "init")
	pushBranch(t, work, "main")
	createBranch(t, work, "feature")
	commitFile(t, work, dir, "a.txt", "a\n", "a")
	reviewed := commitFile(t, work, dir, "shared.txt", "1\n"+shared+"nine\n", "end")
	push("feature")
	check("nothing pushed", reviewed)

	commitFile(t, work, dir, "a.txt", "a2\n", "push")
	push("feature")
	check("push", reviewed, "a.txt")

	commitFile(t, work, dir, "a.txt", "a\n", "back")
	push("feature")
	check("reverted push", reviewed)

	beforeChmod := tip()
	if err := os.Chmod(filepath.Join(dir, "a.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	mergeByHand(t, work, dir, "a.txt", "a\n", beforeChmod)
	push("feature")
	check("mode change", beforeChmod, "a.txt")
	reviewed = tip()

	removeFile(t, work, "old.txt")
	push("feature")
	check("deleted file", reviewed, "old.txt")

	if err := os.Chmod(filepath.Join(dir, "a.txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	mergeByHand(t, work, dir, "a.txt", "a\n", tip())
	push("feature")
	reviewed = tip()
	removeFile(t, work, "a.txt")
	commitFile(t, work, dir, "renamed.txt", "a\n", "rename")
	push("feature")
	check("rename, with an older deletion", reviewed, "a.txt > renamed.txt")

	reviewed = tip()
	checkout(t, work, "main")
	commitFile(t, work, dir, "main.txt", "m\n", "main moves on")
	pushBranch(t, work, "main")
	createBranch(t, work, "restacked")
	removeFile(t, work, "old.txt")
	commitFile(t, work, dir, "renamed.txt", "a\n", "a")
	commitFile(t, work, dir, "shared.txt", "1\n"+shared+"nine\n", "end")
	push("restacked")
	check("restack", reviewed)

	reviewed = tip()
	checkout(t, work, "main")
	main := commitFile(t, work, dir, "shared.txt", "one\n"+shared+"9\n", "main edits the start")
	pushBranch(t, work, "main")
	checkout(t, work, "restacked")
	mergeByHand(t, work, dir, "shared.txt", "one\n"+shared+"nine\n", reviewed, main)
	push("restacked")
	check("update from base", reviewed, "shared.txt")

	for name, sha := range map[string]string{"unreadable": strings.Repeat("a", 40), "not recorded": ""} {
		if got, known := since(sha); known || got != nil {
			t.Errorf("%s: ChangedSince = %v, %v; want unknown", name, got, known)
		}
	}
}
