package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// PullReviewThreadStore provides database operations for the threads that line comments belong to.
type PullReviewThreadStore struct{ db *sql.DB }

// NewPullReviewThreadStore creates a PullReviewThreadStore backed by the given database.
func NewPullReviewThreadStore(db *sql.DB) *PullReviewThreadStore {
	return &PullReviewThreadStore{db: db}
}

const reviewThreadColumns = `id, pull_id, repo_id, path, diff_side, line, anchor_blob, started_by_id, started_by_name,
	outdated_at, resolved_by_id, resolved_by_name, resolved_at, created_at`

func scanReviewThread(row rowScanner, t *model.PullReviewThread) error {
	return row.Scan(&t.ID, &t.PullID, &t.RepoID, &t.Path, &t.DiffSide, &t.Line, &t.AnchorBlob, &t.StartedByID, &t.StartedByName,
		&t.OutdatedAt, &t.ResolvedByID, &t.ResolvedByName, &t.ResolvedAt, &t.CreatedAt)
}

func (s *PullReviewThreadStore) GetByID(ctx context.Context, id int64) (*model.PullReviewThread, error) {
	var t model.PullReviewThread
	err := scanReviewThread(s.db.QueryRowContext(ctx, `SELECT `+reviewThreadColumns+` FROM pull_review_threads WHERE id=$1`, id), &t)
	if err != nil {
		return nil, fmt.Errorf("pull review thread get: %w", err)
	}
	return &t, nil
}

// ListByPull returns the pull request's threads in creation order.
func (s *PullReviewThreadStore) ListByPull(ctx context.Context, pullID int64) ([]model.PullReviewThread, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+reviewThreadColumns+` FROM pull_review_threads WHERE pull_id=$1 ORDER BY created_at, id`, pullID)
	if err != nil {
		return nil, fmt.Errorf("pull review threads list: %w", err)
	}
	defer rows.Close()
	var threads []model.PullReviewThread
	for rows.Next() {
		var t model.PullReviewThread
		if err := scanReviewThread(rows, &t); err != nil {
			return nil, err
		}
		threads = append(threads, t)
	}
	return threads, rows.Err()
}

// Resolve marks the thread resolved by the user; a thread already resolved keeps its first resolver.
func (s *PullReviewThreadStore) Resolve(ctx context.Context, id, byID int64, byName string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE pull_review_threads SET resolved_by_id=$2, resolved_by_name=$3, resolved_at=NOW() WHERE id=$1 AND resolved_at IS NULL`,
		id, byID, byName)
	if err != nil {
		return fmt.Errorf("pull review thread resolve: %w", err)
	}
	return nil
}

func (s *PullReviewThreadStore) Unresolve(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE pull_review_threads SET resolved_by_id=NULL, resolved_by_name='', resolved_at=NULL WHERE id=$1`, id)
	if err != nil {
		return fmt.Errorf("pull review thread unresolve: %w", err)
	}
	return nil
}

// Reanchor moves the thread to line of toBlob, only while its anchor is still fromBlob, so a slower writer that read an
// older blob cannot undo a newer one. It reports whether the thread was updated.
func (s *PullReviewThreadStore) Reanchor(ctx context.Context, id int64, fromBlob, toBlob string, line int) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE pull_review_threads SET line=$4, anchor_blob=$3 WHERE id=$1 AND anchor_blob=$2 AND outdated_at IS NULL`,
		id, fromBlob, toBlob, line)
	if err != nil {
		return false, fmt.Errorf("pull review thread reanchor: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// MarkOutdated flags the thread outdated, only while its anchor is still fromBlob. It reports whether it did.
func (s *PullReviewThreadStore) MarkOutdated(ctx context.Context, id int64, fromBlob string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE pull_review_threads SET outdated_at=NOW() WHERE id=$1 AND anchor_blob=$2 AND outdated_at IS NULL`,
		id, fromBlob)
	if err != nil {
		return false, fmt.Errorf("pull review thread mark outdated: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
