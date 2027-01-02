package service

import (
	"context"
	"errors"
	"strings"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	gogitdiff "github.com/go-git/go-git/v5/plumbing/format/diff"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/highlight"
)

var (
	ErrDiffStale = errors.New("file changed since the diff was rendered")
	ErrLineRange = errors.New("line range outside the file")
)

// ContextLines returns lines from..to (1-based, inclusive) of path at ref as unchanged diff lines, each with its new
// line number and its old one, new minus delta. blob is the file's hash on the diff's new side; a different file at ref
// is ErrDiffStale, so expanding a diff whose branch moved on never shows lines from another version. A file too large for
// a diff is ErrDiffTooLarge. lang is the FileDiff's Language, because the attributes at ref may differ from those of the
// diff. ctx must come from HoldDiffSlot.
func (s *CodeService) ContextLines(ctx context.Context, v RefView, ref, path, blob, lang string, from, to, delta int) ([]DiffLine, error) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	commit, _, err := v.resolve(ctx, repo, ref)
	if err != nil {
		return nil, err
	}
	return contextLines(ctx, repo, commit, path, blob, lang, from, to, delta)
}

// CommitContextLines is ContextLines at a full commit SHA, never at a branch or tag of that name.
func (s *CodeService) CommitContextLines(ctx context.Context, v RefView, sha, path, blob, lang string, from, to, delta int) ([]DiffLine, error) {
	if !plumbing.IsHash(sha) {
		return nil, plumbing.ErrObjectNotFound
	}
	repo, err := s.openView(ctx, v)
	if err != nil {
		return nil, err
	}
	commit, err := v.commitAt(ctx, repo, sha)
	if err != nil {
		return nil, err
	}
	return contextLines(ctx, repo, commit, path, blob, lang, from, to, delta)
}

func contextLines(ctx context.Context, repo *gogit.Repository, commit *object.Commit, path, blob, lang string, from, to, delta int) ([]DiffLine, error) {
	if from < 1 || to < from {
		return nil, ErrLineRange
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, err
	}
	entry, err := tree.FindEntry(path)
	if err != nil {
		return nil, err
	}
	if entry.Hash != plumbing.NewHash(blob) {
		return nil, ErrDiffStale
	}
	size, err := repo.Storer.EncodedObjectSize(entry.Hash)
	if err != nil {
		return nil, err
	}
	if size > maxDiffFileBytes {
		return nil, ErrDiffTooLarge
	}
	if size > smallDiffBytes {
		if err := takeDiffSlot(ctx); err != nil {
			return nil, err
		}
	}
	file, err := tree.TreeEntryFile(entry)
	if err != nil {
		return nil, err
	}
	src, err := file.Contents()
	if err != nil {
		return nil, err
	}
	lines := strings.Split(src, "\n")
	// The newline ending the last line isn't a line of its own, as in buildHunks.
	if n := len(lines); n > 1 && lines[n-1] == "" {
		lines = lines[:n-1]
	}
	if to > len(lines) {
		return nil, ErrLineRange
	}

	hl := highlightedBlob{src: lines}
	if file.Size <= highlight.MaxBytes {
		if html := highlight.LinesWithin(highlight.NewBudget(diffHighlightBytes, diffHighlightTime), lang, path, src); html != nil {
			hl = highlightedBlob{src: strings.Split(src, "\n"), html: html}
		}
	}

	out := make([]DiffLine, 0, to-from+1)
	for n := from; n <= to; n++ {
		out = append(out, DiffLine{Type: "ctx", Content: lines[n-1], OldNum: n - delta, NewNum: n, HTML: hl.at(n, lines[n-1])})
	}
	return out, nil
}

// newLineCount is the number of lines buildHunks numbers on the new side of chunks.
func newLineCount(chunks []gogitdiff.Chunk) int {
	n := 0
	for _, c := range chunks {
		if c.Type() != gogitdiff.Delete {
			n += len(chunkLines(c))
		}
	}
	return n
}
