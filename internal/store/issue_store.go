package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// IssueStore provides database operations for issues.
type IssueStore struct {
	db *sql.DB
}

// NewIssueStore creates an IssueStore backed by the given database.
func NewIssueStore(database *sql.DB) *IssueStore {
	return &IssueStore{db: database}
}

func (s *IssueStore) Create(ctx context.Context, issue *model.Issue) error {
	if issue.Visibility == "" {
		issue.Visibility = "public"
	}
	// Get next number for repo
	var num int
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(number), 0) + 1 FROM issues WHERE repo_id = $1`,
		issue.RepoID,
	).Scan(&num)
	if err != nil {
		return fmt.Errorf("issue next num: %w", err)
	}
	issue.Number = num

	now := time.Now().UTC()
	err = s.db.QueryRowContext(ctx,
		`INSERT INTO issues (repo_id, number, author_id, title, body, state, visibility, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
		issue.RepoID, issue.Number, issue.AuthorID, issue.Title, issue.Body,
		string(issue.State), issue.Visibility, now, now,
	).Scan(&issue.ID)
	if err != nil {
		return fmt.Errorf("issue create: %w", err)
	}
	issue.CreatedAt = now
	issue.UpdatedAt = now
	return nil
}

// DeleteByID removes an issue; its label, assignee and event rows cascade.
func (s *IssueStore) DeleteByID(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM issues WHERE id = $1`, id)
	return err
}

func (s *IssueStore) List(ctx context.Context, repoID int64) ([]model.Issue, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT i.id, i.repo_id, i.number, i.author_id,
		        COALESCE(u.username, '') AS author_name,
		        i.title, i.body, i.state, i.priority,
		        i.milestone_id, i.visibility, i.created_at, i.updated_at, i.closed_at,
		        i.is_pinned, i.is_locked, i.locked_at, COALESCE(i.close_reason, '')
		 FROM issues i
		 LEFT JOIN users u ON u.id = i.author_id
		 WHERE i.repo_id = $1
		 ORDER BY i.created_at DESC`,
		repoID,
	)
	if err != nil {
		return nil, fmt.Errorf("issue list: %w", err)
	}
	defer rows.Close()
	issues, err := scanIssueRows(rows)
	if err != nil {
		return nil, fmt.Errorf("issue list: %w", err)
	}
	return issues, nil
}

// issueVisibleTo is the private-issue rule as a SQL predicate on issues alias
// i for the user ID in placeholder u: its author and whoever RepoService.CanWrite
// lets in. Issue pages and search share it.
func issueVisibleTo(i, u string) string {
	return `(` + i + `.visibility = 'public' OR ` + i + `.author_id = ` + u +
		` OR EXISTS (SELECT 1 FROM repositories ir WHERE ir.id = ` + i + `.repo_id AND ` + ownedBy("ir", u) + `)` +
		` OR EXISTS (SELECT 1 FROM permissions iperm WHERE iperm.user_id = ` + u + ` AND iperm.repo_id = ` + i + `.repo_id` +
		` AND iperm.role IN ('admin','writer'))` +
		` OR EXISTS (SELECT 1 FROM repositories tr_r WHERE tr_r.id = ` + i + `.repo_id AND ` + teamGrants("tr_r", u, `'admin','writer'`) + `))`
}

// GetByNumber returns a single issue by repo + number.
// If visibleToUserID is nil, only public issues are returned.
// If visibleToUserID is set, a private issue is also returned when
// issueVisibleTo lets that user see it.
func (s *IssueStore) GetByNumber(ctx context.Context, repoID int64, number int, visibleToUserID *int64) (*model.Issue, error) {
	visClause := `AND ` + issueVisibleTo("i", "$3")
	args := []interface{}{repoID, number, viewerID(visibleToUserID)}

	q := fmt.Sprintf(`
		SELECT i.id, i.repo_id, i.number, i.author_id,
		       COALESCE(u.username, '') AS author_name,
		       i.title, i.body, i.state, i.priority,
		       i.milestone_id, i.visibility,
		       i.created_at, i.updated_at, i.closed_at,
		       i.is_pinned, i.is_locked, i.locked_at, COALESCE(i.close_reason, '')
		FROM issues i
		LEFT JOIN users u ON u.id = i.author_id
		WHERE i.repo_id = $1 AND i.number = $2
		%s
		LIMIT 1`, visClause)

	var iss model.Issue
	var closedAt, lockedAt sql.NullTime
	var milestoneID sql.NullInt64
	var priority sql.NullString
	err := s.db.QueryRowContext(ctx, q, args...).Scan(
		&iss.ID, &iss.RepoID, &iss.Number, &iss.AuthorID, &iss.AuthorName,
		&iss.Title, &iss.Body, &iss.State, &priority,
		&milestoneID, &iss.Visibility,
		&iss.CreatedAt, &iss.UpdatedAt, &closedAt,
		&iss.IsPinned, &iss.IsLocked, &lockedAt, &iss.CloseReason,
	)
	if err != nil {
		return nil, fmt.Errorf("issue get: %w", err)
	}
	if closedAt.Valid {
		iss.ClosedAt = &closedAt.Time
	}
	if lockedAt.Valid {
		iss.LockedAt = &lockedAt.Time
	}
	if milestoneID.Valid {
		iss.MilestoneID = &milestoneID.Int64
	}
	if priority.Valid {
		iss.Priority = &priority.String
	}
	return &iss, nil
}

// GetByNumberUnfiltered returns an issue regardless of visibility.
// Use only in internal service operations that have already enforced their own authorization.
func (s *IssueStore) GetByNumberUnfiltered(ctx context.Context, repoID int64, number int) (*model.Issue, error) {
	var iss model.Issue
	var closedAt, lockedAt sql.NullTime
	var milestoneID sql.NullInt64
	var priority sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT i.id, i.repo_id, i.number, i.author_id,
		       COALESCE(u.username, '') AS author_name,
		       i.title, i.body, i.state, i.priority,
		       i.milestone_id, i.visibility,
		       i.created_at, i.updated_at, i.closed_at,
		       i.is_pinned, i.is_locked, i.locked_at, COALESCE(i.close_reason, '')
		FROM issues i
		LEFT JOIN users u ON u.id = i.author_id
		WHERE i.repo_id = $1 AND i.number = $2
		LIMIT 1`,
		repoID, number,
	).Scan(
		&iss.ID, &iss.RepoID, &iss.Number, &iss.AuthorID, &iss.AuthorName,
		&iss.Title, &iss.Body, &iss.State, &priority,
		&milestoneID, &iss.Visibility,
		&iss.CreatedAt, &iss.UpdatedAt, &closedAt,
		&iss.IsPinned, &iss.IsLocked, &lockedAt, &iss.CloseReason,
	)
	if err != nil {
		return nil, fmt.Errorf("issue get: %w", err)
	}
	if closedAt.Valid {
		iss.ClosedAt = &closedAt.Time
	}
	if lockedAt.Valid {
		iss.LockedAt = &lockedAt.Time
	}
	if milestoneID.Valid {
		iss.MilestoneID = &milestoneID.Int64
	}
	if priority.Valid {
		iss.Priority = &priority.String
	}
	return &iss, nil
}

// ListByRepo returns issues for the given repo, filtered by optional state and visibility.
// If visibleToUserID is nil, only public issues are returned.
// If visibleToUserID is set, private issues that issueVisibleTo lets that user see are
// returned too.
func (s *IssueStore) ListByRepo(ctx context.Context, repoID int64, state *string, visibleToUserID *int64, page, pageSize int) ([]model.Issue, error) {
	offset := (page - 1) * pageSize

	visClause := `AND ` + issueVisibleTo("i", "$2")
	args := []interface{}{repoID, viewerID(visibleToUserID)}
	argIdx := 3

	stateClause := ""
	if state != nil {
		stateClause = fmt.Sprintf(" AND i.state = $%d", argIdx)
		args = append(args, *state)
		argIdx++
	}

	args = append(args, pageSize, offset)
	limitClause := fmt.Sprintf(" LIMIT $%d OFFSET $%d", argIdx, argIdx+1)

	q := fmt.Sprintf(`
		SELECT i.id, i.repo_id, i.number, i.author_id,
		       COALESCE(u.username, '') AS author_name,
		       i.title, i.body, i.state, i.priority,
		       i.milestone_id, i.visibility,
		       i.created_at, i.updated_at, i.closed_at,
		       i.is_pinned, i.is_locked, i.locked_at, COALESCE(i.close_reason, '')
		FROM issues i
		LEFT JOIN users u ON u.id = i.author_id
		WHERE i.repo_id = $1
		%s
		%s
		ORDER BY i.created_at DESC
		%s`, visClause, stateClause, limitClause)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("issue list by repo: %w", err)
	}
	defer rows.Close()
	return scanIssueRows(rows)
}

// LinkToPull links an issue to a pull by hand, which also makes a keyword link
// manual so that editing the PR text no longer removes it.
func (s *IssueStore) LinkToPull(ctx context.Context, pullID, issueID int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO pull_issue_links (pull_id, issue_id, source) VALUES ($1, $2, 'manual')
		 ON CONFLICT (pull_id, issue_id) DO UPDATE SET source = 'manual'`,
		pullID, issueID)
	if err != nil {
		return fmt.Errorf("link issue to pull: %w", err)
	}
	return nil
}

func (s *IssueStore) UnlinkFromPull(ctx context.Context, pullID, issueID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM pull_issue_links WHERE pull_id = $1 AND issue_id = $2`,
		pullID, issueID)
	if err != nil {
		return fmt.Errorf("unlink issue from pull: %w", err)
	}
	return nil
}

// ReplaceKeywordLinks makes issueIDs the pull's keyword links. Manual links are
// left alone, including those to issues in issueIDs.
func (s *IssueStore) ReplaceKeywordLinks(ctx context.Context, pullID int64, issueIDs []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("replace keyword links begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if issueIDs == nil {
		issueIDs = []int64{} // nil would bind as NULL, and NOT (x = ANY(NULL)) deletes nothing
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM pull_issue_links WHERE pull_id = $1 AND source = 'keyword' AND NOT (issue_id = ANY($2))`,
		pullID, issueIDs,
	); err != nil {
		return fmt.Errorf("replace keyword links delete: %w", err)
	}
	for _, id := range issueIDs {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO pull_issue_links (pull_id, issue_id, source) VALUES ($1, $2, 'keyword') ON CONFLICT DO NOTHING`,
			pullID, id,
		); err != nil {
			return fmt.Errorf("replace keyword links insert: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("replace keyword links commit: %w", err)
	}
	return nil
}

// LinkedIssueIDs returns every issue linked to a pull, in any repo.
func (s *IssueStore) LinkedIssueIDs(ctx context.Context, pullID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT issue_id FROM pull_issue_links WHERE pull_id = $1 ORDER BY issue_id`, pullID)
	if err != nil {
		return nil, fmt.Errorf("linked issue ids: %w", err)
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

// ListLinkedToPull returns the issues linked to a pull, in any repo the user can
// read, that issueVisibleTo lets the user see. A nil user sees only public issues
// in public repos.
func (s *IssueStore) ListLinkedToPull(ctx context.Context, pullID int64, visibleToUserID *int64) ([]model.Issue, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.repo_id, i.number, i.author_id,
		       COALESCE(u.username, '') AS author_name,
		       i.title, i.body, i.state, i.priority,
		       i.milestone_id, i.visibility,
		       i.created_at, i.updated_at, i.closed_at,
		       i.is_pinned, i.is_locked, i.locked_at, COALESCE(i.close_reason, ''),
		       ir.owner_name, ir.name
		FROM issues i
		LEFT JOIN users u ON u.id = i.author_id
		JOIN pull_issue_links pil ON pil.issue_id = i.id
		JOIN repositories ir ON ir.id = i.repo_id AND ir.deleted_at IS NULL
		WHERE pil.pull_id = $1 AND `+readableBy("ir", "$2")+` AND `+issueVisibleTo("i", "$2")+`
		ORDER BY i.repo_id = (SELECT repo_id FROM pull_requests WHERE id = $1) DESC, ir.owner_name, ir.name, i.number`,
		pullID, viewerID(visibleToUserID))
	if err != nil {
		return nil, fmt.Errorf("issue list linked to pull: %w", err)
	}
	defer rows.Close()
	issues := []model.Issue{}
	for rows.Next() {
		var iss model.Issue
		var closedAt, lockedAt sql.NullTime
		var milestoneID sql.NullInt64
		var priority sql.NullString
		if err := rows.Scan(
			&iss.ID, &iss.RepoID, &iss.Number, &iss.AuthorID,
			&iss.AuthorName, &iss.Title, &iss.Body, &iss.State, &priority,
			&milestoneID, &iss.Visibility, &iss.CreatedAt, &iss.UpdatedAt, &closedAt,
			&iss.IsPinned, &iss.IsLocked, &lockedAt, &iss.CloseReason,
			&iss.RepoOwner, &iss.RepoName,
		); err != nil {
			return nil, err
		}
		if closedAt.Valid {
			iss.ClosedAt = &closedAt.Time
		}
		if lockedAt.Valid {
			iss.LockedAt = &lockedAt.Time
		}
		if milestoneID.Valid {
			iss.MilestoneID = &milestoneID.Int64
		}
		if priority.Valid {
			iss.Priority = &priority.String
		}
		issues = append(issues, iss)
	}
	return issues, rows.Err()
}

// GetByID returns an issue regardless of visibility, for callers that enforce
// their own authorization.
func (s *IssueStore) GetByID(ctx context.Context, id int64) (*model.Issue, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.repo_id, i.number, i.author_id,
		       COALESCE(u.username, '') AS author_name,
		       i.title, i.body, i.state, i.priority,
		       i.milestone_id, i.visibility,
		       i.created_at, i.updated_at, i.closed_at,
		       i.is_pinned, i.is_locked, i.locked_at, COALESCE(i.close_reason, '')
		FROM issues i
		LEFT JOIN users u ON u.id = i.author_id
		WHERE i.id = $1`, id)
	if err != nil {
		return nil, fmt.Errorf("issue get by id: %w", err)
	}
	defer rows.Close()
	issues, err := scanIssueRows(rows)
	if err != nil {
		return nil, fmt.Errorf("issue get by id: %w", err)
	}
	if len(issues) == 0 {
		return nil, fmt.Errorf("issue get by id: %w", sql.ErrNoRows)
	}
	return &issues[0], nil
}

// UpdateState opens or closes an issue without recording an event. reason is stored on a close, completed when empty.
func (s *IssueStore) UpdateState(ctx context.Context, id int64, state model.IssueState, reason string) error {
	now := time.Now().UTC()
	if state == model.IssueStateClosed {
		if reason == "" {
			reason = model.IssueCloseCompleted
		}
		_, err := s.db.ExecContext(ctx,
			`UPDATE issues SET state = $1, closed_at = $2, updated_at = $3, close_reason = $5 WHERE id = $4`,
			string(state), sql.NullTime{Time: now, Valid: true}, now, id, reason,
		)
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE issues SET state = $1, closed_at = NULL, updated_at = $2, close_reason = NULL WHERE id = $3`,
		string(state), now, id,
	)
	return err
}

func (s *IssueStore) UpdatePriority(ctx context.Context, id int64, priority *string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE issues SET priority = $1, updated_at = NOW() WHERE id = $2`,
		priority, id,
	)
	return err
}

func (s *IssueStore) UpdateTitle(ctx context.Context, id int64, title string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE issues SET title = $1, updated_at = NOW() WHERE id = $2`,
		title, id,
	)
	return err
}

func (s *IssueStore) UpdateBody(ctx context.Context, id int64, body string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE issues SET body = $1, updated_at = NOW() WHERE id = $2`,
		body, id,
	)
	return err
}

// CountPinnedByRepo returns the number of currently pinned issues in a repo.
func (s *IssueStore) CountPinnedByRepo(ctx context.Context, repoID int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM issues WHERE repo_id = $1 AND is_pinned = TRUE`,
		repoID,
	).Scan(&count)
	return count, err
}

// CountOpen counts a repo's open issues that issueVisibleTo lets the user see.
// A nil user counts only public issues.
func (s *IssueStore) CountOpen(ctx context.Context, repoID int64, visibleToUserID *int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM issues i WHERE i.repo_id = $1 AND i.state = 'open' AND `+issueVisibleTo("i", "$2"),
		repoID, viewerID(visibleToUserID),
	).Scan(&n)
	return n, err
}

// SetPinned pins or unpins an issue.
func (s *IssueStore) SetPinned(ctx context.Context, issueID int64, pinned bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE issues SET is_pinned = $1, updated_at = NOW() WHERE id = $2`,
		pinned, issueID,
	)
	return err
}

// SetLocked locks or unlocks an issue. When locking, locked_at is set to NOW(); when unlocking it is cleared.
func (s *IssueStore) SetLocked(ctx context.Context, issueID int64, locked bool) error {
	if locked {
		_, err := s.db.ExecContext(ctx,
			`UPDATE issues SET is_locked = TRUE, locked_at = NOW(), updated_at = NOW() WHERE id = $1`,
			issueID,
		)
		return err
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE issues SET is_locked = FALSE, locked_at = NULL, updated_at = NOW() WHERE id = $1`,
		issueID,
	)
	return err
}

// ListPinned returns a repo's pinned issues that issueVisibleTo lets the user
// see, ordered by number ascending. A nil user sees only public issues.
func (s *IssueStore) ListPinned(ctx context.Context, repoID int64, visibleToUserID *int64) ([]model.Issue, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT i.id, i.repo_id, i.number, i.author_id,
		        COALESCE(u.username, '') AS author_name,
		        i.title, i.body, i.state, i.priority,
		        i.milestone_id, i.visibility, i.created_at, i.updated_at, i.closed_at,
		        i.is_pinned, i.is_locked, i.locked_at, COALESCE(i.close_reason, '')
		 FROM issues i
		 LEFT JOIN users u ON u.id = i.author_id
		 WHERE i.repo_id = $1 AND i.is_pinned = TRUE AND `+issueVisibleTo("i", "$2")+`
		 ORDER BY i.number ASC`,
		repoID, viewerID(visibleToUserID),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanIssueRows(rows)
}

func scanIssueRows(rows *sql.Rows) ([]model.Issue, error) {
	return scanIssueRowsCounted(rows, nil)
}

// scanIssueRowsCounted also reads a trailing COUNT(*) OVER () column into total when it is non-nil.
func scanIssueRowsCounted(rows *sql.Rows, total *int) ([]model.Issue, error) {
	issues := []model.Issue{}
	for rows.Next() {
		var iss model.Issue
		var closedAt, lockedAt sql.NullTime
		var milestoneID sql.NullInt64
		var priority sql.NullString
		dest := []any{
			&iss.ID, &iss.RepoID, &iss.Number, &iss.AuthorID,
			&iss.AuthorName, &iss.Title, &iss.Body, &iss.State, &priority,
			&milestoneID, &iss.Visibility, &iss.CreatedAt, &iss.UpdatedAt, &closedAt,
			&iss.IsPinned, &iss.IsLocked, &lockedAt, &iss.CloseReason,
		}
		if total != nil {
			dest = append(dest, total)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if closedAt.Valid {
			iss.ClosedAt = &closedAt.Time
		}
		if lockedAt.Valid {
			iss.LockedAt = &lockedAt.Time
		}
		if milestoneID.Valid {
			iss.MilestoneID = &milestoneID.Int64
		}
		if priority.Valid {
			iss.Priority = &priority.String
		}
		issues = append(issues, iss)
	}
	return issues, rows.Err()
}

func (s *IssueStore) CountCreatedSince(ctx context.Context, repoID int64, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM issues WHERE repo_id = $1 AND created_at >= $2`,
		repoID, since,
	).Scan(&n)
	return n, err
}

func (s *IssueStore) CountClosedSince(ctx context.Context, repoID int64, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM issues WHERE repo_id = $1 AND closed_at >= $2`,
		repoID, since,
	).Scan(&n)
	return n, err
}

func (s *IssueStore) WeeklyCreated(ctx context.Context, repoID int64, weeks int) ([]int, error) {
	weeks = clampWeeks(weeks)
	const q = `
		WITH w AS (
			SELECT generate_series(
				date_trunc('week', (NOW() AT TIME ZONE 'UTC') - ($2::int - 1) * interval '1 week'),
				date_trunc('week', (NOW() AT TIME ZONE 'UTC')),
				interval '1 week'
			) AS ws
		)
		SELECT COALESCE(COUNT(i.id), 0)::int
		FROM w
		LEFT JOIN issues i ON date_trunc('week', i.created_at AT TIME ZONE 'UTC') = w.ws AND i.repo_id = $1
		GROUP BY w.ws
		ORDER BY w.ws ASC
	`
	rows, err := s.db.QueryContext(ctx, q, repoID, weeks)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// Soft-deleted repos are excluded so the count matches the heatmap's visibility rule.
func (s *IssueStore) CountOpenAssignedTo(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT i.id)
		 FROM issues i
		 JOIN repositories r ON r.id = i.repo_id
		 JOIN issue_assignees a ON a.issue_id = i.id
		 WHERE i.state = 'open' AND r.deleted_at IS NULL AND a.user_id = $1
		   AND `+readableBy("r", "$1")+` AND `+issueVisibleTo("i", "$1"),
		userID,
	).Scan(&n)
	return n, err
}

// CountDueThisWeekAssignedTo counts open issues assigned to the user whose
// milestone has a due date within the next seven days.
func (s *IssueStore) CountDueThisWeekAssignedTo(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT i.id)
		 FROM issues i
		 JOIN repositories r ON r.id = i.repo_id
		 JOIN issue_assignees a ON a.issue_id = i.id
		 JOIN milestones m ON m.id = i.milestone_id
		 WHERE i.state = 'open' AND r.deleted_at IS NULL AND a.user_id = $1
		   AND `+readableBy("r", "$1")+` AND `+issueVisibleTo("i", "$1")+`
		   AND m.due_date IS NOT NULL
		   AND m.due_date >= NOW() AND m.due_date < NOW() + INTERVAL '7 days'`,
		userID,
	).Scan(&n)
	return n, err
}

type IssueListItem struct {
	ID           int64
	Number       int
	Title        string
	State        string
	AuthorID     int64
	AuthorName   string
	Priority     *string
	Visibility   string // "public" | "private"
	RepoFullName string // "<owner_name>/<repo_name>"
	UpdatedAt    time.Time
	CreatedAt    time.Time
	CloseReason  string
}

// AssignedAtForUser returns a map of issue_id → assignment created_at for all
// open issues assigned to userID. Used alongside ListOpenAssignedToUser to
// populate WaitingSince without changing the shared IssueListItem type.
func (s *IssueStore) AssignedAtForUser(ctx context.Context, userID int64) (map[int64]time.Time, error) {
	const q = `
		SELECT a.issue_id, a.created_at
		FROM issue_assignees a
		JOIN issues i         ON i.id = a.issue_id
		JOIN repositories r   ON r.id = i.repo_id
		WHERE a.user_id = $1 AND i.state = 'open' AND r.deleted_at IS NULL
	`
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

func (s *IssueStore) ListOpenAssignedToUser(ctx context.Context, userID int64) ([]IssueListItem, error) {
	q := `
		SELECT i.id, i.number, i.title, i.state, i.author_id,
		       r.owner_name || '/' || r.name AS repo_full_name,
		       i.updated_at
		FROM issues i
		JOIN issue_assignees a ON a.issue_id = i.id
		JOIN repositories r    ON r.id = i.repo_id
		WHERE a.user_id = $1 AND i.state = 'open' AND r.deleted_at IS NULL
		  AND ` + readableBy("r", "$1") + ` AND ` + issueVisibleTo("i", "$1") + `
		ORDER BY i.updated_at DESC
		LIMIT 50
	`
	rows, err := s.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IssueListItem
	for rows.Next() {
		var it IssueListItem
		if err := rows.Scan(&it.ID, &it.Number, &it.Title, &it.State, &it.AuthorID, &it.RepoFullName, &it.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// mode is "created" or "assigned"; state is "open" or "closed". For "mentioned", use ListByIDs.
func (s *IssueStore) ListForUser(ctx context.Context, userID int64, mode, state string) ([]IssueListItem, error) {
	join, cond := "", ""
	switch mode {
	case "assigned":
		join = `JOIN issue_assignees ia ON ia.issue_id = i.id`
		cond = `ia.user_id = $1`
	default: // "created"
		cond = `i.author_id = $1`
	}
	q := `SELECT DISTINCT i.id, i.number, i.title, i.state, i.author_id,
	             au.username AS author_name, i.priority, i.visibility,
	             r.owner_name || '/' || r.name AS repo_full_name, i.updated_at, i.created_at, COALESCE(i.close_reason, '')
	      FROM issues i
	      JOIN repositories r ON r.id = i.repo_id
	      JOIN users au       ON au.id = i.author_id
	      ` + join + `
	      WHERE r.deleted_at IS NULL AND i.state = $2 AND ` + cond + `
	        AND ` + readableBy("r", "$1") + ` AND ` + issueVisibleTo("i", "$1") + `
	      ORDER BY i.updated_at DESC LIMIT 100`
	return s.scanIssueListItems(ctx, q, userID, state)
}

// Restricted to repos visible to userID — the ID set can include issues in private repos the user cannot read.
func (s *IssueStore) ListByIDs(ctx context.Context, userID int64, ids []int64, state string) ([]IssueListItem, error) {
	if len(ids) == 0 {
		return []IssueListItem{}, nil
	}
	placeholders := make([]string, len(ids))
	args := []any{userID, state}
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+3)
		args = append(args, id)
	}
	q := `SELECT DISTINCT i.id, i.number, i.title, i.state, i.author_id,
	             au.username AS author_name, i.priority, i.visibility,
	             r.owner_name || '/' || r.name AS repo_full_name, i.updated_at, i.created_at, COALESCE(i.close_reason, '')
	      FROM issues i
	      JOIN repositories r ON r.id = i.repo_id
	      JOIN users au       ON au.id = i.author_id
	      WHERE r.deleted_at IS NULL AND i.state = $2
	        AND i.id IN (` + strings.Join(placeholders, ",") + `)
	        AND ` + readableBy("r", "$1") + ` AND ` + issueVisibleTo("i", "$1") + `
	      ORDER BY i.updated_at DESC LIMIT 100`
	return s.scanIssueListItems(ctx, q, args...)
}

// CountsForUser returns issue counts for every account-issues tab in a single
// round-trip, keyed "<filter>:<state>". The query is composed only from in-code
// fragments — never caller input — so the concatenation is injection-safe.
func (s *IssueStore) CountsForUser(ctx context.Context, userID int64) (map[string]int, error) {
	vis := readableBy("r", "$1") + ` AND ` + issueVisibleTo("i", "$1")
	const (
		assigned  = `EXISTS (SELECT 1 FROM issue_assignees ia WHERE ia.issue_id = i.id AND ia.user_id = $1)`
		created   = `i.author_id = $1`
		mentioned = `EXISTS (SELECT 1 FROM mentions m JOIN comments c ON c.id = m.comment_id WHERE c.issue_id = i.id AND m.user_id = $1)`
	)
	all := `(` + assigned + ` OR ` + created + ` OR ` + mentioned + `)`
	sub := func(state, cond string) string {
		return `(SELECT COUNT(*) FROM issues i JOIN repositories r ON r.id = i.repo_id
		         WHERE r.deleted_at IS NULL AND i.state = '` + state + `' AND ` + cond + ` AND ` + vis + `)`
	}
	q := `SELECT ` +
		sub("open", assigned) + `, ` + sub("closed", assigned) + `, ` +
		sub("open", created) + `, ` + sub("closed", created) + `, ` +
		sub("open", mentioned) + `, ` + sub("closed", mentioned) + `, ` +
		sub("open", all) + `, ` + sub("closed", all)
	var ao, ac, co, cc, mo, mc, allOpen, allClosed int
	if err := s.db.QueryRowContext(ctx, q, userID).Scan(&ao, &ac, &co, &cc, &mo, &mc, &allOpen, &allClosed); err != nil {
		return nil, fmt.Errorf("issue counts for user: %w", err)
	}
	return map[string]int{
		"assigned:open": ao, "assigned:closed": ac,
		"created:open": co, "created:closed": cc,
		"mentioned:open": mo, "mentioned:closed": mc,
		"all:open": allOpen, "all:closed": allClosed,
	}, nil
}

func (s *IssueStore) scanIssueListItems(ctx context.Context, q string, args ...any) ([]IssueListItem, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("scan issue list items: %w", err)
	}
	defer rows.Close()
	out := []IssueListItem{}
	for rows.Next() {
		var it IssueListItem
		var priority sql.NullString
		if err := rows.Scan(&it.ID, &it.Number, &it.Title, &it.State, &it.AuthorID, &it.AuthorName, &priority, &it.Visibility, &it.RepoFullName, &it.UpdatedAt, &it.CreatedAt, &it.CloseReason); err != nil {
			return nil, err
		}
		if priority.Valid {
			it.Priority = &priority.String
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
