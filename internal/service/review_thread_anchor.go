package service

import (
	"context"
	"errors"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"

	"github.com/sergi/go-diff/diffmatchpatch"
)

// line is 1-based. It reports false when the line was changed or removed, or never existed.
func ReanchorLine(line int, anchored, current string) (int, bool) {
	oldLines, newLines := splitLines(anchored), splitLines(current)
	if line < 1 || line > len(oldLines) {
		return 0, false
	}
	dmp := diffmatchpatch.New()
	a, b, _ := dmp.DiffLinesToChars(joinLines(oldLines), joinLines(newLines))
	oldAt, newAt := 0, 0
	for _, d := range dmp.DiffMain(a, b, false) {
		n := len([]rune(d.Text))
		switch d.Type {
		case diffmatchpatch.DiffEqual:
			if line <= oldAt+n {
				return newAt + line - oldAt, true
			}
			oldAt += n
			newAt += n
		case diffmatchpatch.DiffDelete:
			if line <= oldAt+n {
				return 0, false
			}
			oldAt += n
		case diffmatchpatch.DiffInsert:
			newAt += n
		}
	}
	return 0, false
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// joinLines ends every line with a newline so a file's missing final newline doesn't make its last line differ.
func joinLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

var (
	ErrThreadOutdated = errors.New("thread is outdated")
	ErrThreadStale    = errors.New("thread was anchored to an older version of the file")
)

// CheckApplicable reports ErrThreadOutdated or ErrThreadStale unless the thread's line numbers refer to the head's
// current file, which is what a suggestion edits.
func (s *PullLineCommentService) CheckApplicable(ctx context.Context, owner, repoName string, pr *model.PullRequest, threadID, viewerID int64) error {
	t, err := s.threads.GetByID(ctx, threadID, viewerID)
	if err != nil {
		return err
	}
	if t.OutdatedAt != nil {
		return ErrThreadOutdated
	}
	blob, err := s.code.PullAnchorBlob(ctx, owner, repoName, pr, t.Path, "right")
	if err != nil {
		return err
	}
	if blob == "" || blob != t.AnchorBlob {
		return ErrThreadStale
	}
	return nil
}

// Every thread is brought up to date, whoever's comments it holds, but only those viewerID may see are returned, even
// when a thread could not be moved. A thread follows its line into the new blob or goes Outdated; one on a file no
// longer in the diff goes Outdated; one with no anchor yet takes the current blob where it is. Outdated threads stay
// so.
func (s *PullLineCommentService) Reanchor(ctx context.Context, owner, repoName string, pr *model.PullRequest, files []FileDiff, viewerID int64) ([]model.PullReviewThread, error) {
	if pr.State != model.PRStateOpen {
		return s.threads.ListByPull(ctx, pr.ID, viewerID)
	}
	threads, err := s.threads.ListAllByPull(ctx, pr.ID)
	if err != nil {
		return nil, err
	}
	visible := func(cause error) ([]model.PullReviewThread, error) {
		list, err := s.threads.ListByPull(ctx, pr.ID, viewerID)
		if cause != nil {
			return list, cause
		}
		return list, err
	}
	byPath := map[string]FileDiff{}
	for _, f := range files {
		byPath[f.DisplayPath()] = f
	}
	for _, t := range threads {
		if t.OutdatedAt != nil {
			continue
		}
		if _, err := s.reanchorThread(ctx, owner, repoName, t, byPath); err != nil {
			return visible(err)
		}
	}
	return visible(nil)
}

func (s *PullLineCommentService) reanchorThread(ctx context.Context, owner, repoName string, t model.PullReviewThread, byPath map[string]FileDiff) (bool, error) {
	f, inDiff := byPath[t.Path]
	cur := f.NewBlob
	if t.DiffSide == "left" {
		cur = f.OldBlob
	}
	if !inDiff || cur.IsZero() {
		return s.threads.MarkOutdated(ctx, t.ID, t.AnchorBlob)
	}
	curBlob := cur.String()
	if t.AnchorBlob == curBlob {
		return false, nil
	}
	if t.AnchorBlob == "" {
		return s.threads.Reanchor(ctx, t.ID, "", curBlob, t.Line)
	}
	line, ok := s.followLine(ctx, owner, repoName, t, curBlob)
	if !ok {
		return s.threads.MarkOutdated(ctx, t.ID, t.AnchorBlob)
	}
	return s.threads.Reanchor(ctx, t.ID, t.AnchorBlob, curBlob, line)
}

// A blob that can't be read counts as the line being lost.
func (s *PullLineCommentService) followLine(ctx context.Context, owner, repoName string, t model.PullReviewThread, curBlob string) (int, bool) {
	anchored, err := s.code.BlobText(ctx, owner, repoName, t.AnchorBlob)
	if err != nil {
		return 0, false
	}
	current, err := s.code.BlobText(ctx, owner, repoName, curBlob)
	if err != nil {
		return 0, false
	}
	return ReanchorLine(t.Line, anchored, current)
}
