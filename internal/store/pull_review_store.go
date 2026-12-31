package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type PullReviewStore struct{ db *sql.DB }

func NewPullReviewStore(db *sql.DB) *PullReviewStore { return &PullReviewStore{db: db} }

// A 'commented' review never replaces a standing verdict: the row keeps its state and body, and r comes back as stored,
// so the caller can tell the comment was not recorded.
func (s *PullReviewStore) Upsert(ctx context.Context, r *model.PullReview) error {
	return upsertReview(ctx, s.db, r)
}

func upsertReview(ctx context.Context, db queryRower, r *model.PullReview) error {
	const q = `
INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state, body, submitted_at, commit_sha, reviewed_sha, reviewed_at, reviewed_base_sha)
VALUES ($1, $2, $3, $4, $5, $6, NOW(), $7, $7, NOW(), $8)
ON CONFLICT (pull_id, author_id) WHERE author_id <> ghost_user_id() DO UPDATE
  SET state = CASE WHEN $5 = 'commented' AND pull_reviews.imported_author_id IS NULL AND pull_reviews.state IN ('approved', 'changes_requested')
                   THEN pull_reviews.state ELSE $5 END,
      body = CASE WHEN $5 = 'commented' AND pull_reviews.imported_author_id IS NULL AND pull_reviews.state IN ('approved', 'changes_requested')
                  THEN pull_reviews.body ELSE $6 END,
      submitted_at = CASE WHEN $5 = 'commented' AND pull_reviews.imported_author_id IS NULL AND pull_reviews.state IN ('approved', 'changes_requested')
                          THEN pull_reviews.submitted_at ELSE NOW() END,
      commit_sha = CASE WHEN $5 = 'commented' AND pull_reviews.imported_author_id IS NULL AND pull_reviews.state IN ('approved', 'changes_requested')
                        THEN pull_reviews.commit_sha ELSE $7 END,
      reviewed_sha = $7, reviewed_at = NOW(), reviewed_base_sha = $8,
      dismissed_by_name = '', dismissed_reason = '', dismissed_at = NULL,
      imported_author_id = NULL, author_name = EXCLUDED.author_name,
      updated_at = NOW()
RETURNING id, state, body, submitted_at, commit_sha, created_at, updated_at`
	return db.QueryRowContext(ctx, q,
		r.PullID, r.RepoID, r.AuthorID, r.AuthorName, r.State, r.Body, r.CommitSHA, r.ReviewedBaseSHA,
	).Scan(&r.ID, &r.State, &r.Body, &r.SubmittedAt, &r.CommitSHA, &r.CreatedAt, &r.UpdatedAt)
}

var ErrEmptyReview = errors.New("review has no summary and no pending comments")

func (s *PullReviewStore) Submit(ctx context.Context, r *model.PullReview) (published []model.PullLineComment, summary *model.Comment, err error) {
	asked := *r
	err = retryDeadlock(func() error {
		*r = asked
		published, summary, err = s.submit(ctx, r)
		return err
	})
	return published, summary, err
}

func (s *PullReviewStore) submit(ctx context.Context, r *model.PullReview) (published []model.PullLineComment, summary *model.Comment, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("pull review submit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var pendingID int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM pull_pending_reviews WHERE pull_id=$1 AND user_id=$2 FOR UPDATE`, r.PullID, r.AuthorID).Scan(&pendingID)
	hasPending := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, fmt.Errorf("pull review submit: lock pending: %w", err)
	}
	if hasPending {
		rows, err := tx.QueryContext(ctx,
			`SELECT `+lineCommentColumns+lineCommentFrom+` WHERE c.pending_review_id=$1 ORDER BY c.created_at, c.id`, pendingID)
		if err != nil {
			return nil, nil, fmt.Errorf("pull review submit: list pending: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var c model.PullLineComment
			if err := scanLineComment(rows, &c); err != nil {
				return nil, nil, err
			}
			published = append(published, c)
		}
		if err := rows.Err(); err != nil {
			return nil, nil, fmt.Errorf("pull review submit: list pending: %w", err)
		}
	}
	if r.State == model.PRReviewCommented && strings.TrimSpace(r.Body) == "" && len(published) == 0 {
		return nil, nil, ErrEmptyReview
	}
	state, body := r.State, r.Body
	if err := upsertReview(ctx, tx, r); err != nil {
		return nil, nil, fmt.Errorf("pull review submit: upsert: %w", err)
	}
	if strings.TrimSpace(body) != "" {
		if summary, err = createReviewSummary(ctx, tx, r, state, body); err != nil {
			return nil, nil, fmt.Errorf("pull review submit: summary: %w", err)
		}
	}
	if hasPending {
		if _, err := tx.ExecContext(ctx,
			`UPDATE pull_line_comments SET review_id=$2, pending_review_id=NULL, created_at=NOW(), updated_at=NOW() WHERE pending_review_id=$1`,
			pendingID, r.ID); err != nil {
			return nil, nil, fmt.Errorf("pull review submit: publish comments: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM pull_pending_reviews WHERE id=$1`, pendingID); err != nil {
			return nil, nil, fmt.Errorf("pull review submit: delete pending: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("pull review submit: commit: %w", err)
	}
	return published, summary, nil
}

func (s *PullReviewStore) CountPending(ctx context.Context, pullID, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pull_line_comments c JOIN pull_pending_reviews p ON p.id = c.pending_review_id
		 WHERE p.pull_id=$1 AND p.user_id=$2`, pullID, userID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("pull pending review count: %w", err)
	}
	return n, nil
}

func (s *PullReviewStore) DiscardPending(ctx context.Context, pullID, userID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("pull pending review discard: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := deletePendingReviews(ctx, tx, `pull_id=$1 AND user_id=$2`, pullID, userID); err != nil {
		return err
	}
	return tx.Commit()
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Only the starter of a thread can have been its sole commenter, since nobody else sees a pending comment to reply to it.
func deletePendingReviews(ctx context.Context, tx execer, where string, args ...any) error {
	const owned = `SELECT id FROM pull_pending_reviews WHERE `
	if _, err := tx.ExecContext(ctx, `DELETE FROM pull_line_comments WHERE pending_review_id IN (`+owned+where+`)`, args...); err != nil {
		return fmt.Errorf("pull pending review delete comments: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM pull_review_threads t
		 WHERE EXISTS (SELECT 1 FROM pull_pending_reviews p WHERE (`+where+`) AND p.pull_id = t.pull_id AND p.user_id = t.started_by_id)
		   AND NOT EXISTS (SELECT 1 FROM pull_line_comments c WHERE c.thread_id = t.id)`, args...); err != nil {
		return fmt.Errorf("pull pending review delete threads: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM pull_pending_reviews WHERE `+where, args...); err != nil {
		return fmt.Errorf("pull pending review delete: %w", err)
	}
	return nil
}

func scanPullReview(row interface{ Scan(...any) error }) (model.PullReview, error) {
	var r model.PullReview
	var submittedAt, dismissedAt sql.NullTime
	if err := row.Scan(
		&r.ID, &r.PullID, &r.RepoID, &r.AuthorID, &r.AuthorName,
		&r.State, &r.Body, &submittedAt,
		&r.DismissedBy, &r.DismissedReason, &dismissedAt, &r.CommitSHA, &r.CreatedAt, &r.UpdatedAt, &r.ImportedAuthor, &r.Counts,
	); err != nil {
		return r, err
	}
	if submittedAt.Valid {
		r.SubmittedAt = &submittedAt.Time
	}
	if dismissedAt.Valid {
		r.DismissedAt = &dismissedAt.Time
	}
	return r, nil
}

func (s *PullReviewStore) ListByPull(ctx context.Context, pullID int64) ([]model.PullReview, error) {
	q := `
SELECT id, pull_id, repo_id, author_id, author_name, state, body, submitted_at,
       dismissed_by_name, dismissed_reason, dismissed_at, commit_sha, created_at, updated_at, ` + importedAuthor("pull_reviews") + `, ` + reviewCounts("pull_reviews") + `
FROM pull_reviews WHERE pull_id=$1 ORDER BY created_at ASC`
	rows, err := s.db.QueryContext(ctx, q, pullID)
	if err != nil {
		return nil, fmt.Errorf("pull reviews list: %w", err)
	}
	defer rows.Close()
	var reviews []model.PullReview
	for rows.Next() {
		r, err := scanPullReview(rows)
		if err != nil {
			return nil, err
		}
		reviews = append(reviews, r)
	}
	return reviews, rows.Err()
}

func (s *PullReviewStore) ListByPullIDs(ctx context.Context, pullIDs []int64) (map[int64][]model.PullReview, error) {
	if len(pullIDs) == 0 {
		return map[int64][]model.PullReview{}, nil
	}
	placeholders := make([]string, len(pullIDs))
	args := make([]any, len(pullIDs))
	for i, id := range pullIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	q := fmt.Sprintf(
		`SELECT id, pull_id, repo_id, author_id, author_name, state, body, submitted_at,
		        dismissed_by_name, dismissed_reason, dismissed_at, commit_sha, created_at, updated_at, `+importedAuthor("pull_reviews")+`, `+reviewCounts("pull_reviews")+`
		 FROM pull_reviews WHERE pull_id IN (%s) ORDER BY created_at ASC`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("pull reviews list by ids: %w", err)
	}
	defer rows.Close()
	result := make(map[int64][]model.PullReview)
	for rows.Next() {
		r, err := scanPullReview(rows)
		if err != nil {
			return nil, err
		}
		result[r.PullID] = append(result[r.PullID], r)
	}
	return result, rows.Err()
}

// NoCommit names no commit, so CountApprovals counts nothing for it.
const NoCommit = "-"

// Empty commitSHA counts approvals on any commit. The ghost's reviews count toward neither gate: a deleted
// account's approval is no longer backed by anyone, and nobody can withdraw its request for changes. Imported reviews don't
// either, claimed or not: the source only says that the person gave them.
func (s *PullReviewStore) CountApprovals(ctx context.Context, pullID int64, commitSHA string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pull_reviews WHERE pull_id=$1 AND state='approved' AND `+reviewCounts("pull_reviews")+`
		   AND ($2 = '' OR commit_sha = $2)`,
		pullID, commitSHA,
	).Scan(&count)
	return count, err
}

// The same rules as CountApprovals.
func (s *PullReviewStore) ApproverIDs(ctx context.Context, pullID int64, commitSHA string) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT author_id FROM pull_reviews WHERE pull_id=$1 AND state='approved' AND `+reviewCounts("pull_reviews")+`
		   AND ($2 = '' OR commit_sha = $2)`,
		pullID, commitSHA,
	)
	if err != nil {
		return nil, fmt.Errorf("pull review approvers: %w", err)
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

func (s *PullReviewStore) HasChangesRequested(ctx context.Context, pullID int64) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM pull_reviews WHERE pull_id=$1 AND state='changes_requested' AND `+reviewCounts("pull_reviews")+`)`,
		pullID,
	).Scan(&exists)
	return exists, err
}

func (s *PullReviewStore) ListPullIDsAwaitingReviewer(ctx context.Context, reviewerID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT rv.pull_id`+awaitingUserRequests+`
		 UNION SELECT rt.pull_id`+awaitingTeamRequests,
		reviewerID,
	)
	if err != nil {
		return nil, fmt.Errorf("pull reviews list awaiting reviewer: %w", err)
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

func (s *PullReviewStore) ListReviewRequestsForReviewer(ctx context.Context, reviewerID int64) (map[int64]time.Time, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT pull_id, MIN(created_at) FROM (
		   SELECT rv.pull_id, rv.created_at`+awaitingUserRequests+`
		   UNION ALL SELECT rt.pull_id, rt.created_at`+awaitingTeamRequests+`
		 ) q GROUP BY pull_id`,
		reviewerID,
	)
	if err != nil {
		return nil, fmt.Errorf("pull reviews requested of reviewer: %w", err)
	}
	defer rows.Close()
	m := make(map[int64]time.Time)
	for rows.Next() {
		var pullID int64
		var requestedAt time.Time
		if err := rows.Scan(&pullID, &requestedAt); err != nil {
			return nil, err
		}
		m[pullID] = requestedAt
	}
	return m, rows.Err()
}

func (s *PullReviewStore) RequestReview(ctx context.Context, pullID, repoID, reviewerID int64, reviewerName string) (added bool, err error) {
	err = retryDeadlock(func() error {
		added, err = s.requestReview(ctx, pullID, repoID, reviewerID, reviewerName)
		return err
	})
	return added, err
}

func (s *PullReviewStore) requestReview(ctx context.Context, pullID, repoID, reviewerID int64, reviewerName string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `
UPDATE pull_reviews pr SET author_id = ghost_user_id(), author_name = ia.login || '@' || ia.host
FROM imported_authors ia WHERE ia.id = pr.imported_author_id AND pr.pull_id = $1 AND pr.author_id = $2`, pullID, reviewerID); err != nil {
		return false, err
	}
	const q = `
INSERT INTO pull_reviews (pull_id, repo_id, author_id, author_name, state, body)
VALUES ($1, $2, $3, $4, 'requested', '')
ON CONFLICT (pull_id, author_id) WHERE author_id <> ghost_user_id() DO NOTHING`
	res, err := tx.ExecContext(ctx, q, pullID, repoID, reviewerID, reviewerName)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, tx.Commit()
}

func (s *PullReviewStore) RemoveReviewRequest(ctx context.Context, pullID, reviewerID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM pull_reviews WHERE pull_id = $1 AND author_id = $2 AND state = 'requested'`,
		pullID, reviewerID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *PullReviewStore) GetInPull(ctx context.Context, pullID, reviewID int64) (*model.PullReview, error) {
	r, err := scanPullReview(s.db.QueryRowContext(ctx, `
SELECT id, pull_id, repo_id, author_id, author_name, state, body, submitted_at,
       dismissed_by_name, dismissed_reason, dismissed_at, commit_sha, created_at, updated_at, `+importedAuthor("pull_reviews")+`, `+reviewCounts("pull_reviews")+`
FROM pull_reviews WHERE id = $1 AND pull_id = $2`, reviewID, pullID))
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// False when it no longer holds a request for changes, so two admins dismissing at once record one dismissal.
func (s *PullReviewStore) Dismiss(ctx context.Context, pullID, reviewID int64, byName, reason string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
UPDATE pull_reviews
SET state = 'dismissed', dismissed_by_name = $3, dismissed_reason = $4, dismissed_at = NOW(), updated_at = NOW()
WHERE id = $1 AND pull_id = $2 AND state = 'changes_requested'`, reviewID, pullID, byName, reason)
	if err != nil {
		return false, fmt.Errorf("dismiss pull review: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// MoveCommit makes the reviews of pullID that were given on commit from count as given on to, whose diff starts at base.
func (s *PullReviewStore) MoveCommit(ctx context.Context, pullID int64, from, to, base string) error {
	_, err := s.db.ExecContext(ctx, `
UPDATE pull_reviews
SET commit_sha = CASE WHEN commit_sha = $2 THEN $3 ELSE commit_sha END,
    reviewed_sha = CASE WHEN reviewed_sha = $2 THEN $3 ELSE reviewed_sha END,
    reviewed_base_sha = CASE WHEN reviewed_sha = $2 THEN $4 ELSE reviewed_base_sha END
WHERE pull_id = $1 AND $2 IN (commit_sha, reviewed_sha)`, pullID, from, to, base)
	return err
}

func (s *PullReviewStore) LastReviewed(ctx context.Context, pullID, userID int64) (c model.ReviewedCommit, at time.Time, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT reviewed_sha, reviewed_base_sha, reviewed_at FROM pull_reviews WHERE pull_id = $1 AND author_id = $2 AND reviewed_at IS NOT NULL`,
		pullID, userID).Scan(&c.SHA, &c.BaseSHA, &at)
	return c, at, err
}
