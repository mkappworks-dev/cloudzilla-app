package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type WorkflowScheduleStore struct{ db *sql.DB }

func NewWorkflowScheduleStore(db *sql.DB) *WorkflowScheduleStore {
	return &WorkflowScheduleStore{db: db}
}

// Sync makes the repository's rows the ones load returns, keeping the next tick of a row that stays. load runs under a
// lock on the repository, so of two pushes that race, the later sync reads the later tip.
func (s *WorkflowScheduleStore) Sync(ctx context.Context, repoID int64, load func(repo model.Repository) ([]model.WorkflowSchedule, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("workflow schedules sync: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck
	repo := model.Repository{ID: repoID}
	if err := tx.QueryRowContext(ctx,
		`SELECT owner_name, name, default_branch FROM repositories WHERE id = $1 FOR NO KEY UPDATE`, repoID).
		Scan(&repo.OwnerName, &repo.Name, &repo.DefaultBranch); err != nil {
		return fmt.Errorf("workflow schedules sync: lock repo: %w", err)
	}
	want, err := load(repo)
	if err != nil {
		return err
	}
	paths, crons := make([]string, len(want)), make([]string, len(want))
	for i, w := range want {
		paths[i], crons[i] = w.WorkflowPath, w.Cron
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM workflow_schedules WHERE repo_id = $1
		   AND (workflow_path, cron) NOT IN (SELECT * FROM unnest($2::text[], $3::text[]))`, repoID, paths, crons); err != nil {
		return fmt.Errorf("workflow schedules sync: delete: %w", err)
	}
	for _, w := range want {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO workflow_schedules (repo_id, workflow_path, cron, next_run_at) VALUES ($1, $2, $3, $4)
			 ON CONFLICT (repo_id, workflow_path, cron) DO NOTHING`, repoID, w.WorkflowPath, w.Cron, w.NextRunAt); err != nil {
			return fmt.Errorf("workflow schedules sync: insert: %w", err)
		}
	}
	return tx.Commit()
}

// ClaimDue leases due rows, so a tick whose claimer dies before Advance is taken up again once the lease ends.
func (s *WorkflowScheduleStore) ClaimDue(ctx context.Context, now time.Time, lease time.Duration, limit int) ([]model.WorkflowSchedule, error) {
	rows, err := s.db.QueryContext(ctx,
		`UPDATE workflow_schedules SET claimed_until = $2
		 WHERE id IN (
		     SELECT id FROM workflow_schedules
		     WHERE next_run_at <= $1 AND (claimed_until IS NULL OR claimed_until < $1)
		     ORDER BY next_run_at LIMIT $3
		     FOR UPDATE SKIP LOCKED)
		 RETURNING id, repo_id, workflow_path, cron, next_run_at`, now, now.Add(lease), limit)
	if err != nil {
		return nil, fmt.Errorf("workflow schedules claim: %w", err)
	}
	defer rows.Close()
	var out []model.WorkflowSchedule
	for rows.Next() {
		var w model.WorkflowSchedule
		if err := rows.Scan(&w.ID, &w.RepoID, &w.WorkflowPath, &w.Cron, &w.NextRunAt); err != nil {
			return nil, fmt.Errorf("workflow schedules claim: %w", err)
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

func (s *WorkflowScheduleStore) Advance(ctx context.Context, id int64, next time.Time) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE workflow_schedules SET next_run_at = $2, claimed_until = NULL WHERE id = $1`, id, next); err != nil {
		return fmt.Errorf("workflow schedule advance: %w", err)
	}
	return nil
}
