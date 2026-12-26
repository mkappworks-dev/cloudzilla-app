package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type PushRuleStore struct{ db *sql.DB }

func NewPushRuleStore(db *sql.DB) *PushRuleStore { return &PushRuleStore{db: db} }

// Get answers rules that are all off for a repository that never set any.
func (s *PushRuleStore) Get(ctx context.Context, repoID int64) (*model.PushRules, error) {
	return getPushRules(ctx, s.db, repoID)
}

func getPushRules(ctx context.Context, q querier, repoID int64) (*model.PushRules, error) {
	r := &model.PushRules{RepoID: repoID, ProtectedPaths: []string{}, Allowances: []model.BranchAllowance{}}
	var paths model.StringSlice
	err := q.QueryRowContext(ctx,
		`SELECT COALESCE(max_file_bytes, 0), protected_paths, commit_message_pattern, allow_admin_bypass, updated_at
		 FROM repo_push_rules WHERE repo_id = $1`, repoID,
	).Scan(&r.MaxFileBytes, &paths, &r.CommitMessagePattern, &r.AllowAdminBypass, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return nil, fmt.Errorf("push rules get: %w", err)
	}
	r.ProtectedPaths = append(r.ProtectedPaths, paths...)
	rows, err := q.QueryContext(ctx,
		`SELECT a.user_id, u.username, a.team_id, o.name, t.slug
		 FROM repo_push_rule_allowances a
		 LEFT JOIN users u ON u.id = a.user_id
		 LEFT JOIN teams t ON t.id = a.team_id
		 LEFT JOIN organizations o ON o.id = t.org_id
		 WHERE a.repo_id = $1 ORDER BY a.id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("push rule allowances list: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		a, err := scanAllowance(rows)
		if err != nil {
			return nil, err
		}
		r.Allowances = append(r.Allowances, a)
	}
	return r, rows.Err()
}

func (s *PushRuleStore) Save(ctx context.Context, r *model.PushRules) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("push rules: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := savePushRules(ctx, tx, r); err != nil {
		return err
	}
	return tx.Commit()
}

func savePushRules(ctx context.Context, q querier, r *model.PushRules) error {
	paths := model.StringSlice(r.ProtectedPaths)
	if paths == nil {
		paths = model.StringSlice{}
	}
	err := q.QueryRowContext(ctx,
		`INSERT INTO repo_push_rules (repo_id, max_file_bytes, protected_paths, commit_message_pattern, allow_admin_bypass)
		 VALUES ($1, NULLIF($2::BIGINT, 0), $3, $4, $5)
		 ON CONFLICT (repo_id) DO UPDATE SET max_file_bytes = EXCLUDED.max_file_bytes, protected_paths = EXCLUDED.protected_paths,
		   commit_message_pattern = EXCLUDED.commit_message_pattern, allow_admin_bypass = EXCLUDED.allow_admin_bypass, updated_at = NOW()
		 RETURNING updated_at`,
		r.RepoID, r.MaxFileBytes, paths, r.CommitMessagePattern, r.AllowAdminBypass).Scan(&r.UpdatedAt)
	if err != nil {
		return fmt.Errorf("push rules save: %w", err)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM repo_push_rule_allowances WHERE repo_id = $1`, r.RepoID); err != nil {
		return fmt.Errorf("push rule allowances clear: %w", err)
	}
	for _, a := range r.Allowances {
		if _, err := q.ExecContext(ctx,
			`INSERT INTO repo_push_rule_allowances (repo_id, user_id, team_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			r.RepoID, a.UserID, a.TeamID); err != nil {
			return fmt.Errorf("push rule allowance add: %w", err)
		}
	}
	return nil
}

func (s *PushRuleStore) IsAllowed(ctx context.Context, repoID, userID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM repo_push_rule_allowances a
		   WHERE a.repo_id = $1 AND (a.user_id = $2 OR a.team_id IN (SELECT team_id FROM team_members WHERE user_id = $2))
		 )`, repoID, userID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("push rule allowance check: %w", err)
	}
	return ok, nil
}
