package store

import (
	"context"
	"database/sql"
	"fmt"
)

// PullFileViewStore holds the files each user has marked viewed in a pull request.
type PullFileViewStore struct{ db *sql.DB }

func NewPullFileViewStore(db *sql.DB) *PullFileViewStore { return &PullFileViewStore{db: db} }

// Upsert records blob as the content the user viewed at path.
func (s *PullFileViewStore) Upsert(ctx context.Context, userID, pullID int64, path, blob string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO pull_file_views (user_id, pull_id, path, blob_sha) VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id, pull_id, path) DO UPDATE SET blob_sha = EXCLUDED.blob_sha, viewed_at = NOW()`,
		userID, pullID, path, blob)
	if err != nil {
		return fmt.Errorf("pull file view upsert: %w", err)
	}
	return nil
}

func (s *PullFileViewStore) Delete(ctx context.Context, userID, pullID int64, path string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM pull_file_views WHERE user_id=$1 AND pull_id=$2 AND path=$3`, userID, pullID, path)
	if err != nil {
		return fmt.Errorf("pull file view delete: %w", err)
	}
	return nil
}

// ListByUser returns the user's marks on the pull request as path -> blob.
func (s *PullFileViewStore) ListByUser(ctx context.Context, userID, pullID int64) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, blob_sha FROM pull_file_views WHERE user_id=$1 AND pull_id=$2`, userID, pullID)
	if err != nil {
		return nil, fmt.Errorf("pull file view list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	marks := map[string]string{}
	for rows.Next() {
		var path, blob string
		if err := rows.Scan(&path, &blob); err != nil {
			return nil, fmt.Errorf("pull file view scan: %w", err)
		}
		marks[path] = blob
	}
	return marks, rows.Err()
}
