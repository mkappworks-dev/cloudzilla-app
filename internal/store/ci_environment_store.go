package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type CIEnvironmentStore struct{ db *sql.DB }

func NewCIEnvironmentStore(db *sql.DB) *CIEnvironmentStore { return &CIEnvironmentStore{db: db} }

const environmentColumns = `e.id, e.repo_id, e.name, e.wait_minutes, e.require_review, e.block_self_approval,
	e.allow_admin_bypass, e.restrict_refs, e.branch_patterns, e.tag_patterns, e.created_at, e.updated_at,
	(SELECT COUNT(*) FROM ci_secrets s WHERE s.environment_id = e.id)`

func scanEnvironment(sc interface{ Scan(...any) error }) (*model.CIEnvironment, error) {
	var e model.CIEnvironment
	var branches, tags []byte
	if err := sc.Scan(&e.ID, &e.RepoID, &e.Name, &e.WaitMinutes, &e.RequireReview, &e.BlockSelfApproval, &e.AllowAdminBypass,
		&e.RestrictRefs, &branches, &tags, &e.CreatedAt, &e.UpdatedAt, &e.Secrets); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(branches, &e.BranchPatterns); err != nil {
		return nil, fmt.Errorf("decode environment branches: %w", err)
	}
	if err := json.Unmarshal(tags, &e.TagPatterns); err != nil {
		return nil, fmt.Errorf("decode environment tags: %w", err)
	}
	return &e, nil
}

func (s *CIEnvironmentStore) List(ctx context.Context, repoID int64) ([]model.CIEnvironment, error) {
	return listEnvironments(ctx, s.db, repoID)
}

func listEnvironments(ctx context.Context, q querier, repoID int64) ([]model.CIEnvironment, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+environmentColumns+` FROM ci_environments e WHERE e.repo_id = $1 ORDER BY LOWER(e.name)`, repoID)
	if err != nil {
		return nil, fmt.Errorf("list ci environments: %w", err)
	}
	defer rows.Close()
	var out []model.CIEnvironment
	for rows.Next() {
		e, err := scanEnvironment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Reviewers, err = environmentReviewers(ctx, q, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *CIEnvironmentStore) Get(ctx context.Context, repoID int64, name string) (*model.CIEnvironment, error) {
	return s.get(ctx, `e.repo_id = $1 AND LOWER(e.name) = LOWER($2)`, repoID, name)
}

func (s *CIEnvironmentStore) GetByID(ctx context.Context, id int64) (*model.CIEnvironment, error) {
	return s.get(ctx, `e.id = $1`, id)
}

func (s *CIEnvironmentStore) get(ctx context.Context, where string, args ...any) (*model.CIEnvironment, error) {
	e, err := scanEnvironment(s.db.QueryRowContext(ctx, `SELECT `+environmentColumns+` FROM ci_environments e WHERE `+where, args...))
	if err != nil {
		return nil, fmt.Errorf("ci environment: %w", err)
	}
	e.Reviewers, err = environmentReviewers(ctx, s.db, e.ID)
	return e, err
}

// A team of another organization, left behind by a transfer, reviews nothing.
const teamOfRepoOwner = `t.org_id = (SELECT r.org_id FROM ci_environments e JOIN repositories r ON r.id = e.repo_id WHERE e.id = $1)`

func environmentReviewers(ctx context.Context, q querier, id int64) ([]model.BranchAllowance, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT v.user_id, v.team_id, COALESCE(u.username, o.name || '/' || t.slug), v.team_id IS NOT NULL
		   FROM ci_environment_reviewers v
		   LEFT JOIN users u ON u.id = v.user_id
		   LEFT JOIN teams t ON t.id = v.team_id LEFT JOIN organizations o ON o.id = t.org_id
		  WHERE v.environment_id = $1 AND (v.team_id IS NULL OR `+teamOfRepoOwner+`) ORDER BY v.id`, id)
	if err != nil {
		return nil, fmt.Errorf("list environment reviewers: %w", err)
	}
	defer rows.Close()
	var out []model.BranchAllowance
	for rows.Next() {
		var a model.BranchAllowance
		if err := rows.Scan(&a.UserID, &a.TeamID, &a.Name, &a.Team); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ReviewerIDs is every user who may be asked, team members included, whether or not they can still read the repository.
// ReviewerIDs leaves out whoever a ban keeps from deciding.
func (s *CIEnvironmentStore) ReviewerIDs(ctx context.Context, id int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT user_id FROM (
		 SELECT user_id FROM ci_environment_reviewers WHERE environment_id = $1 AND user_id IS NOT NULL
		 UNION SELECT m.user_id FROM ci_environment_reviewers v JOIN teams t ON t.id = v.team_id JOIN team_members m ON m.team_id = t.id
		        WHERE v.environment_id = $1 AND `+teamOfRepoOwner+`) reviewers
		 WHERE NOT `+bansAny("(SELECT repo_id FROM ci_environments WHERE id = $1)", "= reviewers.user_id"), id)
	if err != nil {
		return nil, fmt.Errorf("list environment reviewer ids: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var uid int64
		if err := rows.Scan(&uid); err != nil {
			return nil, err
		}
		out = append(out, uid)
	}
	return out, rows.Err()
}

// Create returns false when the name is taken, whatever its case.
func (s *CIEnvironmentStore) Create(ctx context.Context, e *model.CIEnvironment) (bool, error) {
	return createEnvironment(ctx, s.db, e)
}

func createEnvironment(ctx context.Context, q querier, e *model.CIEnvironment) (bool, error) {
	branches, tags, err := encodePatterns(e.CIEnvironmentRules)
	if err != nil {
		return false, err
	}
	err = q.QueryRowContext(ctx,
		`INSERT INTO ci_environments (repo_id, name, restrict_refs, branch_patterns, tag_patterns) VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, created_at, updated_at`, e.RepoID, e.Name, e.RestrictRefs, branches, tags).Scan(&e.ID, &e.CreatedAt, &e.UpdatedAt)
	if isUniqueViolation(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("create ci environment: %w", err)
	}
	return true, nil
}

func encodePatterns(r model.CIEnvironmentRules) (branches, tags []byte, err error) {
	if branches, err = json.Marshal(nonNilSlice(r.BranchPatterns)); err != nil {
		return nil, nil, fmt.Errorf("encode environment branches: %w", err)
	}
	if tags, err = json.Marshal(nonNilSlice(r.TagPatterns)); err != nil {
		return nil, nil, fmt.Errorf("encode environment tags: %w", err)
	}
	return branches, tags, nil
}

func (s *CIEnvironmentStore) UpdateRules(ctx context.Context, id int64, r model.CIEnvironmentRules) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("update ci environment: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck
	if err := updateEnvironmentRules(ctx, tx, id, r); err != nil {
		return err
	}
	return tx.Commit()
}

func updateEnvironmentRules(ctx context.Context, q querier, id int64, r model.CIEnvironmentRules) error {
	branches, tags, err := encodePatterns(r)
	if err != nil {
		return err
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE ci_environments SET wait_minutes = $2, require_review = $3, block_self_approval = $4, allow_admin_bypass = $5,
		     restrict_refs = $6, branch_patterns = $7, tag_patterns = $8, updated_at = NOW() WHERE id = $1`,
		id, r.WaitMinutes, r.RequireReview, r.BlockSelfApproval, r.AllowAdminBypass, r.RestrictRefs, branches, tags); err != nil {
		return fmt.Errorf("update ci environment: %w", err)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM ci_environment_reviewers WHERE environment_id = $1`, id); err != nil {
		return fmt.Errorf("clear environment reviewers: %w", err)
	}
	for _, a := range r.Reviewers {
		if _, err := q.ExecContext(ctx, `INSERT INTO ci_environment_reviewers (environment_id, user_id, team_id) VALUES ($1, $2, $3)`,
			id, a.UserID, a.TeamID); err != nil {
			return fmt.Errorf("add environment reviewer: %w", err)
		}
	}
	return nil
}

func (s *CIEnvironmentStore) Delete(ctx context.Context, id int64) error {
	return deleteEnvironment(ctx, s.db, id)
}

func deleteEnvironment(ctx context.Context, q querier, id int64) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM ci_environments WHERE id = $1`, id); err != nil {
		return fmt.Errorf("delete ci environment: %w", err)
	}
	return nil
}
