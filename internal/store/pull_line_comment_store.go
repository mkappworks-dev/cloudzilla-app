package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// PullLineCommentStore provides database operations for inline PR diff comments.
type PullLineCommentStore struct{ db *sql.DB }

// NewPullLineCommentStore creates a PullLineCommentStore backed by the given database.
func NewPullLineCommentStore(db *sql.DB) *PullLineCommentStore {
	return &PullLineCommentStore{db: db}
}

const lineCommentColumns = `c.id, c.pull_id, c.repo_id, c.author_id, c.author_name, c.thread_id, t.path, t.diff_side, t.line,
	c.body, c.is_suggestion, c.suggestion_body, c.applied_at, c.applied_sha, c.applied_by, c.pending_review_id, c.review_id, c.created_at, c.updated_at`

const lineCommentFrom = ` FROM pull_line_comments c JOIN pull_review_threads t ON t.id = c.thread_id`

// visibleComment is the one rule for who may see a comment: everyone sees published ones, only the author a pending
// one. The placeholder is the viewer's user ID, zero for an anonymous viewer, who matches no author.
func visibleComment(placeholder string) string {
	return `(c.pending_review_id IS NULL OR c.author_id = ` + placeholder + `)`
}

func scanLineComment(row rowScanner, c *model.PullLineComment) error {
	return row.Scan(
		&c.ID, &c.PullID, &c.RepoID, &c.AuthorID, &c.AuthorName, &c.ThreadID, &c.Path, &c.DiffSide, &c.Line,
		&c.Body, &c.IsSuggestion, &c.SuggestionBody, &c.AppliedAt, &c.AppliedSHA, &c.AppliedBy, &c.PendingReviewID, &c.ReviewID, &c.CreatedAt, &c.UpdatedAt,
	)
}

// Create inserts the comment. With ThreadID zero it first starts a thread at Path, DiffSide and Line, in the same
// transaction, and sets ThreadID.
func (s *PullLineCommentStore) Create(ctx context.Context, c *model.PullLineComment) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("pull line comment create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if c.ThreadID == 0 {
		err := tx.QueryRowContext(ctx,
			`INSERT INTO pull_review_threads (pull_id, repo_id, path, diff_side, line, anchor_blob, started_by_id, started_by_name)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
			c.PullID, c.RepoID, c.Path, c.DiffSide, c.Line, c.AnchorBlob, c.AuthorID, c.AuthorName,
		).Scan(&c.ThreadID)
		if err != nil {
			return fmt.Errorf("pull review thread create: %w", err)
		}
	}
	var pendingID sql.NullInt64
	if c.StartPending {
		// The no-op update makes RETURNING yield the existing row; a submit holding it waits, so the comment never
		// attaches to a review that is being published.
		err := tx.QueryRowContext(ctx,
			`INSERT INTO pull_pending_reviews (pull_id, user_id) VALUES ($1, $2)
			 ON CONFLICT (pull_id, user_id) DO UPDATE SET pull_id = EXCLUDED.pull_id RETURNING id`,
			c.PullID, c.AuthorID).Scan(&pendingID.Int64)
		if err != nil {
			return fmt.Errorf("pull pending review start: %w", err)
		}
		pendingID.Valid = true
	}
	err = tx.QueryRowContext(ctx,
		`INSERT INTO pull_line_comments (pull_id, repo_id, author_id, author_name, thread_id, body, is_suggestion, suggestion_body, pending_review_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		 RETURNING id, created_at, updated_at`,
		c.PullID, c.RepoID, c.AuthorID, c.AuthorName, c.ThreadID, c.Body, c.IsSuggestion, c.SuggestionBody, pendingID,
	).Scan(&c.ID, &c.CreatedAt, &c.UpdatedAt)
	if err != nil {
		return fmt.Errorf("pull line comment create: %w", err)
	}
	if pendingID.Valid {
		c.PendingReviewID = &pendingID.Int64
	}
	return tx.Commit()
}

// ListByPull returns the comments viewerID may see, by thread position, then thread, then time.
func (s *PullLineCommentStore) ListByPull(ctx context.Context, pullID, viewerID int64) ([]model.PullLineComment, error) {
	q := `SELECT ` + lineCommentColumns + lineCommentFrom +
		` WHERE c.pull_id=$1 AND ` + visibleComment("$2") + ` ORDER BY t.path, t.line, t.created_at, t.id, c.created_at, c.id`
	rows, err := s.db.QueryContext(ctx, q, pullID, viewerID)
	if err != nil {
		return nil, fmt.Errorf("pull line comments list: %w", err)
	}
	defer rows.Close()
	var comments []model.PullLineComment
	for rows.Next() {
		var c model.PullLineComment
		if err := scanLineComment(rows, &c); err != nil {
			return nil, err
		}
		comments = append(comments, c)
	}
	return comments, rows.Err()
}

// GetByID returns sql.ErrNoRows, wrapped, for a comment viewerID may not see.
func (s *PullLineCommentStore) GetByID(ctx context.Context, id, viewerID int64) (*model.PullLineComment, error) {
	var c model.PullLineComment
	err := scanLineComment(s.db.QueryRowContext(ctx,
		`SELECT `+lineCommentColumns+lineCommentFrom+` WHERE c.id=$1 AND `+visibleComment("$2"), id, viewerID), &c)
	if err != nil {
		return nil, fmt.Errorf("pull line comment get: %w", err)
	}
	return &c, nil
}

// Update edits a comment the viewer can see; the caller checks authorship.
func (s *PullLineCommentStore) Update(ctx context.Context, id, viewerID int64, body string, isSuggestion bool, suggestionBody string) (*model.PullLineComment, error) {
	const q = `
UPDATE pull_line_comments SET body=$2,
  is_suggestion = CASE WHEN applied_at IS NULL THEN $3 ELSE is_suggestion END,
  suggestion_body = CASE WHEN applied_at IS NULL THEN $4 ELSE suggestion_body END,
  updated_at=NOW() WHERE id=$1 AND (pending_review_id IS NULL OR author_id=$5)`
	res, err := s.db.ExecContext(ctx, q, id, body, isSuggestion, suggestionBody, viewerID)
	if err != nil {
		return nil, fmt.Errorf("pull line comment update: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, fmt.Errorf("pull line comment update: %w", sql.ErrNoRows)
	}
	return s.GetByID(ctx, id, viewerID)
}

// Delete removes a comment viewerID may see, and its thread when it was the thread's last comment, reporting whether
// the thread went. A comment the viewer may not see is left alone.
func (s *PullLineCommentStore) Delete(ctx context.Context, id, repoID, viewerID int64) (threadDeleted bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("pull line comment delete: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var threadID int64
	err = tx.QueryRowContext(ctx, `SELECT thread_id FROM pull_line_comments c WHERE c.id=$1 AND c.repo_id=$2 AND `+visibleComment("$3"), id, repoID, viewerID).Scan(&threadID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("pull line comment delete: %w", err)
	}
	// The lock makes a concurrent reply wait, so it cannot land on a thread that is about to go.
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM pull_review_threads WHERE id=$1 FOR UPDATE`, threadID); err != nil {
		return false, fmt.Errorf("pull line comment delete: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pull_line_comments WHERE id=$1`, id); err != nil {
		return false, fmt.Errorf("pull line comment delete: %w", err)
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM pull_review_threads WHERE id=$1 AND NOT EXISTS (SELECT 1 FROM pull_line_comments WHERE thread_id=$1)`, threadID)
	if err != nil {
		return false, fmt.Errorf("pull review thread delete: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, tx.Commit()
}

// MarkApplied records the commit that applied a suggestion. It reports false when the suggestion was already applied.
func (s *PullLineCommentStore) MarkApplied(ctx context.Context, id int64, sha string, byID int64, by string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE pull_line_comments SET applied_at=NOW(), applied_sha=$2, applied_by_id=$3, applied_by=$4 WHERE id=$1 AND applied_at IS NULL AND pending_review_id IS NULL`,
		id, sha, byID, by)
	if err != nil {
		return false, fmt.Errorf("pull line comment mark applied: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
