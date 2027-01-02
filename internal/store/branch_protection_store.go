package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type BranchProtectionStore struct{ db *sql.DB }

func NewBranchProtectionStore(db *sql.DB) *BranchProtectionStore {
	return &BranchProtectionStore{db: db}
}

const branchProtectionColumns = `id, repo_id, pattern, require_review_count, require_status_checks, block_force_push,
	require_pull_request, ignore_stale_approvals, require_resolved_threads, require_signed_commits,
	require_code_owner_review, allow_admin_bypass, restrict_pushes, restrict_merges, created_at, updated_at,
	merge_queue, merge_queue_builds, merge_queue_timeout_minutes`

func scanBranchProtection(row rowScanner, bp *model.BranchProtection) error {
	return row.Scan(
		&bp.ID, &bp.RepoID, &bp.Pattern, &bp.RequireReviewCount, &bp.RequireStatusChecks, &bp.BlockForcePush,
		&bp.RequirePullRequest, &bp.IgnoreStaleApprovals, &bp.RequireResolvedThreads, &bp.RequireSignedCommits,
		&bp.RequireCodeOwnerReview, &bp.AllowAdminBypass, &bp.RestrictPushes, &bp.RestrictMerges, &bp.CreatedAt, &bp.UpdatedAt,
		&bp.MergeQueue, &bp.MergeQueueBuilds, &bp.MergeQueueTimeoutMinutes,
	)
}

func (s *BranchProtectionStore) Create(ctx context.Context, bp *model.BranchProtection) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("branch protection create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	bp.RestrictPushes, bp.RestrictMerges = len(bp.PushAllowances) > 0, len(bp.MergeAllowances) > 0
	if err := createBranchProtection(ctx, tx, bp); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("branch protection create: %w", err)
	}
	return nil
}

func createBranchProtection(ctx context.Context, q querier, bp *model.BranchProtection) error {
	err := q.QueryRowContext(ctx,
		`INSERT INTO branch_protections
		 (repo_id, pattern, require_review_count, require_status_checks, block_force_push, require_pull_request,
		  ignore_stale_approvals, require_resolved_threads, require_signed_commits, require_code_owner_review,
		  allow_admin_bypass, merge_queue, merge_queue_builds, merge_queue_timeout_minutes)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		 RETURNING id, created_at, updated_at`,
		bp.RepoID, bp.Pattern, bp.RequireReviewCount, bp.RequireStatusChecks, bp.BlockForcePush, bp.RequirePullRequest,
		bp.IgnoreStaleApprovals, bp.RequireResolvedThreads, bp.RequireSignedCommits, bp.RequireCodeOwnerReview,
		bp.AllowAdminBypass, bp.MergeQueue, bp.MergeQueueBuilds, bp.MergeQueueTimeoutMinutes,
	).Scan(&bp.ID, &bp.CreatedAt, &bp.UpdatedAt)
	if err != nil {
		return fmt.Errorf("branch protection create: %w", err)
	}
	return replaceBothAllowances(ctx, q, bp)
}

func replaceBothAllowances(ctx context.Context, q querier, bp *model.BranchProtection) error {
	if err := replaceAllowances(ctx, q, bp.ID, model.AllowancePush, bp.RestrictPushes, bp.PushAllowances); err != nil {
		return err
	}
	return replaceAllowances(ctx, q, bp.ID, model.AllowanceMerge, bp.RestrictMerges, bp.MergeAllowances)
}

func (s *BranchProtectionStore) ListByRepo(ctx context.Context, repoID int64) ([]*model.BranchProtection, error) {
	return listBranchProtections(ctx, s.db, repoID)
}

func listBranchProtections(ctx context.Context, q querier, repoID int64) ([]*model.BranchProtection, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+branchProtectionColumns+` FROM branch_protections WHERE repo_id = $1 ORDER BY created_at ASC, id ASC`,
		repoID,
	)
	if err != nil {
		return nil, fmt.Errorf("branch protection list: %w", err)
	}
	defer rows.Close()
	var rules []*model.BranchProtection
	for rows.Next() {
		bp := &model.BranchProtection{}
		if err := scanBranchProtection(rows, bp); err != nil {
			return nil, err
		}
		rules = append(rules, bp)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rules, loadAllowances(ctx, q, rules)
}

func (s *BranchProtectionStore) GetByID(ctx context.Context, id int64) (*model.BranchProtection, error) {
	bp := &model.BranchProtection{}
	err := scanBranchProtection(s.db.QueryRowContext(ctx,
		`SELECT `+branchProtectionColumns+` FROM branch_protections WHERE id = $1`, id), bp)
	if err != nil {
		return nil, fmt.Errorf("branch protection get: %w", err)
	}
	return bp, loadAllowances(ctx, s.db, []*model.BranchProtection{bp})
}

// A nil allowlist stays as stored.
func (s *BranchProtectionStore) Update(ctx context.Context, bp *model.BranchProtection) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("branch protection update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := updateBranchProtection(ctx, tx, bp); err != nil {
		return err
	}
	if bp.PushAllowances != nil {
		if err := replaceAllowances(ctx, tx, bp.ID, model.AllowancePush, len(bp.PushAllowances) > 0, bp.PushAllowances); err != nil {
			return err
		}
	}
	if bp.MergeAllowances != nil {
		if err := replaceAllowances(ctx, tx, bp.ID, model.AllowanceMerge, len(bp.MergeAllowances) > 0, bp.MergeAllowances); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("branch protection update: %w", err)
	}
	return nil
}

func updateBranchProtection(ctx context.Context, q querier, bp *model.BranchProtection) error {
	_, err := q.ExecContext(ctx,
		`UPDATE branch_protections
		 SET require_review_count=$2, require_status_checks=$3, block_force_push=$4, require_pull_request=$5,
		     ignore_stale_approvals=$6, require_resolved_threads=$7, require_signed_commits=$8,
		     require_code_owner_review=$9, allow_admin_bypass=$10, merge_queue=$11, merge_queue_builds=$12,
		     merge_queue_timeout_minutes=$13, pattern=$14, updated_at=NOW()
		 WHERE id=$1`,
		bp.ID, bp.RequireReviewCount, bp.RequireStatusChecks, bp.BlockForcePush, bp.RequirePullRequest,
		bp.IgnoreStaleApprovals, bp.RequireResolvedThreads, bp.RequireSignedCommits, bp.RequireCodeOwnerReview,
		bp.AllowAdminBypass, bp.MergeQueue, bp.MergeQueueBuilds, bp.MergeQueueTimeoutMinutes, bp.Pattern,
	)
	if err != nil {
		return fmt.Errorf("branch protection update: %w", err)
	}
	return nil
}

func replaceAllowances(ctx context.Context, q querier, protectionID int64, kind model.AllowanceKind, restrict bool, list []model.BranchAllowance) error {
	if _, err := q.ExecContext(ctx,
		`DELETE FROM branch_protection_allowances WHERE protection_id=$1 AND kind=$2`, protectionID, string(kind)); err != nil {
		return fmt.Errorf("branch protection allowances clear: %w", err)
	}
	column := "restrict_pushes"
	if kind == model.AllowanceMerge {
		column = "restrict_merges"
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE branch_protections SET `+column+`=$2 WHERE id=$1`, protectionID, restrict); err != nil {
		return fmt.Errorf("branch protection restriction set: %w", err)
	}
	for _, a := range list {
		if _, err := q.ExecContext(ctx,
			`INSERT INTO branch_protection_allowances (protection_id, kind, user_id, team_id) VALUES ($1, $2, $3, $4)
			 ON CONFLICT DO NOTHING`,
			protectionID, string(kind), a.UserID, a.TeamID); err != nil {
			return fmt.Errorf("branch protection allowance add: %w", err)
		}
	}
	return nil
}

// Both lists end up non-nil so a rule read from the store is never mistaken for "leave the lists alone" on
// update.
func loadAllowances(ctx context.Context, q querier, rules []*model.BranchProtection) error {
	if len(rules) == 0 {
		return nil
	}
	byID := make(map[int64]*model.BranchProtection, len(rules))
	placeholders := make([]string, len(rules))
	args := make([]any, len(rules))
	for i, r := range rules {
		r.PushAllowances, r.MergeAllowances = []model.BranchAllowance{}, []model.BranchAllowance{}
		byID[r.ID] = r
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = r.ID
	}
	rows, err := q.QueryContext(ctx,
		`SELECT a.protection_id, a.kind, a.user_id, u.username, a.team_id, o.name, t.slug
		 FROM branch_protection_allowances a
		 LEFT JOIN users u ON u.id = a.user_id
		 LEFT JOIN teams t ON t.id = a.team_id
		 LEFT JOIN organizations o ON o.id = t.org_id
		 WHERE a.protection_id IN (`+strings.Join(placeholders, ",")+`)
		 ORDER BY a.id`, args...)
	if err != nil {
		return fmt.Errorf("branch protection allowances list: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var protectionID int64
		var kind string
		a, err := scanAllowance(rows, &protectionID, &kind)
		if err != nil {
			return err
		}
		r := byID[protectionID]
		if kind == string(model.AllowancePush) {
			r.PushAllowances = append(r.PushAllowances, a)
		} else {
			r.MergeAllowances = append(r.MergeAllowances, a)
		}
	}
	return rows.Err()
}

func (s *BranchProtectionStore) IsAllowed(ctx context.Context, protectionID int64, kind model.AllowanceKind, userID int64) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM branch_protection_allowances a
		   WHERE a.protection_id = $1 AND a.kind = $2
		     AND (a.user_id = $3 OR a.team_id IN (SELECT team_id FROM team_members WHERE user_id = $3))
		 )`, protectionID, string(kind), userID).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("branch protection allowance check: %w", err)
	}
	return ok, nil
}

func (s *BranchProtectionStore) Delete(ctx context.Context, id, repoID int64) error {
	return deleteBranchProtection(ctx, s.db, id, repoID)
}

func deleteBranchProtection(ctx context.Context, q querier, id, repoID int64) error {
	_, err := q.ExecContext(ctx,
		`DELETE FROM branch_protections WHERE id=$1 AND repo_id=$2`,
		id, repoID,
	)
	return err
}

// warnedPatterns dedupes the malformed-pattern warning: MatchForBranch runs on every push.
var warnedPatterns sync.Map

func (s *BranchProtectionStore) MatchForBranch(ctx context.Context, repoID int64, branchName string) (*model.BranchProtection, error) {
	rules, err := s.ListByRepo(ctx, repoID)
	if err != nil {
		return nil, err
	}
	return MatchProtection(rules, branchName), nil
}

func MatchProtection(rules []*model.BranchProtection, branchName string) *model.BranchProtection {
	for _, rule := range rules {
		matched, err := filepath.Match(rule.Pattern, branchName)
		if err != nil {
			// Rows stored before create validated patterns; a migration to fix them is deferred.
			if _, seen := warnedPatterns.LoadOrStore(rule.Pattern, struct{}{}); !seen {
				slog.Warn("branch protection rule skipped: malformed pattern", "rule_id", rule.ID, "repo_id", rule.RepoID, "pattern", rule.Pattern)
			}
			continue
		}
		if matched {
			return rule
		}
	}
	return nil
}
