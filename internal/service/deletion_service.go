package service

import (
	"context"
	"database/sql"
	"errors"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

type DeletionService struct {
	deletions *store.DeletionStore
	repos     *RepoService
}

func NewDeletionService(deletions *store.DeletionStore, repos *RepoService) *DeletionService {
	return &DeletionService{deletions: deletions, repos: repos}
}

// HasRecord asks without looking at who may know: only Deleted decides what a viewer is told.
func (s *DeletionService) HasRecord(ctx context.Context, owner, repo, kind string, number int) (bool, error) {
	return s.deletions.Has(ctx, owner, repo, kind, number)
}

// Deleted returns what viewer may know of a deleted item, or nil: an item that was hidden is told of to administrators
// alone, and to everyone else it must stay like a number that was never used.
func (s *DeletionService) Deleted(ctx context.Context, repo *model.Repository, viewer *int64, kind string, number int) (*model.DeletedConversation, error) {
	d, err := s.deletions.Get(ctx, repo.ID, kind, number)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch {
	case !s.repos.CanRead(ctx, repo, viewer):
		return nil, nil
	case viewer != nil && s.repos.WouldManage(ctx, repo, *viewer):
		return d, nil
	case d.WasHidden:
		return nil, nil
	}
	d.DeletedBy = ""
	return d, nil
}
