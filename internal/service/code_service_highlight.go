package service

import (
	"context"
	"html/template"
	"io"
	"log/slog"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/highlight"
)

const (
	diffHighlightBytes = 4 << 20
	diffHighlightTime  = 2 * time.Second
)

// HighlightDiffs fills DiffLine.HTML for files. It highlights each side's
// whole blob, since a hunk can begin inside a block comment or string.
func (s *CodeService) HighlightDiffs(ctx context.Context, v RefView, files []FileDiff) {
	repo, err := s.openView(ctx, v)
	if err != nil {
		slog.Warn("highlight diffs: open repo failed", "owner", v.owner(), "repo", v.name(), "error", err)
		return
	}
	highlightDiffsIn(repo, files)
}

func highlightDiffsIn(repo *gogit.Repository, files []FileDiff) {
	highlightWithin(highlight.NewBudget(diffHighlightBytes, diffHighlightTime), repo, files)
}

func highlightWithin(budget *highlight.Budget, repo *gogit.Repository, files []FileDiff) {
	for _, i := range UnmarkedFirst(files) {
		if budget.Over() {
			return
		}
		f := &files[i]
		if f.IsBinary || len(f.Hunks) == 0 {
			continue
		}
		oldSide := highlightText(budget, f.Language, f.OldPath, f.oldText)
		if f.oldText == "" {
			oldSide = highlightBlob(repo, budget, f.Language, f.OldPath, f.OldBlob)
		}
		newSide := highlightBlob(repo, budget, f.Language, f.NewPath, f.NewBlob)
		for h := range f.Hunks {
			for l := range f.Hunks[h].Lines {
				line := &f.Hunks[h].Lines[l]
				if line.Type == "del" {
					line.HTML = oldSide.at(line.OldNum, line.Content)
				} else {
					line.HTML = newSide.at(line.NewNum, line.Content)
				}
			}
		}
	}
}

type highlightedBlob struct {
	src  []string
	html []template.HTML
}

// at returns line num's HTML only when the blob's line is text, so a diff
// that disagrees with the blob renders plain rather than showing other code.
func (b highlightedBlob) at(num int, text string) template.HTML {
	if num < 1 || num > len(b.html) || b.src[num-1] != text {
		return ""
	}
	return b.html[num-1]
}

func highlightBlob(repo *gogit.Repository, budget *highlight.Budget, lang, path string, hash plumbing.Hash) highlightedBlob {
	if hash.IsZero() {
		return highlightedBlob{}
	}
	blob, err := repo.BlobObject(hash)
	if err != nil {
		slog.Warn("highlight diffs: read blob failed", "path", path, "blob", hash, "error", err)
		return highlightedBlob{}
	}
	if blob.Size > highlight.MaxBytes {
		return highlightedBlob{}
	}
	r, err := blob.Reader()
	if err != nil {
		slog.Warn("highlight diffs: open blob failed", "path", path, "blob", hash, "error", err)
		return highlightedBlob{}
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(r)
	if err != nil {
		slog.Warn("highlight diffs: read blob failed", "path", path, "blob", hash, "error", err)
		return highlightedBlob{}
	}
	return highlightText(budget, lang, path, string(data))
}

func highlightText(budget *highlight.Budget, lang, path, src string) highlightedBlob {
	if src == "" || len(src) > highlight.MaxBytes {
		return highlightedBlob{}
	}
	html := highlight.LinesWithin(budget, lang, path, src)
	if html == nil {
		return highlightedBlob{}
	}
	return highlightedBlob{src: strings.Split(src, "\n"), html: html}
}
