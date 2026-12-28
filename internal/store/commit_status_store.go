package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type CommitStatusStore struct{ db *sql.DB }

func NewCommitStatusStore(db *sql.DB) *CommitStatusStore { return &CommitStatusStore{db: db} }

func (s *CommitStatusStore) Upsert(ctx context.Context, cs *model.CommitStatus) error {
	return upsertCommitStatus(ctx, s.db, cs)
}

// upsertCommitStatus overwrites run_id too, so a status an outside system posts over a Run's context stops
// belonging to that Run.
func upsertCommitStatus(ctx context.Context, q queryRower, cs *model.CommitStatus) error {
	err := q.QueryRowContext(ctx,
		`INSERT INTO commit_statuses (repo_id, sha, context, state, target_url, description, creator_id, run_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		 ON CONFLICT (repo_id, sha, context) DO UPDATE
		   SET state=$4, target_url=$5, description=$6, creator_id=$7, run_id=$8, updated_at=NOW()
		 RETURNING id, created_at, updated_at`,
		cs.RepoID, cs.SHA, cs.Context, cs.State, cs.TargetURL, cs.Description, cs.CreatorID, cs.RunID,
	).Scan(&cs.ID, &cs.CreatedAt, &cs.UpdatedAt)
	if err != nil {
		return fmt.Errorf("commit status upsert: %w", err)
	}
	return nil
}

func (s *CommitStatusStore) ListBySHA(ctx context.Context, repoID int64, sha string) ([]model.CommitStatus, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, repo_id, sha, context, state, target_url, description, creator_id, run_id, created_at, updated_at
		 FROM commit_statuses WHERE repo_id = $1 AND sha = $2 ORDER BY context`,
		repoID, sha,
	)
	if err != nil {
		return nil, fmt.Errorf("commit status list: %w", err)
	}
	defer rows.Close()
	var statuses []model.CommitStatus
	for rows.Next() {
		var cs model.CommitStatus
		if err := rows.Scan(&cs.ID, &cs.RepoID, &cs.SHA, &cs.Context, &cs.State, &cs.TargetURL, &cs.Description, &cs.CreatorID, &cs.RunID, &cs.CreatedAt, &cs.UpdatedAt); err != nil {
			return nil, err
		}
		statuses = append(statuses, cs)
	}
	return statuses, rows.Err()
}

func CombineStates(statuses []model.CommitStatus) model.CommitStatusState {
	if len(statuses) == 0 {
		return ""
	}
	result := model.CommitStatusSuccess
	for _, cs := range statuses {
		switch cs.State {
		case model.CommitStatusError:
			return model.CommitStatusError
		case model.CommitStatusFailure:
			result = model.CommitStatusFailure
		case model.CommitStatusPending:
			if result != model.CommitStatusFailure {
				result = model.CommitStatusPending
			}
		}
	}
	return result
}

func (s *CommitStatusStore) ListRecentSHAs(ctx context.Context, repoID int64, limit, offset int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT sha FROM commit_statuses WHERE repo_id = $1
		 GROUP BY sha ORDER BY MAX(updated_at) DESC, sha
		 LIMIT $2 OFFSET $3`,
		repoID, limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("commit status recent shas: %w", err)
	}
	defer rows.Close()
	var shas []string
	for rows.Next() {
		var sha string
		if err := rows.Scan(&sha); err != nil {
			return nil, err
		}
		shas = append(shas, sha)
	}
	return shas, rows.Err()
}

// ListBySHAs leaves out which Run a status is of, and the link to it, when sight doesn't see that Run.
func (s *CommitStatusStore) ListBySHAs(ctx context.Context, repoID int64, sight PullSight, shas []string) ([]model.CommitStatus, error) {
	if len(shas) == 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT cs.id, cs.repo_id, cs.sha, cs.context, cs.state, CASE WHEN cs.run_id IS NULL OR r.id IS NOT NULL THEN cs.target_url ELSE '' END,
		        cs.description, cs.creator_id, r.id, cs.created_at, cs.updated_at
		 FROM commit_statuses cs LEFT JOIN workflow_runs r ON r.id = cs.run_id AND `+runSeenBy("r", "$3")+`
		 WHERE cs.repo_id = $1 AND cs.sha = ANY($2)
		 ORDER BY cs.sha, cs.context`,
		repoID, shas, sight.arg(),
	)
	if err != nil {
		return nil, fmt.Errorf("commit status list by shas: %w", err)
	}
	defer rows.Close()
	var statuses []model.CommitStatus
	for rows.Next() {
		var cs model.CommitStatus
		if err := rows.Scan(&cs.ID, &cs.RepoID, &cs.SHA, &cs.Context, &cs.State, &cs.TargetURL, &cs.Description, &cs.CreatorID, &cs.RunID, &cs.CreatedAt, &cs.UpdatedAt); err != nil {
			return nil, err
		}
		statuses = append(statuses, cs)
	}
	return statuses, rows.Err()
}

type CIStatusRow struct {
	SHA       string
	State     model.CommitStatusState
	RunID     *int64
	RunNumber *int
}

func (s *CommitStatusStore) ListCIBySHAs(ctx context.Context, repoID int64, sight PullSight, shas []string) ([]CIStatusRow, error) {
	if len(shas) == 0 {
		return nil, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT cs.sha, cs.state, r.id, r.number
		 FROM commit_statuses cs LEFT JOIN workflow_runs r ON r.id = cs.run_id AND `+runSeenBy("r", "$3")+`
		 WHERE cs.repo_id = $1 AND cs.sha = ANY($2)`,
		repoID, shas, sight.arg(),
	)
	if err != nil {
		return nil, fmt.Errorf("commit status ci by shas: %w", err)
	}
	defer rows.Close()
	var out []CIStatusRow
	for rows.Next() {
		var row CIStatusRow
		if err := rows.Scan(&row.SHA, &row.State, &row.RunID, &row.RunNumber); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// Reads each pull request's stored head commit, the commit the list filters' ci: qualifier reads.
func (s *CommitStatusStore) ListStatesByPullIDs(ctx context.Context, pullIDs []int64) (map[int64][]model.CommitStatusState, error) {
	out := map[int64][]model.CommitStatusState{}
	if len(pullIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(pullIDs))
	args := make([]any, len(pullIDs))
	for i, id := range pullIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, cs.state
		 FROM pull_requests pr JOIN commit_statuses cs ON cs.repo_id = pr.repo_id AND cs.sha = pr.head_sha
		 WHERE pr.id IN (`+strings.Join(placeholders, ",")+`)`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("commit status states by pull ids: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var state model.CommitStatusState
		if err := rows.Scan(&id, &state); err != nil {
			return nil, err
		}
		out[id] = append(out[id], state)
	}
	return out, rows.Err()
}
