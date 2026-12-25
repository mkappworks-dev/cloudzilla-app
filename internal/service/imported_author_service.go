package service

import (
	"context"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// ErrImportedNameNotOffered hides whether the name exists, was offered to someone else or is in a repository that the
// account can't read.
var ErrImportedNameNotOffered = store.ErrImportedNameNotOffered

type ImportedAuthorService struct{ authors *store.ImportedAuthorStore }

func NewImportedAuthorService(authors *store.ImportedAuthorStore) *ImportedAuthorService {
	return &ImportedAuthorService{authors: authors}
}

func (s *ImportedAuthorService) Contributions(ctx context.Context, userID int64) ([]model.ImportedContribution, error) {
	return s.authors.Contributions(ctx, userID)
}

// OfferedNames expects the caller to have checked that the user can read the repository.
func (s *ImportedAuthorService) OfferedNames(ctx context.Context, repoID, userID int64) ([]string, error) {
	return s.authors.OfferedNames(ctx, repoID, userID)
}

func (s *ImportedAuthorService) Claim(ctx context.Context, userID, id int64) (model.ImportedAuthor, error) {
	return s.authors.Claim(ctx, id, userID)
}

func (s *ImportedAuthorService) Dismiss(ctx context.Context, userID, id int64) (model.ImportedAuthor, error) {
	return s.authors.Dismiss(ctx, id, userID)
}

func (s *ImportedAuthorService) Undo(ctx context.Context, userID, id int64) (model.ImportedAuthor, error) {
	return s.authors.Undo(ctx, id, userID)
}
