package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrFollowSelf        = errors.New("you can't follow yourself")
	ErrFollowUnknownUser = errors.New("no such user")
)

// followNotifier is the slice of NotificationService a follow needs.
type followNotifier interface {
	NotifyFollowed(ctx context.Context, followeeID, followerID int64, followerName string)
}

// FollowService manages users following other users.
type FollowService struct {
	follows *store.FollowStore
	users   *store.UserStore
	notifs  followNotifier
}

// NewFollowService creates a FollowService backed by the given stores.
func NewFollowService(follows *store.FollowStore, users *store.UserStore) *FollowService {
	return &FollowService{follows: follows, users: users}
}

// WithNotifications sends a followed notification for each new follow.
func (s *FollowService) WithNotifications(n followNotifier) *FollowService {
	s.notifs = n
	return s
}

// followee resolves username for followerID, refusing an unknown user and the follower themself.
func (s *FollowService) followee(ctx context.Context, followerID int64, username string) (*model.User, error) {
	u, err := s.users.GetByUsername(ctx, username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFollowUnknownUser
	}
	if err != nil {
		return nil, fmt.Errorf("follow: %w", err)
	}
	if u.ID == followerID {
		return nil, ErrFollowSelf
	}
	return u, nil
}

// Follow makes followerID follow username and returns that user. Following someone already followed is a no-op and
// sends no notification.
func (s *FollowService) Follow(ctx context.Context, followerID int64, username string) (*model.User, error) {
	u, err := s.followee(ctx, followerID, username)
	if err != nil {
		return nil, err
	}
	inserted, err := s.follows.Follow(ctx, followerID, u.ID)
	if err != nil {
		return nil, err
	}
	if inserted && s.notifs != nil {
		follower, err := s.users.GetByID(ctx, followerID)
		if err != nil {
			slog.Error("follow: failed to load the follower for the notification", "user_id", followerID, "error", err)
			return u, nil
		}
		s.notifs.NotifyFollowed(context.WithoutCancel(ctx), u.ID, followerID, follower.Username)
	}
	return u, nil
}

// Unfollow stops followerID following username and returns that user. Unfollowing someone not followed is a no-op.
func (s *FollowService) Unfollow(ctx context.Context, followerID int64, username string) (*model.User, error) {
	u, err := s.followee(ctx, followerID, username)
	if err != nil {
		return nil, err
	}
	if err := s.follows.Unfollow(ctx, followerID, u.ID); err != nil {
		return nil, err
	}
	return u, nil
}

func (s *FollowService) IsFollowing(ctx context.Context, followerID, followeeID int64) (bool, error) {
	return s.follows.IsFollowing(ctx, followerID, followeeID)
}

// FollowedAmong returns which of ids followerID follows.
func (s *FollowService) FollowedAmong(ctx context.Context, followerID int64, ids []int64) (map[int64]bool, error) {
	return s.follows.FollowedAmong(ctx, followerID, ids)
}

func (s *FollowService) Counts(ctx context.Context, userID int64) (model.FollowCounts, error) {
	return s.follows.Counts(ctx, userID)
}

// ListFollowers returns one page (from 1) of the users following userID, newest follow first.
func (s *FollowService) ListFollowers(ctx context.Context, userID int64, page, perPage int) ([]model.FollowEntry, error) {
	return s.follows.ListFollowers(ctx, userID, perPage, pageOffset(page, perPage))
}

// ListFollowing returns one page (from 1) of the users userID follows, newest follow first.
func (s *FollowService) ListFollowing(ctx context.Context, userID int64, page, perPage int) ([]model.FollowEntry, error) {
	return s.follows.ListFollowing(ctx, userID, perPage, pageOffset(page, perPage))
}

func pageOffset(page, perPage int) int {
	if page < 1 {
		page = 1
	}
	return (page - 1) * perPage
}
