package service

import (
	"context"
	"errors"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	gogitdiff "github.com/go-git/go-git/v5/plumbing/format/diff"

	"github.com/mkappworks-dev/cloudzilla-app/internal/highlight"
)

var (
	// ErrDiffStale means the file at the ref is no longer the blob the diff was rendered from.
	ErrDiffStale = errors.New("file changed since the diff was rendered")
	// ErrLineRange means the requested lines are not all in the file.
	ErrLineRange = errors.New("line range outside the file")
)

// ContextLines returns lines from..to (1-based, inclusive) of path at ref as unchanged diff lines, each with its new
// line number and its old one, new minus delta. blob is the file's hash on the diff's new side; a different file at ref
// is ErrDiffStale, so expanding a diff whose branch moved on never shows lines from another version.
func (s *CodeService) ContextLines(ctx context.Context, owner, repoName, ref, path, blob string, from, to, delta int) ([]DiffLine, error) {
	if from < 1 || to < from {
		return nil, ErrLineRange
	}
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return nil, err
	}
	commit, _, err := resolveRef(repo, ref)
	if err != nil {
		return nil, err
	}
	file, err := commit.File(path)
	if err != nil {
		return nil, err
	}
	if file.Hash != plumbing.NewHash(blob) {
		return nil, ErrDiffStale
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
		if html := highlight.LinesWithin(highlight.NewBudget(diffHighlightBytes, diffHighlightTime), path, src); html != nil {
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
