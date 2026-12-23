package service

import (
	"context"
	"errors"

	"github.com/go-git/go-git/v5/plumbing"
)

var ErrRebaseMergeCommit = errors.New("cannot rebase: the pull request contains a merge commit; use a merge commit or squash instead")

// Authors and messages are kept; the committer is the instance, which signs each commit. A conflict in any commit, or a
// merge commit in the range, writes no ref.
func (s *CodeService) RebaseMergePullRequest(ctx context.Context, owner, repoName, base, head string, headHash plumbing.Hash) (plumbing.Hash, error) {
	return s.mergeInto(ctx, owner, repoName, base, head, headHash, mergeSpec{strategy: "rebase"})
}
