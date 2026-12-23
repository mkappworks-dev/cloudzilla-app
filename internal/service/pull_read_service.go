package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrConversationNotFound = errors.New("conversation not found")

// PullReadService remembers what each user has seen of a pull request's conversations.
type PullReadService struct {
	reads *store.PullReadStore
	pulls *store.PullStore
	repos *store.RepoStore
}

func NewPullReadService(reads *store.PullReadStore, pulls *store.PullStore, repos *store.RepoStore) *PullReadService {
	return &PullReadService{reads: reads, pulls: pulls, repos: repos}
}

func (s *PullReadService) Visit(ctx context.Context, owner, repoName string, number int, userID int64, at time.Time) error {
	pullID, err := s.pullID(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	return s.reads.Visit(ctx, userID, pullID, at)
}

// SeeComments marks the conversation that commentID starts as seen up to its comment of upTo, the newest on the page.
func (s *PullReadService) SeeComments(ctx context.Context, owner, repoName string, number int, userID, commentID int64, upTo time.Time) error {
	return s.see(ctx, owner, repoName, number, userID, commentID, upTo, s.reads.SeeComments)
}

func (s *PullReadService) SeeThread(ctx context.Context, owner, repoName string, number int, userID, threadID int64, upTo time.Time) error {
	return s.see(ctx, owner, repoName, number, userID, threadID, upTo, s.reads.SeeThread)
}

func (s *PullReadService) see(ctx context.Context, owner, repoName string, number int, userID, id int64, upTo time.Time,
	mark func(ctx context.Context, userID, pullID, id int64, upTo time.Time) (bool, error)) error {
	pullID, err := s.pullID(ctx, owner, repoName, number)
	if err != nil {
		return err
	}
	found, err := mark(ctx, userID, pullID, id, upTo)
	if err == nil && !found {
		return ErrConversationNotFound
	}
	return err
}

func (s *PullReadService) List(ctx context.Context, userID, pullID int64) (model.ConversationReads, error) {
	return s.reads.List(ctx, userID, pullID)
}

func (s *PullReadService) pullID(ctx context.Context, owner, repoName string, number int) (int64, error) {
	repo, err := s.repos.GetByOwnerAndName(ctx, owner, repoName)
	if err != nil {
		return 0, fmt.Errorf("repo not found: %w", err)
	}
	pr, err := s.pulls.GetByNumber(ctx, repo.ID, number)
	if err != nil {
		return 0, fmt.Errorf("pull request not found: %w", err)
	}
	return pr.ID, nil
}
