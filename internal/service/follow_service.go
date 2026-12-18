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

type followNotifier interface {
	NotifyFollowed(ctx context.Context, followeeID, followerID int64, followerName string)
}

type FollowService struct {
	follows *store.FollowStore
	users   *store.UserStore
	notifs  followNotifier
}

func NewFollowService(follows *store.FollowStore, users *store.UserStore) *FollowService {
	return &FollowService{follows: follows, users: users}
}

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

// Follow makes followerID follow username. Following someone already followed is a no-op and sends no notification.
func (s *FollowService) Follow(ctx context.Context, followerID int64, username string) (model.FollowResult, error) {
	u, err := s.followee(ctx, followerID, username)
	if err != nil {
		return model.FollowResult{}, err
	}
	inserted, err := s.follows.Follow(ctx, followerID, u.ID)
	if err != nil {
		return model.FollowResult{}, err
	}
	if inserted && s.notifs != nil {
		if follower, err := s.users.GetByID(ctx, followerID); err != nil {
			slog.Error("follow: failed to load the follower for the notification", "user_id", followerID, "error", err)
		} else {
			s.notifs.NotifyFollowed(context.WithoutCancel(ctx), u.ID, followerID, follower.Username)
		}
	}
	return s.result(ctx, followerID, u, true)
}

// Unfollow stops followerID following username. Unfollowing someone not followed is a no-op.
func (s *FollowService) Unfollow(ctx context.Context, followerID int64, username string) (model.FollowResult, error) {
	u, err := s.followee(ctx, followerID, username)
	if err != nil {
		return model.FollowResult{}, err
	}
	if err := s.follows.Unfollow(ctx, followerID, u.ID); err != nil {
		return model.FollowResult{}, err
	}
	return s.result(ctx, followerID, u, false)
}

func (s *FollowService) result(ctx context.Context, followerID int64, followee *model.User, following bool) (model.FollowResult, error) {
	followers, followingN, err := s.follows.PairCounts(ctx, followee.ID, followerID)
	if err != nil {
		return model.FollowResult{}, err
	}
	return model.FollowResult{Followee: followee.Username, Following: following, FolloweeFollowers: followers, FollowerFollowing: followingN}, nil
}

func (s *FollowService) IsFollowing(ctx context.Context, followerID, followeeID int64) (bool, error) {
	return s.follows.IsFollowing(ctx, followerID, followeeID)
}

func (s *FollowService) FollowedAmong(ctx context.Context, followerID int64, ids []int64) (map[int64]bool, error) {
	return s.follows.FollowedAmong(ctx, followerID, ids)
}

func (s *FollowService) Counts(ctx context.Context, userID int64) (model.FollowCounts, error) {
	return s.follows.Counts(ctx, userID)
}

// ListFollowers returns one page (from 1) of the users following userID, newest follow first.
func (s *FollowService) ListFollowers(ctx context.Context, userID int64, page, perPage int) (model.FollowPage, error) {
	return s.listPage(ctx, userID, page, perPage, func(c model.FollowCounts) int { return c.Followers }, s.follows.ListFollowers)
}

// ListFollowing returns one page (from 1) of the users userID follows, newest follow first.
func (s *FollowService) ListFollowing(ctx context.Context, userID int64, page, perPage int) (model.FollowPage, error) {
	return s.listPage(ctx, userID, page, perPage, func(c model.FollowCounts) int { return c.Following }, s.follows.ListFollowing)
}

func (s *FollowService) listPage(ctx context.Context, userID int64, page, perPage int, total func(model.FollowCounts) int,
	list func(context.Context, int64, int, int) ([]model.FollowEntry, error)) (model.FollowPage, error) {
	counts, err := s.follows.Counts(ctx, userID)
	if err != nil {
		return model.FollowPage{}, err
	}
	page, totalPages, offset := clampPage(page, perPage, total(counts))
	entries, err := list(ctx, userID, perPage, offset)
	if err != nil {
		return model.FollowPage{}, err
	}
	return model.FollowPage{Entries: entries, Page: page, TotalPages: totalPages}, nil
}
