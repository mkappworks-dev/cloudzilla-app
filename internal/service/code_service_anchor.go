package service

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mkappworks-dev/cloudzilla-app/internal/highlight"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// maxAnchorBlobBytes bounds a file re-anchoring will read; a thread on a bigger one goes Outdated rather than costing
// a diff on every Files tab load.
const maxAnchorBlobBytes = 2 << 20

// PullAnchorBlob returns the blob of path that line numbers on side refer to: the head's for "right", the merge
// base's for "left". It is empty when the file isn't on that side.
func (s *CodeService) PullAnchorBlob(ctx context.Context, owner, repoName string, pr *model.PullRequest, path, side string) (string, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return "", err
	}
	head, _, err := resolveRef(repo, pr.HeadRef())
	if err != nil {
		return "", err
	}
	from := head
	if side == "left" {
		base, _, err := resolveRef(repo, pr.BaseBranch)
		if err != nil {
			return "", err
		}
		if from, err = pullBaseCommit(repo, base, head); err != nil {
			return "", err
		}
	}
	f, err := from.File(path)
	if errors.Is(err, object.ErrFileNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return f.Hash.String(), nil
}

// CommitFileBlob returns the blob of path in a commit, "" when either is missing.
func (s *CodeService) CommitFileBlob(ctx context.Context, owner, repoName, sha, path string) (string, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil || !plumbing.IsHash(sha) {
		return "", err
	}
	commit, err := repo.CommitObject(plumbing.NewHash(sha))
	if errors.Is(err, plumbing.ErrObjectNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	f, err := commit.File(path)
	if errors.Is(err, object.ErrFileNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return f.Hash.String(), nil
}

func (s *CodeService) BlobText(ctx context.Context, owner, repoName, sha string) (string, error) {
	repo, err := s.openRepo(ctx, owner, repoName)
	if err != nil {
		return "", err
	}
	blob, err := repo.BlobObject(plumbing.NewHash(sha))
	if err != nil {
		return "", err
	}
	if blob.Size > maxAnchorBlobBytes {
		return "", fmt.Errorf("blob %s is too large to re-anchor", sha)
	}
	r, err := blob.Reader()
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(r)
	return string(data), err
}

type SnippetLine struct {
	Num  int
	Text string
	HTML template.HTML
}

const (
	snippetContextLines = 3
	maxSnippetLines     = 12
)

func (s *CodeService) ThreadSnippets(ctx context.Context, owner, repoName string, pr *model.PullRequest, threads []model.PullReviewThread) map[int64][]SnippetLine {
	type file struct {
		lines []string
		html  []template.HTML
	}
	budget := highlight.NewBudget(diffHighlightBytes, diffHighlightTime)
	files := map[string]file{}
	out := map[int64][]SnippetLine{}
	for _, t := range threads {
		blobSHA := t.AnchorBlob
		if blobSHA == "" {
			blobSHA, _ = s.PullAnchorBlob(ctx, owner, repoName, pr, t.Path, t.DiffSide)
		}
		key := blobSHA + ":" + t.Path
		f, read := files[key]
		if !read {
			if text, err := s.BlobText(ctx, owner, repoName, blobSHA); err == nil {
				f.lines = splitLines(text)
				if len(text) <= highlight.MaxBytes {
					f.html = highlight.LinesWithin(budget, t.Path, text)
				}
			}
			files[key] = f
		}
		if t.Line < 1 || t.Line > len(f.lines) {
			continue
		}
		first := max(t.StartLine, t.Line-maxSnippetLines+1)
		if t.StartLine == 0 {
			first = max(1, t.Line-snippetContextLines)
		}
		for n := first; n <= t.Line; n++ {
			l := SnippetLine{Num: n, Text: f.lines[n-1]}
			if n <= len(f.html) {
				l.HTML = f.html[n-1]
			}
			out[t.ID] = append(out[t.ID], l)
		}
	}
	return out
}
