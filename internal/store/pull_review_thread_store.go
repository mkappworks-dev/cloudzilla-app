package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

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

// visibleThread holds a thread that has a comment the viewer may see, so one holding only another user's pending
// comments does not exist for them. The placeholder is the viewer's user ID, zero for an anonymous viewer.
func visibleThread(placeholder string) string {
	return `EXISTS (SELECT 1 FROM pull_line_comments c WHERE c.thread_id = pull_review_threads.id AND ` + visibleComment(placeholder) + `)`
}

// GetByID returns sql.ErrNoRows, wrapped, for a thread viewerID may not see.
func (s *PullReviewThreadStore) GetByID(ctx context.Context, id, viewerID int64) (*model.PullReviewThread, error) {
	var t model.PullReviewThread
	err := scanReviewThread(s.db.QueryRowContext(ctx,
		`SELECT `+reviewThreadColumns+` FROM pull_review_threads WHERE id=$1 AND `+visibleThread("$2"), id, viewerID), &t)
	if err != nil {
		return nil, fmt.Errorf("pull review thread get: %w", err)
	}
	return &t, nil
}

// ListByPull returns the pull request's threads viewerID may see, in creation order.
func (s *PullReviewThreadStore) ListByPull(ctx context.Context, pullID, viewerID int64) ([]model.PullReviewThread, error) {
	return s.list(ctx, pullID, `SELECT `+reviewThreadColumns+` FROM pull_review_threads WHERE pull_id=$1 AND `+visibleThread("$2")+
		` ORDER BY created_at, id`, viewerID)
}

// ListAllByPull returns every thread, whoever's comments it holds. It is for keeping anchors current, which touches
// threads regardless of viewer; its result must never reach a response.
func (s *PullReviewThreadStore) ListAllByPull(ctx context.Context, pullID int64) ([]model.PullReviewThread, error) {
	return s.list(ctx, pullID, `SELECT `+reviewThreadColumns+` FROM pull_review_threads WHERE pull_id=$1 ORDER BY created_at, id`)
}

func (s *PullReviewThreadStore) list(ctx context.Context, pullID int64, q string, extra ...any) ([]model.PullReviewThread, error) {
	rows, err := s.db.QueryContext(ctx, q, append([]any{pullID}, extra...)...)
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

// CountUnresolved counts the threads of pullID that are open and hold a published comment; a thread of someone's
// pending comments alone is not yet part of the conversation.
func (s *PullReviewThreadStore) CountUnresolved(ctx context.Context, pullID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pull_review_threads t WHERE t.pull_id=$1 AND t.resolved_at IS NULL
		   AND EXISTS (SELECT 1 FROM pull_line_comments c WHERE c.thread_id = t.id AND c.pending_review_id IS NULL)`,
		pullID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("pull review threads count unresolved: %w", err)
	}
	return n, nil
}

// CountUnresolvedByPullIDs is CountUnresolved for a page of pull requests; one with none is absent from the map.
func (s *PullReviewThreadStore) CountUnresolvedByPullIDs(ctx context.Context, pullIDs []int64) (map[int64]int, error) {
	out := map[int64]int{}
	if len(pullIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(pullIDs))
	args := make([]any, len(pullIDs))
	for i, id := range pullIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT t.pull_id, COUNT(*) FROM pull_review_threads t
		 WHERE t.pull_id IN (`+strings.Join(placeholders, ",")+`) AND t.resolved_at IS NULL
		   AND EXISTS (SELECT 1 FROM pull_line_comments c WHERE c.thread_id = t.id AND c.pending_review_id IS NULL)
		 GROUP BY t.pull_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("pull review threads count unresolved by pull: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// FirstUnresolved returns the oldest thread CountUnresolved counts, or 0 when there is none.
func (s *PullReviewThreadStore) FirstUnresolved(ctx context.Context, pullID int64) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx,
		`SELECT t.id FROM pull_review_threads t WHERE t.pull_id=$1 AND t.resolved_at IS NULL
		   AND EXISTS (SELECT 1 FROM pull_line_comments c WHERE c.thread_id = t.id AND c.pending_review_id IS NULL)
		 ORDER BY t.id LIMIT 1`,
		pullID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("pull review threads first unresolved: %w", err)
	}
	return id, nil
}

// HasPublishedComment reports whether the thread holds a comment every viewer can see; a thread of pending comments
// alone is not resolvable.
func (s *PullReviewThreadStore) HasPublishedComment(ctx context.Context, id int64) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM pull_line_comments WHERE thread_id=$1 AND pending_review_id IS NULL)`, id).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("pull review thread published check: %w", err)
	}
	return ok, nil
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
