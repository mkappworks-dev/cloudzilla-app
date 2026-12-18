package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ErrMilestoneRepoMismatch is returned when a caller tries to attach an
// issue/PR to a milestone that belongs to a different repository.
var ErrMilestoneRepoMismatch = errors.New("milestone belongs to a different repository")

// ErrMilestoneNotFound is returned when a SetIssue/SetPull RowsAffected==0
// turns out to be a missing milestone rather than a cross-repo attempt.
var ErrMilestoneNotFound = errors.New("milestone not found")

type MilestoneStore struct{ db *sql.DB }

func NewMilestoneStore(db *sql.DB) *MilestoneStore { return &MilestoneStore{db: db} }

// milestoneCountsSQL selects milestones with counts of the issues
// issueVisibleTo lets the user in placeholder u see.
func milestoneCountsSQL(u string) string {
	return `
SELECT m.id, m.repo_id, m.number, m.title, m.description, m.state,
       m.due_date, m.closed_at, m.created_at, m.updated_at,
       (SELECT COUNT(*) FROM issues i WHERE i.milestone_id = m.id AND i.state = 'open' AND ` + issueVisibleTo("i", u) + `)   AS open_count,
       (SELECT COUNT(*) FROM issues i WHERE i.milestone_id = m.id AND i.state = 'closed' AND ` + issueVisibleTo("i", u) + `) AS closed_count
FROM milestones m`
}

func (s *MilestoneStore) Create(ctx context.Context, m *model.Milestone) error {
	const q = `
INSERT INTO milestones (repo_id, number, title, description, state, due_date)
VALUES ($1,
        (SELECT COALESCE(MAX(number), 0) + 1 FROM milestones WHERE repo_id = $1),
        $2, $3, 'open', $4)
RETURNING id, number, created_at, updated_at`

	var dueDate sql.NullTime
	if m.DueDate != nil {
		dueDate = sql.NullTime{Time: *m.DueDate, Valid: true}
	}
	return s.db.QueryRowContext(ctx, q,
		m.RepoID, m.Title, m.Description, dueDate,
	).Scan(&m.ID, &m.Number, &m.CreatedAt, &m.UpdatedAt)
}

func (s *MilestoneStore) ListByRepo(ctx context.Context, repoID int64, visibleToUserID *int64) ([]model.Milestone, error) {
	rows, err := s.db.QueryContext(ctx,
		milestoneCountsSQL("$2")+` WHERE m.repo_id = $1 ORDER BY (m.due_date IS NULL), m.due_date ASC, m.created_at DESC`,
		repoID, viewerID(visibleToUserID),
	)
	if err != nil {
		return nil, fmt.Errorf("milestone list: %w", err)
	}
	defer rows.Close()
	return scanMilestones(rows)
}

func (s *MilestoneStore) GetByNumber(ctx context.Context, repoID int64, number int, visibleToUserID *int64) (*model.Milestone, error) {
	row := s.db.QueryRowContext(ctx,
		milestoneCountsSQL("$3")+` WHERE m.repo_id = $1 AND m.number = $2`,
		repoID, number, viewerID(visibleToUserID),
	)
	m, err := scanMilestone(row)
	if err != nil {
		return nil, fmt.Errorf("milestone get: %w", err)
	}
	return m, nil
}

func (s *MilestoneStore) GetByID(ctx context.Context, id int64, visibleToUserID *int64) (*model.Milestone, error) {
	row := s.db.QueryRowContext(ctx,
		milestoneCountsSQL("$2")+` WHERE m.id = $1`,
		id, viewerID(visibleToUserID),
	)
	m, err := scanMilestone(row)
	if err != nil {
		return nil, fmt.Errorf("milestone get by id: %w", err)
	}
	return m, nil
}

func (s *MilestoneStore) Update(ctx context.Context, m *model.Milestone) error {
	const q = `
UPDATE milestones SET title=$1, description=$2, state=$3, due_date=$4, closed_at=$5, updated_at=NOW()
WHERE id=$6 AND repo_id=$7
RETURNING updated_at`

	var dueDate sql.NullTime
	if m.DueDate != nil {
		dueDate = sql.NullTime{Time: *m.DueDate, Valid: true}
	}
	var closedAt sql.NullTime
	if m.ClosedAt != nil {
		closedAt = sql.NullTime{Time: *m.ClosedAt, Valid: true}
	}
	return s.db.QueryRowContext(ctx, q,
		m.Title, m.Description, m.State, dueDate, closedAt, m.ID, m.RepoID,
	).Scan(&m.UpdatedAt)
}

func (s *MilestoneStore) Delete(ctx context.Context, repoID int64, number int) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM milestones WHERE repo_id = $1 AND number = $2`,
		repoID, number,
	)
	return err
}

// scanMilestone scans a single milestone row including computed open/closed counts.
func scanMilestone(row *sql.Row) (*model.Milestone, error) {
	var m model.Milestone
	var dueDate, closedAt sql.NullTime
	if err := row.Scan(
		&m.ID, &m.RepoID, &m.Number, &m.Title, &m.Description, &m.State,
		&dueDate, &closedAt, &m.CreatedAt, &m.UpdatedAt,
		&m.OpenCount, &m.ClosedCount,
	); err != nil {
		return nil, err
	}
	if dueDate.Valid {
		t := dueDate.Time
		m.DueDate = &t
	}
	if closedAt.Valid {
		t := closedAt.Time
		m.ClosedAt = &t
	}
	return &m, nil
}

func scanMilestones(rows *sql.Rows) ([]model.Milestone, error) {
	var milestones []model.Milestone
	for rows.Next() {
		var m model.Milestone
		var dueDate, closedAt sql.NullTime
		if err := rows.Scan(
			&m.ID, &m.RepoID, &m.Number, &m.Title, &m.Description, &m.State,
			&dueDate, &closedAt, &m.CreatedAt, &m.UpdatedAt,
			&m.OpenCount, &m.ClosedCount,
		); err != nil {
			return nil, err
		}
		if dueDate.Valid {
			t := dueDate.Time
			m.DueDate = &t
		}
		if closedAt.Valid {
			t := closedAt.Time
			m.ClosedAt = &t
		}
		milestones = append(milestones, m)
	}
	return milestones, rows.Err()
}

// SetIssue attaches (or clears) a milestone on an issue. When milestoneID is
// non-nil the SQL guard requires the milestone to share the issue's repo_id,
// closing the cross-repo IDOR where a writer on repo A could attach an issue
// to a milestone in repo B by guessing the id. When the update affects no rows
// the helper disambiguates "milestone missing" from "wrong repo".
func (s *MilestoneStore) SetIssue(ctx context.Context, issueID int64, milestoneID *int64) error {
	if milestoneID == nil {
		_, err := s.db.ExecContext(ctx,
			`UPDATE issues SET milestone_id=NULL, updated_at=NOW() WHERE id=$1`,
			issueID,
		)
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE issues SET milestone_id=$1, updated_at=NOW()
		 WHERE id=$2
		   AND EXISTS (SELECT 1 FROM milestones m WHERE m.id=$1 AND m.repo_id = issues.repo_id)`,
		*milestoneID, issueID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return s.classifyMilestoneSetFailure(ctx, *milestoneID)
	}
	return nil
}

// SetPull is SetIssue for pull requests.
func (s *MilestoneStore) SetPull(ctx context.Context, pullID int64, milestoneID *int64) error {
	if milestoneID == nil {
		_, err := s.db.ExecContext(ctx,
			`UPDATE pull_requests SET milestone_id=NULL, updated_at=NOW() WHERE id=$1`,
			pullID,
		)
		return err
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests SET milestone_id=$1, updated_at=NOW()
		 WHERE id=$2
		   AND EXISTS (SELECT 1 FROM milestones m WHERE m.id=$1 AND m.repo_id = pull_requests.repo_id)`,
		*milestoneID, pullID,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return s.classifyMilestoneSetFailure(ctx, *milestoneID)
	}
	return nil
}

// classifyMilestoneSetFailure picks the right sentinel for a SetIssue/SetPull
// that affected zero rows: ErrMilestoneNotFound when the milestone id doesn't
// match any row, ErrMilestoneRepoMismatch otherwise.
func (s *MilestoneStore) classifyMilestoneSetFailure(ctx context.Context, milestoneID int64) error {
	var exists bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM milestones WHERE id=$1)`,
		milestoneID,
	).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrMilestoneNotFound
	}
	return ErrMilestoneRepoMismatch
}

// GetIssueID returns the milestone_id for an issue (nil if unset).
func (s *MilestoneStore) GetIssueID(ctx context.Context, issueID int64) (*int64, error) {
	var mid sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT milestone_id FROM issues WHERE id=$1`, issueID,
	).Scan(&mid)
	if err != nil {
		return nil, err
	}
	if !mid.Valid {
		return nil, nil
	}
	v := mid.Int64
	return &v, nil
}

// GetPullID returns the milestone_id for a pull request (nil if unset).
func (s *MilestoneStore) GetPullID(ctx context.Context, pullID int64) (*int64, error) {
	var mid sql.NullInt64
	err := s.db.QueryRowContext(ctx,
		`SELECT milestone_id FROM pull_requests WHERE id=$1`, pullID,
	).Scan(&mid)
	if err != nil {
		return nil, err
	}
	if !mid.Valid {
		return nil, nil
	}
	v := mid.Int64
	return &v, nil
}

// ListIssuesByMilestone returns issues belonging to a milestone.
func (s *MilestoneStore) ListIssuesByMilestone(ctx context.Context, milestoneID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM issues WHERE milestone_id=$1`, milestoneID,
	)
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

func (s *MilestoneStore) ListIssuesPaged(ctx context.Context, milestoneID int64, state string, visibleToUserID *int64, page, pageSize int) ([]model.Issue, error) {
	offset := (page - 1) * pageSize
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.id, i.repo_id, i.number, i.author_id,
		       COALESCE(u.username, '') AS author_name,
		       i.title, i.body, i.state, i.priority,
		       i.milestone_id, i.visibility,
		       i.created_at, i.updated_at, i.closed_at,
		       i.is_pinned, i.is_locked, i.locked_at, COALESCE(i.close_reason, '')
		FROM issues i
		LEFT JOIN users u ON u.id = i.author_id
		WHERE i.milestone_id = $1 AND i.state = $2 AND `+issueVisibleTo("i", "$3")+`
		ORDER BY i.created_at DESC
		LIMIT $4 OFFSET $5`,
		milestoneID, state, viewerID(visibleToUserID), pageSize, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("milestone issues paged: %w", err)
	}
	defer rows.Close()
	return scanIssueRows(rows)
}

// ListPullsPaged: state="closed" includes merged PRs.
func (s *MilestoneStore) ListPullsPaged(ctx context.Context, milestoneID int64, state string, page, pageSize int) ([]model.PullRequest, error) {
	offset := (page - 1) * pageSize
	stateClause := `pr.state = 'open'`
	if state == "closed" {
		stateClause = `pr.state IN ('closed', 'merged')`
	}
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`
		SELECT pr.id, pr.repo_id, pr.number, pr.author_id, COALESCE(u.username, '') AS author_name,
		       pr.title, pr.body, pr.state, pr.head_branch, pr.base_branch,
		       pr.created_at, pr.updated_at, pr.merged_at, pr.closed_at, pr.is_draft, pr.draft_at,
		       pr.auto_merge_enabled, pr.auto_merge_strategy, pr.head_sha
		FROM pull_requests pr
		LEFT JOIN users u ON u.id = pr.author_id
		WHERE pr.milestone_id = $1 AND %s
		ORDER BY pr.number DESC
		LIMIT $2 OFFSET $3`, stateClause),
		milestoneID, pageSize, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("milestone pulls paged: %w", err)
	}
	defer rows.Close()
	return scanPullRows(rows)
}

// PullCounts: merged counts as closed.
func (s *MilestoneStore) PullCounts(ctx context.Context, milestoneID int64) (open, closed int, err error) {
	err = s.db.QueryRowContext(ctx, `
		SELECT
		  COUNT(*) FILTER (WHERE state = 'open'),
		  COUNT(*) FILTER (WHERE state IN ('closed', 'merged'))
		FROM pull_requests WHERE milestone_id = $1`,
		milestoneID,
	).Scan(&open, &closed)
	if err != nil {
		return 0, 0, fmt.Errorf("milestone pull counts: %w", err)
	}
	return open, closed, nil
}
