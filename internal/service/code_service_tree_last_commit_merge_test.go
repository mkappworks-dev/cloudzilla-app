package service

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

// putFiles stores the tree for files (path → content), nesting directories as needed.
func putFiles(t *testing.T, st storer.EncodedObjectStorer, files map[string]string) plumbing.Hash {
	t.Helper()
	var entries []object.TreeEntry
	subdirs := map[string]map[string]string{}
	for p, body := range files {
		dir, rest, nested := strings.Cut(p, "/")
		if nested {
			if subdirs[dir] == nil {
				subdirs[dir] = map[string]string{}
			}
			subdirs[dir][rest] = body
			continue
		}
		obj := st.NewEncodedObject()
		obj.SetType(plumbing.BlobObject)
		w, _ := obj.Writer()
		_, _ = w.Write([]byte(body))
		_ = w.Close()
		h, err := st.SetEncodedObject(obj)
		if err != nil {
			t.Fatalf("store blob: %v", err)
		}
		entries = append(entries, object.TreeEntry{Name: dir, Mode: filemode.Regular, Hash: h})
	}
	for dir, sub := range subdirs {
		entries = append(entries, object.TreeEntry{Name: dir, Mode: filemode.Dir, Hash: putFiles(t, st, sub)})
	}
	sort.Sort(object.TreeEntrySorter(entries))
	obj := st.NewEncodedObject()
	if err := (&object.Tree{Entries: entries}).Encode(obj); err != nil {
		t.Fatalf("encode tree: %v", err)
	}
	h, err := st.SetEncodedObject(obj)
	if err != nil {
		t.Fatalf("store tree: %v", err)
	}
	return h
}

// A commit straight after a merge touches only what it changes: the merge's own
// parents carry everything else, as `git log -1 -- <path>` follows them.
func TestLastCommitTouching_AfterAMerge(t *testing.T) {
	root := t.TempDir()
	gitDir := filepath.Join(root, "alice", "demo.git")
	repo, err := gogit.PlainInit(gitDir, true)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 4, 1, 9, 0, 0, 0, time.UTC)
	commit := func(msg string, hours int, files map[string]string, parents ...plumbing.Hash) plumbing.Hash {
		sig := object.Signature{Name: "Tester", Email: "tester@example.com", When: base.Add(time.Duration(hours) * time.Hour)}
		c := &object.Commit{Author: sig, Committer: sig, Message: msg, TreeHash: putFiles(t, repo.Storer, files), ParentHashes: parents}
		obj := repo.Storer.NewEncodedObject()
		if err := c.Encode(obj); err != nil {
			t.Fatal(err)
		}
		h, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}

	initial := commit("Initial commit", 0, map[string]string{".gitignore": "bin\n", "src/record.ts": "v1\n", "package.json": "{}\n"})
	feature := commit("Edit record", 3, map[string]string{".gitignore": "bin\n", "src/record.ts": "v2\n", "package.json": "{}\n"}, initial)
	docs := commit("Add readme", 2, map[string]string{".gitignore": "bin\n", "src/record.ts": "v1\n", "package.json": "{}\n", "README.md": "hi\n"}, initial)
	merge := commit("Merge feature", 4, map[string]string{".gitignore": "bin\n", "src/record.ts": "v2\n", "package.json": "{}\n", "README.md": "hi\n"}, docs, feature)
	head := commit("Add merge record helper", 5, map[string]string{".gitignore": "bin\n", "src/record.ts": "v3\n", "package.json": "{}\n", "README.md": "hi\n"}, merge)

	if err := repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName("main"), head)); err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName("main"))); err != nil {
		t.Fatal(err)
	}
	svc := NewCodeService(czconfig.GitConfig{ReposRoot: root})
	ctx := context.Background()

	want := map[string]plumbing.Hash{
		".gitignore":    initial,
		"package.json":  initial,
		"README.md":     docs,
		"src/record.ts": head,
		"src":           head,
	}
	for path, wantHash := range want {
		got, err := svc.LastCommitForPath(ctx, "alice", "demo", "main", path)
		if err != nil || got == nil {
			t.Fatalf("LastCommitForPath(%s) = %v, %v", path, got, err)
		}
		if got.Hash != wantHash {
			t.Errorf("LastCommitForPath(%s) = %q, want %q", path, got.Message, commitMessage(t, repo, wantHash))
		}
	}

	// At the merge, src/record.ts matches the feature parent, so that commit made it.
	got, err := svc.LastCommitForPath(ctx, "alice", "demo", merge.String(), "src/record.ts")
	if err != nil || got == nil || got.Hash != feature {
		t.Errorf("record.ts at the merge = %v, %v; want %s", got, err, feature)
	}

	entries, err := svc.ListEntriesWithLastCommit(ctx, testRepo(1, "alice"), "main", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if got, want := e.LastCommit.SHA, want[e.Path].String(); got != want {
			t.Errorf("tree entry %s last commit = %s, want %s", e.Path, got, want)
		}
	}
}

func commitMessage(t *testing.T, repo *gogit.Repository, h plumbing.Hash) string {
	t.Helper()
	return commitOf(t, repo, h).Message
}
