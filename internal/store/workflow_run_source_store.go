package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (q workflowQ) RunSources(ctx context.Context, runID int64) ([]model.RunSource, error) {
	rows, err := q.q.QueryContext(ctx, `SELECT parent, written, host, owner, repo, ref, sha, file, content, same_owner, repo_id
		FROM workflow_run_sources WHERE run_id = $1 ORDER BY id`, runID)
	if err != nil {
		return nil, fmt.Errorf("workflow run sources: %w", err)
	}
	defer rows.Close()
	var out []model.RunSource
	for rows.Next() {
		var s model.RunSource
		if err := rows.Scan(&s.Parent, &s.Written, &s.Host, &s.Owner, &s.Repo, &s.Ref, &s.SHA, &s.File, &s.Content, &s.SameOwner, &s.RepoID); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (t *WorkflowRunTx) ReplaceRunSources(ctx context.Context, runID int64, sources []model.RunSource) error {
	_, err := t.q.ExecContext(ctx, `DELETE FROM workflow_run_sources WHERE run_id = $1`, runID)
	for _, s := range sources {
		if err != nil {
			break
		}
		_, err = t.q.ExecContext(ctx, `INSERT INTO workflow_run_sources
			(run_id, parent, written, host, owner, repo, ref, sha, file, content, same_owner, repo_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12) ON CONFLICT DO NOTHING`,
			runID, s.Parent, s.Written, s.Host, s.Owner, s.Repo, s.Ref, s.SHA, s.File, append([]byte{}, s.Content...), s.SameOwner, s.RepoID)
	}
	if err != nil {
		return fmt.Errorf("store workflow run sources: %w", err)
	}
	return nil
}

func (t *WorkflowRunTx) SetRunFetching(ctx context.Context, runID int64, since *time.Time) error {
	if _, err := t.q.ExecContext(ctx, `UPDATE workflow_runs SET fetching_since = $2 WHERE id = $1`, runID, since); err != nil {
		return fmt.Errorf("set run fetching: %w", err)
	}
	return nil
}

func (t *WorkflowRunTx) SetRunError(ctx context.Context, runID int64, msg string) error {
	if _, err := t.q.ExecContext(ctx, `UPDATE workflow_runs SET error = $2 WHERE id = $1`, runID, msg); err != nil {
		return fmt.Errorf("set run error: %w", err)
	}
	return nil
}

func (q workflowQ) RunsFetchingSince(ctx context.Context, cutoff time.Time) ([]int64, error) {
	rows, err := q.q.QueryContext(ctx, `SELECT w.id FROM workflow_runs w JOIN repositories r ON r.id = w.repo_id
		WHERE w.fetching_since < $1 AND r.deleted_at IS NULL ORDER BY w.id LIMIT 100`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("runs fetching: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		err = errors.Join(err, rows.Scan(&id))
		ids = append(ids, id)
	}
	return ids, errors.Join(err, rows.Err())
}
