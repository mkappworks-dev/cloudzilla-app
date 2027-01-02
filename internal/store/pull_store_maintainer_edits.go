package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ListMaintainerEdits returns the open pull requests from branch of the fork, or from any branch when it is empty, whose
// switch is on and that nothing in the database rules out for userID. Roles and Git are the caller's to check. A Stack inside
// the fork rules one out like auto-merge, which merges the members below its own.
func (s *PullStore) ListMaintainerEdits(ctx context.Context, forkID int64, branch string, userID int64) ([]model.PullRequest, error) {
	writable := func(r string) string {
		return r + `.deleted_at IS NULL AND NOT ` + r + `.is_archived AND NOT EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = ` + r + `.id)`
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.id, p.repo_id, p.number, p.author_id, p.head_branch, p.base_branch, p.maintainer_edits_by, p.head_list_id, p.base_list_id
		 FROM pull_requests p
		 JOIN repositories base ON base.id = p.repo_id
		 JOIN repositories fork ON fork.id = p.head_repo_id
		 JOIN users granter ON granter.id = p.maintainer_edits_by
		 WHERE p.head_repo_id = $1 AND p.repo_id <> $1 AND p.state = 'open' AND ($2 = '' OR p.head_branch = $2)
		   AND granter.suspended_at IS NULL
		   AND `+writable("base")+` AND `+writable("fork")+`
		   AND p.head_branch <> fork.default_branch
		   AND `+liveListOf("fork.id", "p.head_branch")+` IS NULL
		   AND NOT `+bansAny("base.id", "IN (p.author_id, $3)")+`
		   AND NOT `+bansAny("fork.id", "= $3")+`
		   AND NOT EXISTS (SELECT 1 FROM pull_requests other
		       WHERE other.id <> p.id AND other.state = 'open' AND other.head_branch = p.head_branch
		         AND (other.auto_merge_enabled OR other.stack_id IS NOT NULL OR EXISTS (SELECT 1 FROM merge_queue_entry_pulls q WHERE q.pull_id = other.id))
		         AND (other.head_repo_id = $1 OR other.repo_id = $1 AND `+headIsHere("other")+`))
		 ORDER BY p.id`,
		forkID, branch, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list maintainer edits: %w", err)
	}
	defer rows.Close()
	var out []model.PullRequest
	for rows.Next() {
		pr := model.PullRequest{State: model.PRStateOpen, CrossRepo: true, HeadRepoID: &forkID, Lists: &model.PullLists{}}
		if err := rows.Scan(&pr.ID, &pr.RepoID, &pr.Number, &pr.AuthorID, &pr.HeadBranch, &pr.BaseBranch, &pr.MaintainerEditsBy, &pr.Lists.Head, &pr.Lists.Base); err != nil {
			return nil, fmt.Errorf("scan maintainer edits: %w", err)
		}
		out = append(out, pr)
	}
	return out, rows.Err()
}

// AllowMaintainerEdits reports whether it turned the switch on: not when it was on, and not when the pull request closed
// or its fork went meanwhile.
func (s *PullStore) AllowMaintainerEdits(ctx context.Context, id, forkID, userID int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("allow maintainer edits: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockRows(ctx, tx, "KEY SHARE", "users", `id = $1`, userID); err != nil {
		return false, fmt.Errorf("allow maintainer edits: %w", err)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE pull_requests SET maintainer_edits_by = $3, updated_at = NOW()
		 WHERE id = $1 AND head_repo_id = $2 AND repo_id <> $2 AND state = 'open' AND maintainer_edits_by IS DISTINCT FROM $3`,
		id, forkID, userID,
	)
	if err != nil {
		return false, fmt.Errorf("allow maintainer edits: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, tx.Commit()
}

func (s *PullStore) StopMaintainerEdits(ctx context.Context, id int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests SET maintainer_edits_by = NULL, updated_at = NOW() WHERE id = $1 AND maintainer_edits_by IS NOT NULL`, id)
	if err != nil {
		return false, fmt.Errorf("stop maintainer edits: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// maintainerEditsAfterTransfer ends what the author and the fork's owner agreed to with other people.
func maintainerEditsAfterTransfer(ctx context.Context, tx *sql.Tx, repoID int64) error {
	_, err := tx.ExecContext(ctx,
		`WITH locked AS (`+pullsByID(`(repo_id = $1 OR head_repo_id = $1) AND maintainer_edits_by IS NOT NULL`)+`
		 ), stopped AS (
		     UPDATE pull_requests pr SET maintainer_edits_by = NULL, updated_at = NOW()
		     FROM locked WHERE pr.id = locked.id RETURNING pr.id
		 )
		 INSERT INTO pull_events (pull_id, actor_id, actor_name, event_type, detail)
		 SELECT id, ghost_user_id(), 'Cloudzilla', $2, $3 FROM stopped`,
		repoID, model.PullEventMaintainerEditsOff, model.MaintainerEditsOffTransfer,
	)
	if err != nil {
		return fmt.Errorf("stop maintainer edits after a transfer: %w", err)
	}
	return nil
}

func (s *PullStore) RecordMaintainerCommit(ctx context.Context, forkID int64, sha string) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO maintainer_commits (repo_id, sha) VALUES ($1, $2) ON CONFLICT DO NOTHING`, forkID, sha); err != nil {
		return fmt.Errorf("record maintainer commit: %w", err)
	}
	return nil
}

func (s *PullStore) IsMaintainerCommit(ctx context.Context, repoID int64, sha string) (bool, error) {
	var found bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM maintainer_commits WHERE repo_id = $1 AND sha = $2)`, repoID, sha).Scan(&found); err != nil {
		return false, fmt.Errorf("maintainer commit: %w", err)
	}
	return found, nil
}
