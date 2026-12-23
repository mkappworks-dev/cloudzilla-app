package service

import (
	"context"
	"slices"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// RangeDiff is what a pull request's commits after from, up to and including to, changed. whole is the pull request's
// diff at to. A file only the base changed is left out: no commit of the range touched it.
func (s *CodeService) RangeDiff(ctx context.Context, owner, repoName, base, from, to string, whole *PRDiffResult) (*PRDiffResult, error) {
	paths := make([]DiffPaths, len(whole.Files))
	for i, f := range whole.Files {
		paths[i] = DiffPaths{Old: f.OldPath, New: f.DisplayPath()}
	}
	start := model.ReviewedCommit{SHA: from}
	changed, known, err := s.ChangedSince(ctx, owner, repoName, start, base, to, paths)
	if err != nil {
		return nil, err
	}
	if !known {
		return nil, errReviewUnreadable
	}
	diff, err := s.DiffSince(ctx, owner, repoName, start, base, to, whole.Files, changed)
	if err != nil {
		return nil, err
	}
	diff.Files = slices.DeleteFunc(diff.Files, func(f FileDiff) bool { return f.Since.Base == BaseOnly })
	return diff, nil
}
