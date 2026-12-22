package service

import (
	"context"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func (s *RepoService) WithLFS(lfs *store.LFSStore) *RepoService {
	s.lfs = lfs
	return s
}

func (s *RepoService) checkLFSCopy(ctx context.Context, repoID int64, o QuotaOwner) error {
	if s.lfs == nil {
		return nil
	}
	objects, err := s.lfs.AllLinked(ctx, repoID)
	if err != nil {
		return err
	}
	return s.quota.CheckLFS(ctx, o, objects)
}

func (s *RepoService) copyLFSLinks(ctx context.Context, from, to int64) error {
	if s.lfs == nil {
		return nil
	}
	return s.lfs.CopyLinks(ctx, from, to)
}
