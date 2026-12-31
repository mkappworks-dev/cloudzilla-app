package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type ContributionStore struct{ db txConn }

func NewContributionStore(db *sql.DB) *ContributionStore { return &ContributionStore{db: txConn{db}} }

func (s *ContributionStore) Levels(ctx context.Context, repoID int64) (model.ContributionLevels, error) {
	return getContributionLevels(ctx, s.db, repoID)
}

func getContributionLevels(ctx context.Context, q querier, repoID int64) (model.ContributionLevels, error) {
	var l model.ContributionLevels
	err := q.QueryRowContext(ctx,
		`SELECT pull_requests, issues, discussions, comments, deletion_requests FROM repo_contribution_levels WHERE repo_id = $1`, repoID,
	).Scan(&l.PullRequests, &l.Issues, &l.Discussions, &l.Comments, &l.DeletionRequests)
	if errors.Is(err, sql.ErrNoRows) {
		return model.DefaultContributionLevels(), nil
	}
	if err != nil {
		return model.ContributionLevels{}, fmt.Errorf("contribution levels get: %w", err)
	}
	return l, nil
}

func (s *ContributionStore) SaveLevels(ctx context.Context, repoID int64, l model.ContributionLevels) error {
	return saveContributionLevels(ctx, s.db, repoID, l)
}

func saveContributionLevels(ctx context.Context, q querier, repoID int64, l model.ContributionLevels) error {
	if _, err := q.ExecContext(ctx,
		`INSERT INTO repo_contribution_levels (repo_id, pull_requests, issues, discussions, comments, deletion_requests) VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (repo_id) DO UPDATE SET pull_requests = EXCLUDED.pull_requests, issues = EXCLUDED.issues,
		   discussions = EXCLUDED.discussions, comments = EXCLUDED.comments, deletion_requests = EXCLUDED.deletion_requests, updated_at = NOW()`,
		repoID, l.PullRequests, l.Issues, l.Discussions, l.Comments, l.DeletionRequests); err != nil {
		return fmt.Errorf("contribution levels save: %w", err)
	}
	return nil
}

func (s *ContributionStore) Standing(ctx context.Context, repoID, userID int64) (model.ContributionStanding, error) {
	st := model.ContributionStanding{Levels: model.DefaultContributionLevels()}
	var pulls, issues, discussions, comments sql.NullString
	var deletions sql.NullBool
	err := s.db.QueryRowContext(ctx,
		`SELECT l.pull_requests, l.issues, l.discussions, l.comments, l.deletion_requests,
		   EXISTS (SELECT 1 FROM repo_approved_contributors a WHERE a.repo_id = $1
		     AND (a.user_id = $2 OR a.team_id IN (SELECT team_id FROM team_members WHERE user_id = $2))),
		   `+bansAny("$1", "= $2")+`
		 FROM (SELECT 1) one LEFT JOIN repo_contribution_levels l ON l.repo_id = $1`, repoID, userID,
	).Scan(&pulls, &issues, &discussions, &comments, &deletions, &st.Approved, &st.Banned)
	if err != nil {
		return model.ContributionStanding{}, fmt.Errorf("contribution standing: %w", err)
	}
	if pulls.Valid {
		st.Levels = model.ContributionLevels{
			PullRequests: model.ContributionLevel(pulls.String), Issues: model.ContributionLevel(issues.String),
			Discussions: model.ContributionLevel(discussions.String), Comments: model.ContributionLevel(comments.String),
			DeletionRequests: deletions.Bool,
		}
	}
	return st, nil
}

// Must match ContributionService.WouldRefuse for pull requests, outside admin mode.
func (s *ContributionStore) MayOpenPulls(ctx context.Context, userID int64, repoIDs []int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id FROM repositories r LEFT JOIN repo_contribution_levels l ON l.repo_id = r.id
		 WHERE r.id = ANY($2) AND (`+ownedBy("r", "$1")+` OR `+notBanned("r.id", "$1")+` AND (
		   COALESCE(l.pull_requests, 'everyone') = 'everyone'
		   OR l.pull_requests = 'approved' AND EXISTS (SELECT 1 FROM repo_approved_contributors a WHERE a.repo_id = r.id
		     AND (a.user_id = $1 OR a.team_id IN (SELECT team_id FROM team_members WHERE user_id = $1)))
		   OR EXISTS (SELECT 1 FROM permissions p WHERE p.repo_id = r.id AND p.user_id = $1 AND p.role IN ('writer', 'admin'))
		   OR `+teamGrants("r", "$1", "'writer', 'admin'")+`))`, userID, repoIDs)
	if err != nil {
		return nil, fmt.Errorf("contribution may open pulls: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

func (s *ContributionStore) ListApproved(ctx context.Context, repoID int64) ([]model.ApprovedContributor, error) {
	return listApprovedContributors(ctx, s.db, repoID)
}

func listApprovedContributors(ctx context.Context, q querier, repoID int64) ([]model.ApprovedContributor, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT a.id, COALESCE(by.username, ''), a.created_at,
		        (SELECT COUNT(*) FROM team_members m WHERE m.team_id = a.team_id), a.user_id, u.username, a.team_id, o.name, t.slug
		 FROM repo_approved_contributors a
		 LEFT JOIN users u ON u.id = a.user_id
		 LEFT JOIN teams t ON t.id = a.team_id
		 LEFT JOIN organizations o ON o.id = t.org_id
		 LEFT JOIN users by ON by.id = a.added_by
		 WHERE a.repo_id = $1 ORDER BY a.id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("approved contributors list: %w", err)
	}
	defer rows.Close()
	var out []model.ApprovedContributor
	for rows.Next() {
		var c model.ApprovedContributor
		if c.BranchAllowance, err = scanAllowance(rows, &c.ID, &c.AddedBy, &c.CreatedAt, &c.Members); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *ContributionStore) AddApproved(ctx context.Context, repoID int64, a model.BranchAllowance, addedBy int64) (bool, error) {
	return addApprovedContributor(ctx, s.db, repoID, a, addedBy)
}

func addApprovedContributor(ctx context.Context, q querier, repoID int64, a model.BranchAllowance, addedBy int64) (bool, error) {
	res, err := q.ExecContext(ctx,
		`INSERT INTO repo_approved_contributors (repo_id, user_id, team_id, added_by)
		 SELECT $1::BIGINT, $2::BIGINT, $3::BIGINT, $4::BIGINT
		 WHERE NOT EXISTS (SELECT 1 FROM repo_bans WHERE repo_id = $1 AND user_id = $2)
		 ON CONFLICT DO NOTHING`, repoID, a.UserID, a.TeamID, addedBy)
	if err != nil {
		return false, fmt.Errorf("approved contributor add: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *ContributionStore) RemoveApproved(ctx context.Context, repoID, id int64) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx,
		`WITH gone AS (DELETE FROM repo_approved_contributors WHERE repo_id = $1 AND id = $2 RETURNING user_id, team_id)
		 SELECT COALESCE(u.username, o.name || '/' || t.slug) FROM gone
		 LEFT JOIN users u ON u.id = gone.user_id
		 LEFT JOIN teams t ON t.id = gone.team_id
		 LEFT JOIN organizations o ON o.id = t.org_id`, repoID, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("approved contributor remove: %w", err)
	}
	return name, nil
}

var subjectOpeners = map[model.CommentSubjectKind]string{
	model.OnIssue:      `SELECT author_id FROM issues WHERE id = $1`,
	model.OnPull:       `SELECT author_id FROM pull_requests WHERE id = $1`,
	model.OnDiscussion: `SELECT author_id FROM discussions WHERE id = $1`,
	model.OnComment: `SELECT COALESCE(i.author_id, p.author_id) FROM comments c
		LEFT JOIN issues i ON i.id = c.issue_id LEFT JOIN pull_requests p ON p.id = c.pull_id WHERE c.id = $1`,
	model.OnReply: `SELECT d.author_id FROM discussion_replies r JOIN discussions d ON d.id = r.discussion_id WHERE r.id = $1`,
}

func (s *ContributionStore) Opened(ctx context.Context, on model.CommentSubject, userID int64) (bool, error) {
	var opened bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM (`+subjectOpeners[on.Kind]+`) o(author_id) WHERE o.author_id = $2)`, on.ID, userID).Scan(&opened)
	if err != nil {
		return false, fmt.Errorf("contribution opener: %w", err)
	}
	return opened, nil
}

func contributionsAfterTransfer(ctx context.Context, q querier, repoID int64) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM repo_approved_contributors WHERE repo_id = $1 AND team_id IS NOT NULL`, repoID); err != nil {
		return fmt.Errorf("drop approved teams: %w", err)
	}
	if _, err := q.ExecContext(ctx,
		`DELETE FROM repo_bans b USING repositories r WHERE b.repo_id = $1 AND r.id = $1 AND (b.user_id = r.owner_id
		   OR b.user_id IN (SELECT user_id FROM org_members WHERE org_id = r.org_id AND role = 'owner'))`, repoID); err != nil {
		return fmt.Errorf("lift the new owner's ban: %w", err)
	}
	return nil
}

func (s *ContributionStore) Banned(ctx context.Context, repoID int64, userIDs ...int64) (bool, error) {
	var banned bool
	err := s.db.QueryRowContext(ctx,
		`SELECT `+bansAny("$1", "= ANY($2)"), repoID, userIDs).Scan(&banned)
	if err != nil {
		return false, fmt.Errorf("repo ban check: %w", err)
	}
	return banned, nil
}

func (s *ContributionStore) Ban(ctx context.Context, repoID, userID, bannedBy int64, removeRole bool) (added bool, removed string, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, "", fmt.Errorf("repo ban: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO repo_bans (repo_id, user_id, banned_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, repoID, userID, bannedBy)
	if err != nil {
		return false, "", fmt.Errorf("repo ban: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM repo_approved_contributors WHERE repo_id = $1 AND user_id = $2`, repoID, userID); err != nil {
		return false, "", fmt.Errorf("repo ban: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, "", err
	}
	if n > 0 && removeRole {
		err := tx.QueryRowContext(ctx, `DELETE FROM permissions WHERE repo_id = $1 AND user_id = $2 RETURNING role`, repoID, userID).Scan(&removed)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return false, "", fmt.Errorf("repo ban: %w", err)
		}
	}
	return n > 0, removed, tx.Commit()
}

func (s *ContributionStore) Unban(ctx context.Context, repoID, userID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM repo_bans WHERE repo_id = $1 AND user_id = $2`, repoID, userID)
	if err != nil {
		return false, fmt.Errorf("repo unban: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *ContributionStore) ListBans(ctx context.Context, repoID int64) ([]model.RepoBan, error) {
	return listRepoBans(ctx, s.db, repoID)
}

func listRepoBans(ctx context.Context, q querier, repoID int64) ([]model.RepoBan, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT b.user_id, u.username, COALESCE(by.username, ''), b.created_at
		 FROM repo_bans b JOIN users u ON u.id = b.user_id LEFT JOIN users by ON by.id = b.banned_by
		 WHERE b.repo_id = $1 ORDER BY b.created_at, b.user_id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("repo bans list: %w", err)
	}
	defer rows.Close()
	var out []model.RepoBan
	for rows.Next() {
		var b model.RepoBan
		if err := rows.Scan(&b.UserID, &b.Username, &b.BannedBy, &b.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
