package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// CommitStatusStore provides database operations for commit status checks.
type CommitStatusStore struct{ db *sql.DB }

// NewCommitStatusStore creates a CommitStatusStore backed by the given database.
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

// GetCombined returns the aggregated worst-case state for all contexts on a SHA.
// Returns empty string if no statuses.
func (s *CommitStatusStore) GetCombined(ctx context.Context, repoID int64, sha string) (model.CommitStatusState, error) {
	statuses, err := s.ListBySHA(ctx, repoID, sha)
	if err != nil {
		return "", err
	}
	return CombineStates(statuses), nil
}

// CombineStates returns the worst state among statuses: error > failure > pending > success.
// Returns empty string if statuses is empty.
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

// ListRecentSHAs returns the repo's SHAs that have statuses, most recently updated first.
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

// ListBySHAs returns the statuses for the given SHAs, ordered by sha then context.
func (s *CommitStatusStore) ListBySHAs(ctx context.Context, repoID int64, shas []string) ([]model.CommitStatus, error) {
	if len(shas) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(shas))
	args := make([]any, 0, len(shas)+1)
	args = append(args, repoID)
	for i, sha := range shas {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, sha)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, repo_id, sha, context, state, target_url, description, creator_id, run_id, created_at, updated_at
		 FROM commit_statuses WHERE repo_id = $1 AND sha IN (`+strings.Join(placeholders, ",")+`)
		 ORDER BY sha, context`,
		args...,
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

// CIStatusRow is one commit status with the number of the Run that owns it; RunID and RunNumber are nil for a status
// an outside system posted.
type CIStatusRow struct {
	SHA       string
	State     model.CommitStatusState
	RunID     *int64
	RunNumber *int
}

// ListCIBySHAs returns the state and owning Run of every status on the given SHAs in one query, so a page of commits
// costs the same however many rows it has.
func (s *CommitStatusStore) ListCIBySHAs(ctx context.Context, repoID int64, shas []string) ([]CIStatusRow, error) {
	if len(shas) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(shas))
	args := make([]any, 0, len(shas)+1)
	args = append(args, repoID)
	for i, sha := range shas {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, sha)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT cs.sha, cs.state, cs.run_id, r.number
		 FROM commit_statuses cs LEFT JOIN workflow_runs r ON r.id = cs.run_id
		 WHERE cs.repo_id = $1 AND cs.sha IN (`+strings.Join(placeholders, ",")+`)`,
		args...,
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

// ListStatesByPullIDs returns the state of every status on each pull request's stored head commit, the commit the list
// filters' ci: qualifier reads. A pull request with none is absent.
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
