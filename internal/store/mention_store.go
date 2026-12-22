package store

import (
	"context"
	"database/sql"
	"time"
)

type MentionStore struct{ db *sql.DB }

func NewMentionStore(db *sql.DB) *MentionStore { return &MentionStore{db: db} }

func (s *MentionStore) Create(ctx context.Context, commentID, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO mentions (comment_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		commentID, userID,
	)
	return err
}

func (s *MentionStore) CreateBatch(ctx context.Context, commentID int64, userIDs []int64) error {
	if len(userIDs) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO mentions (comment_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
	)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, uid := range userIDs {
		if _, err := stmt.ExecContext(ctx, commentID, uid); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *MentionStore) ListPullIDsMentioning(ctx context.Context, userID int64) ([]int64, error) {
	return s.listMentionTargetIDs(ctx, userID, "c.pull_id")
}

func (s *MentionStore) ListIssueIDsMentioning(ctx context.Context, userID int64) ([]int64, error) {
	return s.listMentionTargetIDs(ctx, userID, "c.issue_id")
}

// col is a fixed comments-table column, never user input.
func (s *MentionStore) listMentionTargetIDs(ctx context.Context, userID int64, col string) ([]int64, error) {
	q := `SELECT DISTINCT ` + col + `
	      FROM mentions m
	      JOIN comments c ON c.id = m.comment_id
	      WHERE m.user_id = $1 AND ` + col + ` IS NOT NULL`
	rows, err := s.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Maps pull ID to the earliest mentioning comment's created_at.
func (s *MentionStore) ListPullIDsMentioningWithTime(ctx context.Context, userID int64) (map[int64]time.Time, error) {
	return s.listMentionTargetIDsWithTime(ctx, userID, "c.pull_id")
}

// Maps issue ID to the earliest mentioning comment's created_at.
func (s *MentionStore) ListIssueIDsMentioningWithTime(ctx context.Context, userID int64) (map[int64]time.Time, error) {
	return s.listMentionTargetIDsWithTime(ctx, userID, "c.issue_id")
}

// The earliest mention wins: oldest mention = longest waiting.
func (s *MentionStore) listMentionTargetIDsWithTime(ctx context.Context, userID int64, col string) (map[int64]time.Time, error) {
	q := `SELECT ` + col + `, MIN(c.created_at)
	      FROM mentions m
	      JOIN comments c ON c.id = m.comment_id
	      WHERE m.user_id = $1 AND ` + col + ` IS NOT NULL
	      GROUP BY ` + col
	rows, err := s.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[int64]time.Time)
	for rows.Next() {
		var id int64
		var t time.Time
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		m[id] = t
	}
	return m, rows.Err()
}
