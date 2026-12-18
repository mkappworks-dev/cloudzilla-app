package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type FollowStore struct{ db *sql.DB }

func NewFollowStore(db *sql.DB) *FollowStore { return &FollowStore{db: db} }

// Follow records that followerID follows followeeID and reports whether a row was inserted.
func (s *FollowStore) Follow(ctx context.Context, followerID, followeeID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO user_follows (follower_id, followee_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		followerID, followeeID,
	)
	if err != nil {
		return false, fmt.Errorf("follow: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("follow: %w", err)
	}
	return n == 1, nil
}

func (s *FollowStore) Unfollow(ctx context.Context, followerID, followeeID int64) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM user_follows WHERE follower_id = $1 AND followee_id = $2`,
		followerID, followeeID,
	); err != nil {
		return fmt.Errorf("unfollow: %w", err)
	}
	return nil
}

func (s *FollowStore) IsFollowing(ctx context.Context, followerID, followeeID int64) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM user_follows WHERE follower_id = $1 AND followee_id = $2)`,
		followerID, followeeID,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("is following: %w", err)
	}
	return exists, nil
}

func (s *FollowStore) FollowedAmong(ctx context.Context, followerID int64, ids []int64) (map[int64]bool, error) {
	out := make(map[int64]bool, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	ph, args := inPlaceholders(2, ids)
	rows, err := s.db.QueryContext(ctx,
		`SELECT followee_id FROM user_follows WHERE follower_id = $1 AND followee_id IN (`+ph+`)`,
		append([]any{followerID}, args...)...,
	)
	if err != nil {
		return nil, fmt.Errorf("followed among: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("followed among: scan: %w", err)
		}
		out[id] = true
	}
	return out, rows.Err()
}

func (s *FollowStore) Counts(ctx context.Context, userID int64) (model.FollowCounts, error) {
	var c model.FollowCounts
	err := s.db.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM user_follows WHERE followee_id = $1),
		        (SELECT COUNT(*) FROM user_follows WHERE follower_id = $1)`,
		userID,
	).Scan(&c.Followers, &c.Following)
	if err != nil {
		return c, fmt.Errorf("follow counts: %w", err)
	}
	return c, nil
}

// PairCounts returns how many follow followeeID and how many followerID follows: the two counts a follow changes.
func (s *FollowStore) PairCounts(ctx context.Context, followeeID, followerID int64) (followers, following int, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM user_follows WHERE followee_id = $1),
		        (SELECT COUNT(*) FROM user_follows WHERE follower_id = $2)`,
		followeeID, followerID,
	).Scan(&followers, &following)
	if err != nil {
		return 0, 0, fmt.Errorf("follow pair counts: %w", err)
	}
	return followers, following, nil
}

// ListFollowers returns the users following userID, newest follow first.
func (s *FollowStore) ListFollowers(ctx context.Context, userID int64, limit, offset int) ([]model.FollowEntry, error) {
	return s.list(ctx, `JOIN user_follows f ON f.follower_id = u.id WHERE f.followee_id = $1`, userID, limit, offset)
}

// ListFollowing returns the users userID follows, newest follow first.
func (s *FollowStore) ListFollowing(ctx context.Context, userID int64, limit, offset int) ([]model.FollowEntry, error) {
	return s.list(ctx, `JOIN user_follows f ON f.followee_id = u.id WHERE f.follower_id = $1`, userID, limit, offset)
}

// list runs a fixed join clause, never one built from input.
func (s *FollowStore) list(ctx context.Context, join string, userID int64, limit, offset int) ([]model.FollowEntry, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT u.id, u.username, u.name, u.location, u.bio, u.avatar_key, f.created_at
		 FROM users u `+join+`
		 ORDER BY f.created_at DESC, u.id DESC LIMIT $2 OFFSET $3`,
		userID, limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("follow list: %w", err)
	}
	defer rows.Close()
	var out []model.FollowEntry
	for rows.Next() {
		var e model.FollowEntry
		if err := rows.Scan(&e.UserID, &e.Username, &e.Name, &e.Location, &e.Bio, &e.AvatarKey, &e.FollowedAt); err != nil {
			return nil, fmt.Errorf("follow list: scan: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
