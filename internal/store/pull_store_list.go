package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func (s *PullStore) ListFiltered(ctx context.Context, repoID int64, sight PullSight, f ListFilter) ([]model.PullRequest, int, error) {
	b := &listBuilder{args: []any{repoID, sight.arg()}}
	where := []string{"pr.repo_id = $1", seenBy("pr", "$2"), pullStateCond(b, f.State)}
	where = append(where, f.where(pullListTable, b)...)
	cond := strings.Join(where, " AND ")

	var total int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pull_requests pr LEFT JOIN users u ON u.id = pr.author_id WHERE `+cond, b.args...,
	).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("pr list count: %w", err)
	}

	paging := ""
	if f.Limit > 0 {
		paging = " LIMIT " + b.arg(f.Limit) + " OFFSET " + b.arg(f.Offset)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, pr.repo_id, pr.number, pr.author_id, `+authorName("pr", "u")+` AS author_name,
		        pr.title, pr.body, pr.state, pr.head_branch, pr.base_branch,
		        pr.created_at, pr.updated_at, pr.merged_at, pr.closed_at, pr.is_draft, pr.draft_at,
		        pr.auto_merge_enabled, pr.auto_merge_strategy, pr.head_sha, pr.head_list_id, pr.base_list_id
		 FROM pull_requests pr
		 LEFT JOIN users u ON u.id = pr.author_id
		 WHERE `+cond+`
		 ORDER BY `+f.orderBy(pullListTable)+paging, b.args...)
	if err != nil {
		return nil, 0, fmt.Errorf("pr list filtered: %w", err)
	}
	defer rows.Close()
	prs, err := scanPullRows(rows)
	if err != nil {
		return nil, 0, err
	}
	return prs, total, nil
}

func (s *PullStore) ListPage(ctx context.Context, repoID int64, sight PullSight, state string, limit, offset int) ([]model.PullRequest, int, error) {
	where := `pr.repo_id = $1 AND ($2 = '' OR pr.state = $2) AND ` + seenBy("pr", "$3")
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, pr.repo_id, pr.number, pr.author_id, `+authorName("pr", "u")+` AS author_name,
		        pr.title, pr.body, pr.state, pr.head_branch, pr.base_branch,
		        pr.created_at, pr.updated_at, pr.merged_at, pr.closed_at, pr.is_draft, pr.draft_at,
		        pr.auto_merge_enabled, pr.auto_merge_strategy, pr.head_sha, pr.head_list_id, pr.base_list_id,
		        COUNT(*) OVER ()
		 FROM pull_requests pr
		 LEFT JOIN users u ON u.id = pr.author_id
		 WHERE `+where+`
		 ORDER BY pr.number DESC LIMIT $4 OFFSET $5`,
		repoID, state, sight.arg(), limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("pr list page: %w", err)
	}
	defer rows.Close()
	var total int
	prs, err := scanPullRowsCounted(rows, &total)
	if err != nil {
		return nil, 0, err
	}
	if len(prs) == 0 && offset > 0 {
		err = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pull_requests pr WHERE `+where, repoID, state, sight.arg()).Scan(&total)
	}
	return prs, total, err
}

func pullStateCond(b *listBuilder, state string) string {
	switch state {
	case "open":
		return "pr.state = 'open'"
	case "ready":
		return "pr.state = 'open' AND NOT pr.is_draft"
	case "draft":
		return "pr.state = 'open' AND pr.is_draft"
	case "merged", "closed":
		return "pr.state = " + b.arg(state)
	}
	return "TRUE"
}

type PullStateCounts struct {
	Open, Merged, Closed int
}

func (s *PullStore) CountByState(ctx context.Context, repoID int64, sight PullSight) (PullStateCounts, error) {
	var c PullStateCounts
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FILTER (WHERE state = 'open'),
		        COUNT(*) FILTER (WHERE state = 'merged'),
		        COUNT(*) FILTER (WHERE state = 'closed')
		 FROM pull_requests p WHERE repo_id = $1 AND `+seenBy("p", "$2"), repoID, sight.arg(),
	).Scan(&c.Open, &c.Merged, &c.Closed)
	if err != nil {
		return c, fmt.Errorf("pr count by state: %w", err)
	}
	return c, nil
}

type ReviewRequirement struct {
	Count     int
	FreshOnly bool
}

// Must match the merge check: any changes requested wins, then enough approvals (at least one), then "required" when the
// base branch demands approvals it lacks.
func reviewStateExpr(b *listBuilder, required map[string]ReviewRequirement) string {
	branches := make([]string, 0, len(required))
	counts := make([]int32, 0, len(required))
	fresh := []string{}
	for br, req := range required {
		branches = append(branches, br)
		counts = append(counts, int32(req.Count))
		if req.FreshOnly {
			fresh = append(fresh, br)
		}
	}
	req := `COALESCE((SELECT t.n FROM unnest(` + b.arg(branches) + `::text[], ` + b.arg(counts) + `::int[]) AS t(branch, n)
		WHERE t.branch = pr.base_branch), 0)`
	return `(CASE
		WHEN EXISTS (SELECT 1 FROM pull_reviews rv WHERE rv.pull_id = pr.id AND rv.state = 'changes_requested' AND ` + reviewCounts("rv") + `)
			THEN 'changes_requested'
		WHEN (SELECT COUNT(*) FROM pull_reviews rv WHERE rv.pull_id = pr.id AND rv.state = 'approved' AND ` + reviewCounts("rv") + `
				AND (NOT pr.base_branch = ANY(` + b.arg(fresh) + `::text[]) OR rv.commit_sha = COALESCE(pr.head_sha, '')))
			>= GREATEST(` + req + `, 1) THEN 'approved'
		WHEN ` + req + ` > 0 THEN 'required'
		ELSE 'none' END)`
}

func (s *PullStore) ReviewStates(ctx context.Context, pullIDs []int64, required map[string]ReviewRequirement) (map[int64]string, error) {
	out := make(map[int64]string, len(pullIDs))
	if len(pullIDs) == 0 {
		return out, nil
	}
	b := &listBuilder{}
	expr := reviewStateExpr(b, required)
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, `+expr+` FROM pull_requests pr WHERE pr.id = ANY(`+b.arg(pullIDs)+`::bigint[])`, b.args...)
	if err != nil {
		return nil, fmt.Errorf("pr review states: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var state string
		if err := rows.Scan(&id, &state); err != nil {
			return nil, fmt.Errorf("pr review states scan: %w", err)
		}
		out[id] = state
	}
	return out, rows.Err()
}

func (s *PullStore) BaseBranches(ctx context.Context, repoID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT base_branch FROM pull_requests WHERE repo_id = $1`, repoID)
	if err != nil {
		return nil, fmt.Errorf("pr base branches: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var br string
		if err := rows.Scan(&br); err != nil {
			return nil, fmt.Errorf("pr base branches scan: %w", err)
		}
		out = append(out, br)
	}
	return out, rows.Err()
}
