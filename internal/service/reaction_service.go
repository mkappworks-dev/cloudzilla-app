package service

import (
	"context"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var allowedEmojis = map[string]bool{
	"+1": true, "-1": true, "laugh": true, "hooray": true,
	"confused": true, "heart": true, "rocket": true, "eyes": true,
}

func validEmoji(emoji string) bool { return allowedEmojis[emoji] }

type ReactionService struct {
	store         *store.ReactionStore
	contributions *ContributionService
}

func NewReactionService(s *store.ReactionStore) *ReactionService {
	return &ReactionService{store: s}
}

func (s *ReactionService) WithContributions(c *ContributionService) *ReactionService {
	s.contributions = c
	return s
}

// Returns true if the reaction was added, false if removed.
func (s *ReactionService) Toggle(ctx context.Context, repo *model.Repository, userID, commentID int64, emoji string) (bool, error) {
	if !validEmoji(emoji) {
		return false, fmt.Errorf("unsupported emoji: %s", emoji)
	}
	if err := s.contributions.CheckReaction(ctx, repo, userID, model.CommentSubject{Kind: model.OnComment, ID: commentID}); err != nil {
		return false, err
	}
	return s.store.Toggle(ctx, userID, commentID, emoji)
}

func (s *ReactionService) SeesIssueOfComment(ctx context.Context, commentID int64, viewerID *int64) (bool, error) {
	return s.store.SeesIssueOfComment(ctx, commentID, viewerID)
}

func (s *ReactionService) List(ctx context.Context, commentID, callerID int64) ([]model.ReactionSummary, error) {
	reactions, err := s.store.ListByComment(ctx, commentID, callerID)
	if reactions == nil {
		reactions = []model.ReactionSummary{}
	}
	return reactions, err
}

func (s *ReactionService) ToggleDiscussion(ctx context.Context, repo *model.Repository, userID, discussionID int64, emoji string) (bool, error) {
	if !validEmoji(emoji) {
		return false, fmt.Errorf("unsupported emoji: %s", emoji)
	}
	if err := s.contributions.CheckReaction(ctx, repo, userID, model.CommentSubject{Kind: model.OnDiscussion, ID: discussionID}); err != nil {
		return false, err
	}
	return s.store.ToggleDiscussion(ctx, userID, discussionID, emoji)
}

func (s *ReactionService) ListByDiscussion(ctx context.Context, discussionID, callerID int64) ([]model.ReactionSummary, error) {
	reactions, err := s.store.ListByDiscussion(ctx, discussionID, callerID)
	if reactions == nil {
		reactions = []model.ReactionSummary{}
	}
	return reactions, err
}

func (s *ReactionService) ToggleReply(ctx context.Context, repo *model.Repository, userID, replyID int64, emoji string) (bool, error) {
	if !validEmoji(emoji) {
		return false, fmt.Errorf("unsupported emoji: %s", emoji)
	}
	if err := s.contributions.CheckReaction(ctx, repo, userID, model.CommentSubject{Kind: model.OnReply, ID: replyID}); err != nil {
		return false, err
	}
	return s.store.ToggleReply(ctx, userID, replyID, emoji)
}

func (s *ReactionService) ListByReply(ctx context.Context, replyID, callerID int64) ([]model.ReactionSummary, error) {
	reactions, err := s.store.ListByReply(ctx, replyID, callerID)
	if reactions == nil {
		reactions = []model.ReactionSummary{}
	}
	return reactions, err
}
