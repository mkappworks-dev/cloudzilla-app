package testutil

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"testing"
)

type WorkflowJobSeed struct {
	RepoID      int64
	SHA         string
	Permissions map[string]string
	// ForkPullID makes the Run a fork pull request's, which gets no secrets.
	ForkPullID int64
}

// SeedWorkflowToken stores a running Job and returns the raw Workflow token its Steps would hold.
func SeedWorkflowToken(t *testing.T, db *sql.DB, seed WorkflowJobSeed) (raw string, jobID int64) {
	t.Helper()
	raw = "czw_" + UniqueSuffix(t)
	sum := sha256.Sum256([]byte(raw))
	perms, err := json.Marshal(seed.Permissions)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(
		`WITH n AS (
		     INSERT INTO workflow_run_counters (repo_id, last_number) VALUES ($1, 1)
		     ON CONFLICT (repo_id) DO UPDATE SET last_number = workflow_run_counters.last_number + 1 RETURNING last_number),
		 r AS (
		     INSERT INTO workflow_runs (repo_id, number, workflow_path, workflow_name, workflow_content, event, ref, sha, status, no_secrets, pull_request_id)
		     VALUES ($1, (SELECT last_number FROM n), '.cloudzilla/workflows/ci.yml', 'CI', '',
		             'push', 'refs/heads/main', $2, 'running', $3::bigint <> 0, NULLIF($3::bigint, 0))
		     RETURNING id)
		 INSERT INTO workflow_jobs (run_id, job_key, name, status_context, timeout_minutes, status, workflow_token_hash, permissions)
		 SELECT id, 'test', 'test', 'CI / test', 60, 'running', $4, COALESCE(NULLIF($5, 'null'), '{}')::jsonb FROM r RETURNING id`,
		seed.RepoID, seed.SHA, seed.ForkPullID, hex.EncodeToString(sum[:]), string(perms),
	).Scan(&jobID); err != nil {
		t.Fatalf("seed workflow job: %v", err)
	}
	return raw, jobID
}
