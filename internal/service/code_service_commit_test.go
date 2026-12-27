package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

func TestGetCommit_ListsPureRenameAndModeOnlyChange(t *testing.T) {
	root := t.TempDir()
	repo, err := gogit.PlainInit(filepath.Join(root, "o", "r.git"), true)
	if err != nil {
		t.Fatal(err)
	}
	store := func(o interface {
		Encode(plumbing.EncodedObject) error
	}) plumbing.Hash {
		obj := repo.Storer.NewEncodedObject()
		if err := o.Encode(obj); err != nil {
			t.Fatal(err)
		}
		h, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	blob := func(s string) plumbing.Hash {
		obj := repo.Storer.NewEncodedObject()
		obj.SetType(plumbing.BlobObject)
		w, _ := obj.Writer()
		_, _ = w.Write([]byte(s))
		_ = w.Close()
		h, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	doc, script := blob("a guide\nthat moves\n"), blob("#!/bin/sh\n")
	sig := object.Signature{Name: "T", Email: "t@example.com", When: time.Unix(1_700_000_000, 0).UTC()}
	before := store(&object.Tree{Entries: []object.TreeEntry{
		{Name: "old.md", Mode: 0o100644, Hash: doc},
		{Name: "run.sh", Mode: 0o100644, Hash: script},
	}})
	after := store(&object.Tree{Entries: []object.TreeEntry{
		{Name: "new.md", Mode: 0o100644, Hash: doc},
		{Name: "run.sh", Mode: 0o100755, Hash: script},
	}})
	parent := store(&object.Commit{Author: sig, Committer: sig, Message: "one\n", TreeHash: before})
	child := store(&object.Commit{Author: sig, Committer: sig, Message: "two\n", TreeHash: after, ParentHashes: []plumbing.Hash{parent}})

	d, err := NewCodeService(czconfig.GitConfig{ReposRoot: root}).GetCommit(context.Background(), FullViewOf("o", "r"), child.String())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]FileDiff{}
	for _, f := range d.Files {
		got[f.OldPath+" -> "+f.NewPath] = f
	}
	if len(d.Files) != 2 {
		t.Fatalf("got %d files %v, want a rename and a mode change", len(d.Files), got)
	}
	if f, ok := got["old.md -> new.md"]; !ok || f.IsNew || f.IsDelete || f.Added+f.Deleted != 0 {
		t.Errorf("pure rename: %+v (present %v)", f, ok)
	}
	if f, ok := got["run.sh -> run.sh"]; !ok || f.Added+f.Deleted != 0 {
		t.Errorf("mode-only change: %+v (present %v)", f, ok)
	}
}
