package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// purgePull removes what deleting the row would leave of a pull request, and notes its commits for the cleanup.
func purgePull(ctx context.Context, tx *sql.Tx, item *model.DeletableConversation, left *model.DeletionCleanup) error {
	item.Pull = &model.DeletedPull{}
	if err := tx.QueryRowContext(ctx, `SELECT state = 'merged', COALESCE(merged_commit_sha, '') FROM pull_requests WHERE id = $1`, item.ID).
		Scan(&item.Pull.Merged, &item.Pull.MergeCommit); err != nil {
		return fmt.Errorf("pull request: %w", err)
	}
	var err error
	if item.Pull.Approvers, err = purgeStrings(ctx, tx,
		`SELECT DISTINCT `+authorName("r", "u")+` FROM pull_reviews r JOIN users u ON u.id = r.author_id
		 WHERE r.pull_id = $1 AND r.state = 'approved' ORDER BY 1`, item.ID); err != nil {
		return fmt.Errorf("approvers: %w", err)
	}
	if left.Commits, err = purgeStrings(ctx, tx,
		`SELECT c.sha FROM pull_requests p
		 CROSS JOIN LATERAL (VALUES (p.head_sha), (p.merged_base_sha), (p.merged_head_sha), (p.merged_commit_sha), (p.stack_base_sha)) c (sha)
		 WHERE p.id = $1 AND COALESCE(c.sha, '') <> ''
		 UNION SELECT sha FROM pull_earlier_heads WHERE pull_id = $1`, item.ID); err != nil {
		return fmt.Errorf("commits: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE repositories SET strict_commits_since = NOW() WHERE id = $1 AND strict_commits_since IS NULL`, item.RepoID); err != nil {
		return fmt.Errorf("strict commits: %w", err)
	}
	// With the pull request goes the row that says who may read this ref.
	if _, err := tx.ExecContext(ctx,
		`UPDATE secret_scan_events e SET ref = '' FROM secret_scan_alerts a WHERE a.id = e.alert_id AND a.repo_id = $1 AND e.ref = $2`,
		item.RepoID, fmt.Sprintf("refs/pull/%d/head", item.Number)); err != nil {
		return fmt.Errorf("secret events: %w", err)
	}
	// An entry of a Stack is tested and lands whole, so it goes with any of its pull requests.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM merge_queue_entries WHERE id IN (SELECT entry_id FROM merge_queue_entry_pulls WHERE pull_id = $1)`, item.ID); err != nil {
		return fmt.Errorf("merge queue: %w", err)
	}
	return purgeRuns(ctx, tx, item, left)
}

// purgeRuns locks the Runs before it reads anything of them: an upload that is under way holds its Job or its Run, so it
// is either finished and found here, or finds nothing.
func purgeRuns(ctx context.Context, tx *sql.Tx, item *model.DeletableConversation, left *model.DeletionCleanup) error {
	if _, err := tx.ExecContext(ctx, `SELECT id FROM workflow_runs WHERE pull_request_id = $1 ORDER BY id FOR UPDATE`, item.ID); err != nil {
		return fmt.Errorf("lock runs: %w", err)
	}
	const (
		runs = `SELECT id FROM workflow_runs WHERE pull_request_id = $1`
		jobs = `SELECT j.id FROM workflow_jobs j JOIN workflow_runs r ON r.id = j.run_id WHERE r.pull_request_id = $1`
	)
	if _, err := tx.ExecContext(ctx, jobs+` ORDER BY j.id FOR UPDATE OF j`, item.ID); err != nil {
		return fmt.Errorf("lock jobs: %w", err)
	}
	for _, stored := range []string{
		`DELETE FROM workflow_log_chunks WHERE job_id IN (` + jobs + `) RETURNING storage_key`,
		`DELETE FROM workflow_artifacts WHERE run_id IN (` + runs + `) RETURNING storage_key`,
	} {
		keys, err := purgeStrings(ctx, tx, stored, item.ID)
		if err != nil {
			return fmt.Errorf("run files: %w", err)
		}
		left.Objects = append(left.Objects, keys...)
	}
	scope := fmt.Sprintf("refs/pull/%d/head", item.Number)
	keys, err := purgeStrings(ctx, tx,
		`DELETE FROM ci_caches WHERE repo_id = $1 AND (scope = $2 OR scope LIKE $3 AND RIGHT(scope, LENGTH($2) + 1) = ':' || $2) RETURNING storage_key`,
		item.RepoID, scope, model.CacheNamespacePrefix+"%")
	if err != nil {
		return fmt.Errorf("caches: %w", err)
	}
	left.Objects = append(left.Objects, keys...)
	for _, step := range []string{
		// A status outlives its Run, and one that waits forever would block every merge of the commit.
		`UPDATE commit_statuses SET target_url = '', updated_at = NOW(),
		   description = CASE WHEN state = 'pending' THEN 'Cancelled' ELSE description END,
		   state = CASE WHEN state = 'pending' THEN 'error' ELSE state END
		 WHERE run_id IN (` + runs + `)`,
		`DELETE FROM webhook_deliveries WHERE subject_kind = '` + model.WebhookSubjectRun + `' AND subject_number IN (` + runs + `)`,
		`DELETE FROM notifications n USING workflow_runs r WHERE r.pull_request_id = $1 AND n.repo_id = r.repo_id
		   AND n.type IN ('` + string(model.NotifRunFailed) + `', '` + string(model.NotifDeploymentReview) + `') AND n.subject_id = r.number`,
		`DELETE FROM workflow_runs WHERE pull_request_id = $1`,
	} {
		if _, err := tx.ExecContext(ctx, step, item.ID); err != nil {
			return fmt.Errorf("runs: %w", err)
		}
	}
	return nil
}

// ForgetCommits takes what the database holds from commits that nobody reaches any more. An alert keeps a location
// without a file: one with no location counts as blocked before it arrived, and the sweep would delete it.
func (s *DeletionStore) ForgetCommits(ctx context.Context, repoID int64, commits []string, blobs [][]byte) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("forget commits: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockSecretAlerts(ctx, tx, repoID); err != nil {
		return fmt.Errorf("forget commits: %w", err)
	}
	for _, step := range []string{
		`WITH gone AS (
		     DELETE FROM secret_scan_locations l USING secret_scan_alerts a
		     WHERE a.id = l.alert_id AND a.repo_id = $1 AND l.commit_sha = ANY($2) AND l.file_path <> ''
		     RETURNING l.alert_id, l.commit_sha, l.reached_ref, l.list_id)
		 INSERT INTO secret_scan_locations (alert_id, commit_sha, file_path, line_number, reached_ref, list_id)
		 SELECT alert_id, commit_sha, '', 0, BOOL_OR(reached_ref), MIN(list_id) FROM gone GROUP BY alert_id, commit_sha
		 ON CONFLICT (alert_id, commit_sha, file_path, line_number) DO NOTHING`,
		`UPDATE secret_scan_events e SET ref = '', commit_sha = '' FROM secret_scan_alerts a
		 WHERE a.id = e.alert_id AND a.repo_id = $1 AND e.commit_sha = ANY($2)`,
	} {
		if _, err := tx.ExecContext(ctx, step, repoID, notNilNames(commits)); err != nil {
			return fmt.Errorf("forget commits: secrets: %w", err)
		}
	}
	if len(blobs) > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM symbol_files WHERE repo_id = $1 AND blob = ANY($2::bytea[])`, repoID, blobs); err != nil {
			return fmt.Errorf("forget commits: symbols: %w", err)
		}
	}
	return tx.Commit()
}
