package testutil

import (
	"bytes"
	"io"
	"os"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

func InitBareRepo(t *testing.T, dir string) *gogit.Repository {
	t.Helper()
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatalf("init bare repo: %v", err)
	}
	cfg, err := repo.Config()
	if err != nil {
		t.Fatalf("bare repo config: %v", err)
	}
	// The push runs the real git-receive-pack, which otherwise ends with a
	// detached `git maintenance run --auto` that can still be repacking
	// objects/ when the test reads it or t.TempDir cleanup removes it.
	cfg.Raw.Section("receive").SetOption("autogc", "false")
	if err := repo.SetConfig(cfg); err != nil {
		t.Fatalf("set bare repo config: %v", err)
	}
	return repo
}

func WriteCommit(t *testing.T, st storer.EncodedObjectStorer, msg string, parents ...plumbing.Hash) plumbing.Hash {
	t.Helper()
	sig := object.Signature{Name: "Tester", Email: "tester@example.com", When: time.Unix(0, 0).UTC()}
	return WriteCommitBy(t, st, sig, msg, parents...)
}

func WriteCommitBy(t *testing.T, st storer.EncodedObjectStorer, sig object.Signature, msg string, parents ...plumbing.Hash) plumbing.Hash {
	t.Helper()
	tree := writeObject(t, st, &object.Tree{})
	return writeObject(t, st, &object.Commit{Author: sig, Committer: sig, Message: msg, TreeHash: tree, ParentHashes: parents})
}

// WriteTreeBomb commits depth trees that each hold the next one twice, which makes 2^depth paths of the one file.
func WriteTreeBomb(t *testing.T, st storer.EncodedObjectStorer, name, content string, depth int) plumbing.Hash {
	t.Helper()
	blob := st.NewEncodedObject()
	blob.SetType(plumbing.BlobObject)
	w, err := blob.Writer()
	if err != nil {
		t.Fatalf("blob writer: %v", err)
	}
	if _, err := io.WriteString(w, content); err != nil {
		t.Fatalf("write blob: %v", err)
	}
	h, err := st.SetEncodedObject(blob)
	if err != nil {
		t.Fatalf("store blob: %v", err)
	}
	tree := writeObject(t, st, &object.Tree{Entries: []object.TreeEntry{{Name: name, Mode: filemode.Regular, Hash: h}}})
	for range depth {
		tree = writeObject(t, st, &object.Tree{Entries: []object.TreeEntry{{Name: "l", Mode: filemode.Dir, Hash: tree}, {Name: "r", Mode: filemode.Dir, Hash: tree}}})
	}
	sig := object.Signature{Name: "Tester", Email: "tester@example.com", When: time.Unix(0, 0).UTC()}
	return writeObject(t, st, &object.Commit{Author: sig, Committer: sig, Message: "bomb", TreeHash: tree})
}

func PackAll(t *testing.T, st storer.EncodedObjectStorer) []byte {
	t.Helper()
	iter, err := st.IterEncodedObjects(plumbing.AnyObject)
	if err != nil {
		t.Fatalf("list objects: %v", err)
	}
	var hs []plumbing.Hash
	_ = iter.ForEach(func(o plumbing.EncodedObject) error {
		hs = append(hs, o.Hash())
		return nil
	})
	var pack bytes.Buffer
	if _, err := packfile.NewEncoder(&pack, st, false).Encode(hs, 0); err != nil {
		t.Fatalf("encode pack: %v", err)
	}
	return pack.Bytes()
}

func writeObject(t *testing.T, st storer.EncodedObjectStorer, o object.Object) plumbing.Hash {
	t.Helper()
	obj := st.NewEncodedObject()
	if err := o.Encode(obj); err != nil {
		t.Fatalf("encode object: %v", err)
	}
	h, err := st.SetEncodedObject(obj)
	if err != nil {
		t.Fatalf("store object: %v", err)
	}
	return h
}

// Lands a push on ref after commit has read the branch but before it moves it: it holds go-git's own lock on the loose
// ref file while commit runs, waits for commit to write a commit on top of from, then moves ref to to (itself a child
// of from) and lets commit finish.
func PushDuringCommit(t *testing.T, gitDir string, ref plumbing.ReferenceName, from, to plumbing.Hash, commit func()) {
	t.Helper()
	f, err := osfs.New(gitDir).OpenFile(ref.String(), os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("open %s: %v", ref, err)
	}
	defer func() { _ = f.Close() }()
	if err := f.Lock(); err != nil {
		t.Fatalf("lock %s: %v", ref, err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		commit()
	}()
	if !awaitChildCommit(gitDir, from, to, done) {
		t.Fatalf("commit wrote no commit on top of %s before finishing", from)
	}

	// Same length as the old hash, so an unlocked reader never sees a short file.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatalf("seek %s: %v", ref, err)
	}
	if _, err := f.Write([]byte(to.String() + "\n")); err != nil {
		t.Fatalf("move %s: %v", ref, err)
	}
	if err := f.Unlock(); err != nil {
		t.Fatalf("unlock %s: %v", ref, err)
	}
	<-done
}

func awaitChildCommit(gitDir string, parent, exclude plumbing.Hash, done <-chan struct{}) bool {
	deadline := time.After(10 * time.Second)
	for {
		if hasChildCommit(gitDir, parent, exclude) {
			return true
		}
		select {
		case <-done:
			return false
		case <-deadline:
			return false
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func hasChildCommit(gitDir string, parent, exclude plumbing.Hash) bool {
	repo, err := gogit.PlainOpen(gitDir)
	if err != nil {
		return false
	}
	iter, err := repo.CommitObjects()
	if err != nil {
		return false
	}
	found := false
	_ = iter.ForEach(func(c *object.Commit) error {
		if c.Hash != exclude && len(c.ParentHashes) > 0 && c.ParentHashes[0] == parent {
			found = true
			return storer.ErrStop
		}
		return nil
	})
	return found
}
