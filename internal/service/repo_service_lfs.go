package service

import (
	"context"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// WithLFS makes forks and template copies carry their source's LFS links.
func (s *RepoService) WithLFS(lfs *store.LFSStore) *RepoService {
	s.lfs = lfs
	return s
}

// checkLFSCopy refuses a copy of repoID that would take o past its LFS quota.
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
