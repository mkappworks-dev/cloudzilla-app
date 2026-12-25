package service

import (
	"context"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (s *ActionSourceService) ResolveForTest(ctx context.Context, repo *model.Repository, sha string, forkAuthor *int64, lim workflow.Limits, file, content string) (*workflow.Workflow, []workflow.Error) {
	r := s.resolver(ctx, sourceCaller{repo: repo, commits: repo, sha: sha, forkAuthor: forkAuthor})
	return workflow.ParseWithUses(file, []byte(content), lim, r)
}
