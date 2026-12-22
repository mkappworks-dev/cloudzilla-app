package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type ReactionStore struct{ db *sql.DB }

func NewReactionStore(db *sql.DB) *ReactionStore { return &ReactionStore{db: db} }

// True means the reaction was added, false that it was removed.
func (s *ReactionStore) Toggle(ctx context.Context, userID, commentID int64, emoji string) (bool, error) {
	var existing int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM reactions WHERE user_id=$1 AND comment_id=$2 AND emoji=$3`,
		userID, commentID, emoji,
	).Scan(&existing)

	if err == sql.ErrNoRows {
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO reactions (user_id, comment_id, emoji) VALUES ($1, $2, $3)`,
			userID, commentID, emoji,
		)
		if err != nil {
			return false, fmt.Errorf("reaction insert: %w", err)
		}
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("reaction lookup: %w", err)
	}

	_, err = s.db.ExecContext(ctx,
		`DELETE FROM reactions WHERE user_id=$1 AND comment_id=$2 AND emoji=$3`,
		userID, commentID, emoji,
	)
	if err != nil {
		return false, fmt.Errorf("reaction delete: %w", err)
	}
	return false, nil
}

func (s *ReactionStore) CommentBelongsToRepo(ctx context.Context, commentID, repoID int64) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM comments WHERE id=$1 AND repo_id=$2)`,
		commentID, repoID,
	).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("comment belongs to repo: %w", err)
	}
	return exists, nil
}

// callerID 0 means anonymous, so UserReacted is always false.
func (s *ReactionStore) ListByComment(ctx context.Context, commentID, callerID int64) ([]model.ReactionSummary, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT emoji, COUNT(*) AS count, BOOL_OR(user_id = $2) AS user_reacted
		 FROM reactions
		 WHERE comment_id = $1
		 GROUP BY emoji
		 ORDER BY emoji`,
		commentID, callerID,
	)
	if err != nil {
		return nil, fmt.Errorf("reaction list: %w", err)
	}
	defer rows.Close()
	var out []model.ReactionSummary
	for rows.Next() {
		var r model.ReactionSummary
		if err := rows.Scan(&r.Emoji, &r.Count, &r.UserReacted); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// column is a trusted in-package literal (never request input), so interpolating it is safe.
func (s *ReactionStore) toggleTarget(ctx context.Context, userID int64, column string, targetID int64, emoji string) (bool, error) {
	var existing int64
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM reactions WHERE user_id=$1 AND `+column+`=$2 AND emoji=$3`,
		userID, targetID, emoji,
	).Scan(&existing)
	if err == sql.ErrNoRows {
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO reactions (user_id, `+column+`, emoji) VALUES ($1, $2, $3)`,
			userID, targetID, emoji,
		); err != nil {
			return false, fmt.Errorf("reaction insert: %w", err)
		}
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("reaction lookup: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM reactions WHERE user_id=$1 AND `+column+`=$2 AND emoji=$3`,
		userID, targetID, emoji,
	); err != nil {
		return false, fmt.Errorf("reaction delete: %w", err)
	}
	return false, nil
}

func (s *ReactionStore) listByTarget(ctx context.Context, column string, targetID, callerID int64) ([]model.ReactionSummary, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT emoji, COUNT(*) AS count, BOOL_OR(user_id = $2) AS user_reacted
		 FROM reactions WHERE `+column+` = $1 GROUP BY emoji ORDER BY emoji`,
		targetID, callerID,
	)
	if err != nil {
		return nil, fmt.Errorf("reaction list: %w", err)
	}
	defer rows.Close()
	var out []model.ReactionSummary
	for rows.Next() {
		var r model.ReactionSummary
		if err := rows.Scan(&r.Emoji, &r.Count, &r.UserReacted); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *ReactionStore) ToggleDiscussion(ctx context.Context, userID, discussionID int64, emoji string) (bool, error) {
	return s.toggleTarget(ctx, userID, "discussion_id", discussionID, emoji)
}

func (s *ReactionStore) ListByDiscussion(ctx context.Context, discussionID, callerID int64) ([]model.ReactionSummary, error) {
	return s.listByTarget(ctx, "discussion_id", discussionID, callerID)
}

func (s *ReactionStore) ToggleReply(ctx context.Context, userID, replyID int64, emoji string) (bool, error) {
	return s.toggleTarget(ctx, userID, "discussion_reply_id", replyID, emoji)
}

func (s *ReactionStore) ListByReply(ctx context.Context, replyID, callerID int64) ([]model.ReactionSummary, error) {
	return s.listByTarget(ctx, "discussion_reply_id", replyID, callerID)
}
