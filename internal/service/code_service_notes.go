package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

const (
	notesRef     = plumbing.ReferenceName("refs/notes/commits")
	maxNoteBytes = 64 << 10
	// A note is cut between lines if that drops no more than this, and in the middle of a line otherwise.
	maxNoteLineLost = 1 << 10
	// What the folders on the way to one note may hold together. Git splits a large folder of notes by itself.
	maxNoteFolderBytes = 8 << 20
	// A packed object is read whole into memory before its first byte comes out.
	maxNoteObjectBytes = 8 << 20
)

var errNotesTooLarge = errors.New("the notes folders are too large to go through")

type CommitNote struct {
	Text   string
	Binary bool
	// Cut says that Text is only the start, or nothing at all for a note too large to read.
	Cut bool
}

// note is for a commit that the view was found to see. It reads past the view, which would list every ref to find this
// one. A note that can't be read must not fail the page of its commit.
func (s *CodeService) note(ctx context.Context, v RefView, commit plumbing.Hash) *CommitNote {
	repo, err := s.openRepo(ctx, v.owner(), v.name())
	if err == nil {
		var n *CommitNote
		if n, err = readNote(repo.Storer, commit); err == nil {
			return n
		}
	}
	slog.WarnContext(ctx, "commit note: read failed", "owner", v.owner(), "repo", v.name(), "commit", commit, "error", err)
	return nil
}

func readNote(st storer.Storer, commit plumbing.Hash) (*CommitNote, error) {
	ref, err := st.Reference(notesRef)
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tip, err := object.GetCommit(st, ref.Hash())
	if err != nil {
		return nil, fmt.Errorf("tip %s: %w", ref.Hash(), err)
	}
	blob, err := findNote(st, tip.TreeHash, commit.String())
	if err != nil || blob.IsZero() {
		return nil, err
	}
	return noteText(st, blob)
}

// findNote follows the folders that Git names after the first two digits of what is left of the commit's SHA.
func findNote(st storer.EncodedObjectStorer, folder plumbing.Hash, left string) (plumbing.Hash, error) {
	for room := int64(maxNoteFolderBytes); ; {
		size, err := objectSize(st, folder)
		if err != nil {
			return plumbing.ZeroHash, fmt.Errorf("folder %s: %w", folder, err)
		}
		if room -= size; room < 0 {
			return plumbing.ZeroHash, errNotesTooLarge
		}
		tree, err := object.GetTree(st, folder)
		if err != nil {
			return plumbing.ZeroHash, fmt.Errorf("folder %s: %w", folder, err)
		}
		if i := slices.IndexFunc(tree.Entries, func(e object.TreeEntry) bool { return e.Name == left && e.Mode.IsFile() }); i >= 0 {
			return tree.Entries[i].Hash, nil
		}
		if len(left) <= 2 {
			return plumbing.ZeroHash, nil
		}
		i := slices.IndexFunc(tree.Entries, func(e object.TreeEntry) bool { return e.Name == left[:2] && e.Mode == filemode.Dir })
		if i < 0 {
			return plumbing.ZeroHash, nil
		}
		folder, left = tree.Entries[i].Hash, left[2:]
	}
}

func noteText(st storer.EncodedObjectStorer, h plumbing.Hash) (*CommitNote, error) {
	size, err := objectSize(st, h)
	if err != nil {
		return nil, fmt.Errorf("note %s: %w", h, err)
	}
	if size > maxNoteObjectBytes {
		return &CommitNote{Cut: true}, nil
	}
	blob, err := object.GetBlob(st, h)
	if err != nil {
		return nil, fmt.Errorf("note %s: %w", h, err)
	}
	src, err := blob.Reader()
	if err != nil {
		return nil, fmt.Errorf("note %s: %w", h, err)
	}
	defer func() { _ = src.Close() }()
	text, err := io.ReadAll(io.LimitReader(src, maxNoteBytes+1))
	if err != nil {
		return nil, fmt.Errorf("note %s: %w", h, err)
	}
	if bytes.IndexByte(text, 0) >= 0 {
		return &CommitNote{Binary: true}, nil
	}
	n := &CommitNote{Cut: len(text) > maxNoteBytes}
	if n.Cut {
		end := maxNoteBytes
		for end > maxNoteBytes-utf8.UTFMax && !utf8.RuneStart(text[end]) {
			end--
		}
		if line := bytes.LastIndexByte(text[:end], '\n'); line >= maxNoteBytes-maxNoteLineLost {
			end = line
		}
		text = text[:end]
	}
	n.Text = strings.TrimRight(strings.ToValidUTF8(string(text), "\uFFFD"), " \t\r\n")
	if n.Text == "" && !n.Cut {
		return nil, nil
	}
	return n, nil
}
