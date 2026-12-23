package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type CommentStore struct{ db *sql.DB }

func NewCommentStore(db *sql.DB) *CommentStore { return &CommentStore{db: db} }

var ErrCommentParentGone = errors.New("the comment replied to no longer exists")

// author is the expression for the author's name: the stored copy, or the joined user's current one.
func commentColumns(author string) string {
	return `c.id, c.repo_id, c.issue_id, c.pull_id, c.parent_id, c.review_id, c.review_state, c.resolved_by_id, c.resolved_by_name, c.resolved_at, c.author_id, ` + author + `, c.body, c.deleted_at, c.created_at, c.updated_at`
}

var commentSelect = `SELECT ` + commentColumns("u.username") + ` FROM comments c JOIN users u ON c.author_id = u.id `

func scanComment(row rowScanner, c *model.Comment) error {
	return row.Scan(&c.ID, &c.RepoID, &c.IssueID, &c.PullID, &c.ParentID, &c.ReviewID, &c.ReviewState, &c.ResolvedByID, &c.ResolvedByName, &c.ResolvedAt, &c.AuthorID, &c.AuthorName, &c.Body, &c.DeletedAt, &c.CreatedAt, &c.UpdatedAt)
}

func (s *CommentStore) Create(ctx context.Context, c *model.Comment) error {
	return createComment(ctx, s.db, c)
}

// CreateResolving posts the reply c and resolves its conversation as the reply's author.
func (s *CommentStore) CreateResolving(ctx context.Context, c *model.Comment) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("comment create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := createComment(ctx, tx, c); err != nil {
		return err
	}
	if err := resolveConversation(ctx, tx, *c.ParentID, c.AuthorID, c.AuthorName); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *CommentStore) Resolve(ctx context.Context, id, byID int64, byName string) error {
	return resolveConversation(ctx, s.db, id, byID, byName)
}

func resolveConversation(ctx context.Context, db execer, id, byID int64, byName string) error {
	_, err := db.ExecContext(ctx,
		`UPDATE comments SET resolved_by_id = $2, resolved_by_name = $3, resolved_at = NOW()
		 WHERE id = $1 AND parent_id IS NULL AND resolved_at IS NULL`, id, byID, byName)
	if err != nil {
		return fmt.Errorf("comment resolve: %w", err)
	}
	return nil
}

func (s *CommentStore) Unresolve(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE comments SET resolved_by_id = NULL, resolved_by_name = '', resolved_at = NULL WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("comment unresolve: %w", err)
	}
	return nil
}

func createComment(ctx context.Context, db queryRower, c *model.Comment) error {
	var issueID, pullID sql.NullInt64
	if c.IssueID != nil && *c.IssueID != 0 {
		issueID = sql.NullInt64{Int64: *c.IssueID, Valid: true}
	}
	if c.PullID != nil && *c.PullID != 0 {
		pullID = sql.NullInt64{Int64: *c.PullID, Valid: true}
	}

	err := scanComment(db.QueryRowContext(ctx,
		`INSERT INTO comments AS c (repo_id, issue_id, pull_id, parent_id, author_id, author_name, body)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING `+commentColumns("c.author_name"),
		c.RepoID, issueID, pullID, c.ParentID, c.AuthorID, c.AuthorName, c.Body), c)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.ConstraintName == "comments_parent_id_fkey" {
		return ErrCommentParentGone
	}
	if err != nil {
		return fmt.Errorf("comment create: %w", err)
	}
	return nil
}

// Doesn't find a deleted comment, even while its replies keep the row; GetConversation does.
func (s *CommentStore) GetByID(ctx context.Context, id int64) (*model.Comment, error) {
	var c model.Comment
	if err := scanComment(s.db.QueryRowContext(ctx, commentSelect+`WHERE c.id = $1 AND c.deleted_at IS NULL`, id), &c); err != nil {
		return nil, fmt.Errorf("comment get by id: %w", err)
	}
	return &c, nil
}

// GetConversation returns the first comment of the conversation that id belongs to, which may be deleted.
func (s *CommentStore) GetConversation(ctx context.Context, id int64) (*model.Comment, error) {
	var c model.Comment
	if err := scanComment(s.db.QueryRowContext(ctx,
		commentSelect+`WHERE c.id = (SELECT COALESCE(parent_id, id) FROM comments WHERE id = $1)`, id), &c); err != nil {
		return nil, fmt.Errorf("comment get conversation: %w", err)
	}
	return &c, nil
}

// createReviewSummary runs in the transaction that submits the review, so its created_at equals the submitted_at that
// NOW() gives a review recorded there. sameSummary relies on it.
func createReviewSummary(ctx context.Context, db queryRower, r *model.PullReview, state model.PRReviewState, body string) (*model.Comment, error) {
	var c model.Comment
	err := scanComment(db.QueryRowContext(ctx,
		`INSERT INTO comments AS c (repo_id, pull_id, author_id, author_name, body, review_id, review_state)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING `+commentColumns("c.author_name"),
		r.RepoID, r.PullID, r.AuthorID, r.AuthorName, body, r.ID, state), &c)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// sameSummary matches comment c to the review v it summarizes while v still stands: a later review
// by the same person keeps the row's ID and moves its date.
const sameSummary = `v.id = c.review_id AND COALESCE(v.submitted_at, v.created_at) = c.created_at`

// Update also keeps pull_reviews.body in step when the comment is a review's current summary.
func (s *CommentStore) Update(ctx context.Context, id int64, body string) (*model.Comment, error) {
	var c model.Comment
	err := scanComment(s.db.QueryRowContext(ctx,
		`WITH review AS (
			UPDATE pull_reviews v SET body = $2, updated_at = NOW() FROM comments c WHERE c.id = $1 AND `+sameSummary+`
		 )
		 UPDATE comments c SET body = $2, updated_at = NOW() WHERE c.id = $1 AND c.deleted_at IS NULL
		 RETURNING `+commentColumns("c.author_name"), id, body), &c)
	if err != nil {
		return nil, fmt.Errorf("comment update: %w", err)
	}
	return &c, nil
}

func (s *CommentStore) ListByIssue(ctx context.Context, issueID int64) ([]model.Comment, error) {
	return s.list(ctx, `WHERE c.issue_id = $1 AND c.deleted_at IS NULL ORDER BY c.created_at ASC`, issueID)
}

func (s *CommentStore) ListByPull(ctx context.Context, pullID int64) ([]model.Comment, error) {
	return s.list(ctx, `WHERE c.pull_id = $1 AND c.deleted_at IS NULL ORDER BY c.created_at ASC, c.id`, pullID)
}

// ListConversationsByPull also returns the deleted comments that replies still hang from.
func (s *CommentStore) ListConversationsByPull(ctx context.Context, pullID int64) ([]model.Comment, error) {
	return s.list(ctx, `WHERE c.pull_id = $1 ORDER BY c.created_at ASC, c.id`, pullID)
}

// CountConversations leaves out threads that hold only pending comments, whoever wrote them.
func (s *CommentStore) CountConversations(ctx context.Context, pullID int64) (model.ConversationCounts, error) {
	var c model.ConversationCounts
	var last sql.NullTime
	err := s.db.QueryRowContext(ctx, `
		WITH general AS (
			SELECT COUNT(*) FILTER (WHERE parent_id IS NULL) AS total,
				COUNT(*) FILTER (WHERE parent_id IS NULL AND resolved_at IS NULL) AS unresolved,
				MAX(created_at) FILTER (WHERE deleted_at IS NULL) AS last
			FROM comments WHERE pull_id = $1
		), code AS (
			SELECT COUNT(DISTINCT t.id) AS total,
				COUNT(DISTINCT t.id) FILTER (WHERE t.resolved_at IS NULL) AS unresolved,
				MAX(c.created_at) AS last
			FROM pull_review_threads t
			JOIN pull_line_comments c ON c.thread_id = t.id AND c.pending_review_id IS NULL
			WHERE t.pull_id = $1
		)
		SELECT general.total + code.total, general.unresolved + code.unresolved, code.unresolved, GREATEST(general.last, code.last)
		FROM general, code`, pullID).Scan(&c.Total, &c.Unresolved, &c.UnresolvedOnCode, &last)
	if err != nil {
		return c, fmt.Errorf("count conversations: %w", err)
	}
	c.LastCommentAt = last.Time
	return c, nil
}

func (s *CommentStore) ListConversation(ctx context.Context, id int64) ([]model.Comment, error) {
	return s.list(ctx, `JOIN (SELECT COALESCE(parent_id, id) AS id FROM comments WHERE id = $1) first
		ON first.id IN (c.id, c.parent_id) ORDER BY c.created_at ASC, c.id`, id)
}

func (s *CommentStore) list(ctx context.Context, where string, arg int64) ([]model.Comment, error) {
	rows, err := s.db.QueryContext(ctx, commentSelect+where, arg)
	if err != nil {
		return nil, fmt.Errorf("comment list: %w", err)
	}
	defer rows.Close()
	var comments []model.Comment
	for rows.Next() {
		var c model.Comment
		if err := scanComment(rows, &c); err != nil {
			return nil, err
		}
		comments = append(comments, c)
	}
	return comments, rows.Err()
}

func (s *CommentStore) CountByPullIDs(ctx context.Context, pullIDs []int64) (map[int64]int, error) {
	if len(pullIDs) == 0 {
		return map[int64]int{}, nil
	}
	placeholders := make([]string, len(pullIDs))
	args := make([]any, len(pullIDs))
	for i, id := range pullIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf(
		`SELECT pull_id, COUNT(*) FROM comments
		 WHERE pull_id IN (%s) AND deleted_at IS NULL GROUP BY pull_id`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("comment count by pull ids: %w", err)
	}
	defer rows.Close()
	result := make(map[int64]int)
	for rows.Next() {
		var pullID int64
		var count int
		if err := rows.Scan(&pullID, &count); err != nil {
			return nil, err
		}
		result[pullID] = count
	}
	return result, rows.Err()
}

func (s *CommentStore) CountByIssueIDs(ctx context.Context, issueIDs []int64) (map[int64]int, error) {
	if len(issueIDs) == 0 {
		return map[int64]int{}, nil
	}
	placeholders := make([]string, len(issueIDs))
	args := make([]any, len(issueIDs))
	for i, id := range issueIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	query := fmt.Sprintf(
		`SELECT issue_id, COUNT(*) FROM comments
		 WHERE issue_id IN (%s) AND deleted_at IS NULL GROUP BY issue_id`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("comment count by issue ids: %w", err)
	}
	defer rows.Close()
	result := make(map[int64]int)
	for rows.Next() {
		var issueID int64
		var count int
		if err := rows.Scan(&issueID, &count); err != nil {
			return nil, err
		}
		result[issueID] = count
	}
	return result, rows.Err()
}

// Delete keeps the row, emptied, while replies hang from it, and drops an emptied first comment with its last reply.
// Its mentions and reactions go either way, so the queries that join them need no check for deleted comments.
func (s *CommentStore) Delete(ctx context.Context, id int64) (conversationGone bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("comment delete: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// The lock makes a reply being posted wait, or this wait for it, so no reply goes with a comment thought to be alone.
	var rootID int64
	err = tx.QueryRowContext(ctx,
		`SELECT id FROM comments WHERE id = (SELECT COALESCE(parent_id, id) FROM comments WHERE id = $1 AND deleted_at IS NULL) FOR UPDATE`,
		id).Scan(&rootID)
	if err != nil {
		return false, fmt.Errorf("comment delete: lock: %w", err)
	}
	if id != rootID {
		if _, err := tx.ExecContext(ctx, `DELETE FROM comments WHERE id = $1`, id); err != nil {
			return false, fmt.Errorf("comment delete: %w", err)
		}
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM comments c WHERE c.id = $1 AND ($2 OR c.deleted_at IS NOT NULL)
		   AND NOT EXISTS (SELECT 1 FROM comments r WHERE r.parent_id = c.id)`, rootID, id == rootID)
	if err != nil {
		return false, fmt.Errorf("comment delete: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("comment delete: %w", err)
	}
	if n == 0 && id == rootID {
		for _, q := range []string{
			`DELETE FROM mentions WHERE comment_id = $1`,
			`DELETE FROM reactions WHERE comment_id = $1`,
			`UPDATE comments SET body = '', deleted_at = NOW(), updated_at = NOW() WHERE id = $1`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return false, fmt.Errorf("comment delete: empty: %w", err)
			}
		}
	}
	return n > 0, tx.Commit()
}
