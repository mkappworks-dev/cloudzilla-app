package service

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"
)

const notedCommit = "ab12cd34ef56ab12cd34ef56ab12cd34ef56ab12"

func notesStore(t *testing.T, files map[string]string) *memory.Storage {
	t.Helper()
	st := memory.NewStorage()
	setNotes(t, st, treeOf(t, st, files))
	return st
}

func setNotes(t *testing.T, st *memory.Storage, tree plumbing.Hash) {
	t.Helper()
	tip := putObject(t, st, &object.Commit{Message: "Notes added", TreeHash: tree})
	if err := st.SetReference(plumbing.NewHashReference(notesRef, tip)); err != nil {
		t.Fatal(err)
	}
}

func TestReadNote(t *testing.T) {
	t.Parallel()
	c := notedCommit
	long := strings.Repeat("0123456789abcde\n", 5_000)
	for name, tc := range map[string]struct {
		files map[string]string
		want  *CommitNote
	}{
		"flat":              {map[string]string{c: "seen\n\n"}, &CommitNote{Text: "seen"}},
		"one folder":        {map[string]string{c[:2] + "/" + c[2:]: "seen"}, &CommitNote{Text: "seen"}},
		"two folders":       {map[string]string{c[:2] + "/" + c[2:4] + "/" + c[4:]: "seen"}, &CommitNote{Text: "seen"}},
		"another commit's":  {map[string]string{"ab99" + c[4:]: "other", "ab/99" + c[4:]: "other"}, nil},
		"blank":             {map[string]string{c: " \n"}, nil},
		"binary":            {map[string]string{c: "a\x00b"}, &CommitNote{Binary: true}},
		"invalid UTF-8":     {map[string]string{c: "caf\xe9"}, &CommitNote{Text: "caf\uFFFD"}},
		"cut at a line":     {map[string]string{c: "x" + long}, &CommitNote{Text: strings.TrimSuffix(("x" + long)[:maxNoteBytes-15], "\n"), Cut: true}},
		"cut without lines": {map[string]string{c: strings.Repeat("x", maxNoteBytes+1)}, &CommitNote{Text: strings.Repeat("x", maxNoteBytes), Cut: true}},
		"early newline":     {map[string]string{c: "a\n" + strings.Repeat("x", maxNoteBytes)}, &CommitNote{Text: "a\n" + strings.Repeat("x", maxNoteBytes-2), Cut: true}},
		"cut in a letter":   {map[string]string{c: strings.Repeat("x", maxNoteBytes-1) + "éé"}, &CommitNote{Text: strings.Repeat("x", maxNoteBytes-1), Cut: true}},
		"just short enough": {map[string]string{c: strings.Repeat("x", maxNoteBytes)}, &CommitNote{Text: strings.Repeat("x", maxNoteBytes)}},
		"too large to read": {map[string]string{c: strings.Repeat("x", maxNoteObjectBytes+1)}, &CommitNote{Cut: true}},
	} {
		got, err := readNote(notesStore(t, tc.files), plumbing.NewHash(c))
		switch {
		case err != nil:
			t.Errorf("%s: %v", name, err)
		case (got == nil) != (tc.want == nil), got != nil && *got != *tc.want:
			t.Errorf("%s: got %.80v, want %.80v", name, got, tc.want)
		}
	}
}

func TestReadNote_BrokenNotes(t *testing.T) {
	t.Parallel()
	if n, err := readNote(memory.NewStorage(), plumbing.NewHash(notedCommit)); n != nil || err != nil {
		t.Errorf("without notes: got %v, %v", n, err)
	}

	gone := memory.NewStorage()
	setNotes(t, gone, plumbing.NewHash("1111111111111111111111111111111111111111"))

	wide := memory.NewStorage()
	tree, filler := &object.Tree{}, strings.Repeat("x", 4_000)
	blob := putBlob(t, wide, "n")
	tree.Entries = append(tree.Entries, object.TreeEntry{Name: notedCommit, Mode: 0o100644, Hash: blob})
	for i := range maxNoteFolderBytes/4_000 + 1 {
		tree.Entries = append(tree.Entries, object.TreeEntry{Name: "b" + string(rune('a'+i%26)) + strings.Repeat("y", i/26) + filler, Mode: 0o100644, Hash: blob})
	}
	sort.Sort(object.TreeEntrySorter(tree.Entries))
	setNotes(t, wide, putObject(t, wide, tree))

	notACommit := memory.NewStorage()
	if err := notACommit.SetReference(plumbing.NewHashReference(notesRef, putBlob(t, notACommit, "x"))); err != nil {
		t.Fatal(err)
	}

	for name, st := range map[string]*memory.Storage{"missing folder": gone, "folder too large": wide, "tip is no commit": notACommit} {
		if n, err := readNote(st, plumbing.NewHash(notedCommit)); n != nil || err == nil {
			t.Errorf("%s: got %v, %v; want an error to log", name, n, err)
		}
	}
}

func TestGetVerifiedCommit_BrokenNotesDontFailIt(t *testing.T) {
	t.Parallel()
	r := newPullRepo(t)
	r.commit(t, "main", "a.txt", "one\n")
	head := headOf(t, r, "main")
	for _, tree := range []struct {
		hash plumbing.Hash
		want bool
	}{{treeOf(t, r.repo.Storer, map[string]string{head: "seen"}), true}, {plumbing.NewHash(notedCommit), false}} {
		tip := putObject(t, r.repo.Storer, &object.Commit{Message: "Notes", TreeHash: tree.hash})
		if err := r.repo.Storer.SetReference(plumbing.NewHashReference(notesRef, tip)); err != nil {
			t.Fatal(err)
		}
		c, err := r.svc.GetVerifiedCommit(context.Background(), FullViewOf("alice", "pulls"), head)
		if err != nil {
			t.Fatal(err)
		}
		if (c.Note != nil) != tree.want {
			t.Errorf("note %v, want one: %v", c.Note, tree.want)
		}
	}
}
