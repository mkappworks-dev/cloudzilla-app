package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type PullReadStore struct{ db *sql.DB }

func NewPullReadStore(db *sql.DB) *PullReadStore { return &PullReadStore{db: db} }

// Visit keeps the first visit. at is when the page was read, so a comment written while it loaded still counts as new.
func (s *PullReadStore) Visit(ctx context.Context, userID, pullID int64, at time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO pull_visits (user_id, pull_id, first_at) VALUES ($1, $2, LEAST($3, NOW())) ON CONFLICT DO NOTHING`, userID, pullID, at)
	if err != nil {
		return fmt.Errorf("pull visit: %w", err)
	}
	return nil
}

// SeeComments reports false when commentID starts no conversation of the pull request.
func (s *PullReadStore) SeeComments(ctx context.Context, userID, pullID, commentID int64, upTo time.Time) (bool, error) {
	return s.see(ctx, `
INSERT INTO pull_conversation_reads (user_id, pull_id, comment_id, seen_at)
SELECT $1, c.pull_id, c.id, LEAST($4, NOW()) FROM comments c WHERE c.id = $3 AND c.pull_id = $2 AND c.parent_id IS NULL
ON CONFLICT (user_id, comment_id) DO UPDATE SET seen_at = GREATEST(pull_conversation_reads.seen_at, EXCLUDED.seen_at)`,
		userID, pullID, commentID, upTo)
}

func (s *PullReadStore) SeeThread(ctx context.Context, userID, pullID, threadID int64, upTo time.Time) (bool, error) {
	return s.see(ctx, `
INSERT INTO pull_conversation_reads (user_id, pull_id, thread_id, seen_at)
SELECT $1, t.pull_id, t.id, LEAST($4, NOW()) FROM pull_review_threads t
WHERE t.id = $3 AND t.pull_id = $2
  AND EXISTS (SELECT 1 FROM pull_line_comments c WHERE c.thread_id = t.id AND c.pending_review_id IS NULL)
ON CONFLICT (user_id, thread_id) DO UPDATE SET seen_at = GREATEST(pull_conversation_reads.seen_at, EXCLUDED.seen_at)`,
		userID, pullID, threadID, upTo)
}

func (s *PullReadStore) see(ctx context.Context, query string, args ...any) (bool, error) {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, fmt.Errorf("pull conversation read: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *PullReadStore) List(ctx context.Context, userID, pullID int64) (model.ConversationReads, error) {
	r := model.ConversationReads{ViewerID: userID, Comments: map[int64]time.Time{}, Threads: map[int64]time.Time{}}
	rows, err := s.db.QueryContext(ctx, `
SELECT NULL::BIGINT, NULL::BIGINT, COALESCE((SELECT first_at FROM pull_visits WHERE user_id = $1 AND pull_id = $2),
	(SELECT created_at FROM pull_requests WHERE id = $2 AND author_id = $1))
UNION ALL
SELECT comment_id, thread_id, seen_at FROM pull_conversation_reads WHERE user_id = $1 AND pull_id = $2`, userID, pullID)
	if err != nil {
		return r, fmt.Errorf("pull conversation reads: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var commentID, threadID sql.NullInt64
		var at sql.NullTime
		if err := rows.Scan(&commentID, &threadID, &at); err != nil {
			return r, fmt.Errorf("pull conversation reads: %w", err)
		}
		switch {
		case commentID.Valid:
			r.Comments[commentID.Int64] = at.Time
		case threadID.Valid:
			r.Threads[threadID.Int64] = at.Time
		default:
			r.Since = at.Time
		}
	}
	return r, rows.Err()
}
