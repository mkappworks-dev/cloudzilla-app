package service

import (
	"context"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// StarService manages repository starring and unstarring.
type StarService struct {
	stars *store.StarStore
	repos *store.RepoStore
	users *store.UserStore
}

// NewStarService creates a StarService backed by the given stores.
func NewStarService(stars *store.StarStore, repos *store.RepoStore, users *store.UserStore) *StarService {
	return &StarService{stars: stars, repos: repos, users: users}
}

func (s *StarService) Star(ctx context.Context, owner, repoName string, userID int64) error {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	return s.stars.Star(ctx, userID, repo.ID)
}

func (s *StarService) Unstar(ctx context.Context, owner, repoName string, userID int64) error {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return fmt.Errorf("repo not found: %w", err)
	}
	return s.stars.Unstar(ctx, userID, repo.ID)
}

func (s *StarService) GetStarCount(ctx context.Context, repoID int64) (int, error) {
	return s.stars.CountByRepo(ctx, repoID)
}

func (s *StarService) CountByRepoIDs(ctx context.Context, repoIDs []int64) (map[int64]int, error) {
	return s.stars.CountByRepoIDs(ctx, repoIDs)
}

func (s *StarService) IsStarred(ctx context.Context, repoID, userID int64) (bool, error) {
	return s.stars.IsStarred(ctx, userID, repoID)
}

func (s *StarService) ListStargazers(ctx context.Context, owner, repoName string) ([]model.User, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return nil, fmt.Errorf("repo not found: %w", err)
	}
	return s.stars.ListStargazers(ctx, repo.ID)
}

func (s *StarService) ListByUser(ctx context.Context, username string) ([]model.Repository, error) {
	user, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}
	return s.stars.ListByUser(ctx, user.ID)
}

func (s *StarService) CountByUser(ctx context.Context, userID int64) (int, error) {
	return s.stars.CountByUser(ctx, userID)
}

// ListStarred returns the page of userID's public starred repositories that match f, perPage at a time. A page past
// the end clamps to the last one.
func (s *StarService) ListStarred(ctx context.Context, userID int64, f model.StarFilter, page, perPage int) (model.StarPage, error) {
	f.Sort = model.ValidStarSort(f.Sort)
	total, err := s.stars.CountStarred(ctx, userID, f)
	if err != nil {
		return model.StarPage{}, err
	}
	anyStarred := total > 0
	if !anyStarred && (f.Query != "" || f.Language != "") {
		all, err := s.stars.CountStarred(ctx, userID, model.StarFilter{})
		if err != nil {
			return model.StarPage{}, err
		}
		anyStarred = all > 0
	}
	page, totalPages, offset := clampPage(page, perPage, total)
	repos, err := s.stars.ListStarred(ctx, userID, f, perPage, offset)
	if err != nil {
		return model.StarPage{}, err
	}
	return model.StarPage{Repos: repos, Total: total, Page: page, TotalPages: totalPages, AnyStarred: anyStarred}, nil
}

// StarredLanguages lists the languages of all of userID's public starred repositories, whatever the filter.
func (s *StarService) StarredLanguages(ctx context.Context, userID int64) ([]string, error) {
	return s.stars.StarredLanguages(ctx, userID)
}
