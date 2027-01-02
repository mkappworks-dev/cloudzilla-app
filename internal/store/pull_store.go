package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type PullListItem struct {
	ID           int64
	Number       int
	Title        string
	State        string
	IsDraft      bool
	AuthorID     int64
	AuthorName   string
	RepoFullName string
	UpdatedAt    time.Time
	CreatedAt    time.Time
	HeadBranch   string
	BaseBranch   string
	CrossRepo    bool
	Private      bool
}

type PullStore struct {
	db txConn
}

func NewPullStore(database *sql.DB) *PullStore {
	return &PullStore{db: txConn{database}}
}

func headRepoID(pr *model.PullRequest) int64 {
	if pr.HeadRepoID != nil {
		return *pr.HeadRepoID
	}
	return pr.RepoID
}

// crossRepoColumn selects setHeadRepo's CrossRepo rule for the pull_requests row aliased a.
func crossRepoColumn(a string) string {
	return "((" + a + ".head_repo_id IS NOT NULL AND " + a + ".head_repo_id <> " + a + ".repo_id) OR (" + a + ".head_repo_id IS NULL AND " + a + ".head_repo_label <> '')) AS cross_repo"
}

// A head that is gone has no id but still has its label, and the PR is still a cross-repository one.
func setHeadRepo(pr *model.PullRequest, id sql.NullInt64, label string) {
	if id.Valid {
		pr.HeadRepoID = &id.Int64
	}
	if (id.Valid && id.Int64 != pr.RepoID) || (!id.Valid && label != "") {
		pr.HeadRepo = label
		pr.CrossRepo = true
	}
}

// pullVisibleTo is RefView.SeesPull for the user ID in placeholder u, without admin mode, like issueVisibleTo. It leaves out whether the
// repository itself is readable when the pull request has no Invite list.
func pullVisibleTo(p, u string) string {
	return listsOpenTo(p+".repo_id", u, p+".head_list_id", p+".base_list_id")
}

func onInviteList(list, u string) string {
	return `EXISTS (SELECT 1 FROM invite_lists il WHERE il.id = ` + list + ` AND (il.created_by = ` + u +
		` OR EXISTS (SELECT 1 FROM invite_list_members ilm WHERE ilm.list_id = il.id AND ilm.user_id = ` + u + `)))`
}

// listsOpenTo holds when none of the nullable list columns hides its row of repo from u.
func listsOpenTo(repo, u string, lists ...string) string {
	var none, on []string
	for _, l := range lists {
		none = append(none, l+` IS NULL`)
		on = append(on, `(`+l+` IS NULL OR `+onInviteList(l, u)+`)`)
	}
	return `((` + strings.Join(none, ` AND `) + `)` +
		` OR EXISTS (SELECT 1 FROM repositories vr WHERE vr.id = ` + repo + ` AND (` + ownedBy("vr", u) +
		` OR EXISTS (SELECT 1 FROM permissions vperm WHERE vperm.repo_id = vr.id AND vperm.user_id = ` + u + ` AND vperm.role = 'admin' AND ` + notBanned("vr.id", u) + `)` +
		` OR ` + teamGrants("vr", u, `'admin'`) +
		` OR (` + readableBy("vr", u) + ` AND ` + strings.Join(on, ` AND `) + `))))`
}

// PullSight says which pull requests of one repository a query may return. The zero value sees only those on no Invite
// list.
type PullSight struct {
	All   bool
	Lists []int64
}

func (p PullSight) arg() any {
	if p.All {
		return nil
	}
	return append([]int64{}, p.Lists...)
}

// seenBy is RefView.SeesPull for the PullSight.arg in placeholder n.
func seenBy(p, n string) string {
	n += `::bigint[]`
	onList := func(list string) string { return `(` + list + ` IS NULL OR ` + list + ` = ANY(` + n + `))` }
	return `(` + n + ` IS NULL OR (` + onList(p+".head_list_id") + ` AND ` + onList(p+".base_list_id") + `))`
}

func (s *PullStore) Create(ctx context.Context, pr *model.PullRequest) error {
	var num int
	err := s.db.QueryRowContext(ctx,
		`SELECT GREATEST((SELECT COALESCE(MAX(number), 0) FROM pull_requests WHERE repo_id = $1),
		                 (SELECT number_floor FROM repositories WHERE id = $1), `+lastDeleted("$1", model.ThreadKindPull)+`) + 1`,
		pr.RepoID,
	).Scan(&num)
	if err != nil {
		return fmt.Errorf("pr next num: %w", err)
	}
	pr.Number = num
	pr.Lists = &model.PullLists{}

	var mergedAt, closedAt, draftAt sql.NullTime
	var autoMergeStrategy sql.NullString
	var headSHAOut sql.NullString
	err = s.db.QueryRowContext(ctx,
		`INSERT INTO pull_requests (repo_id, number, author_id, title, body, state, head_branch, base_branch, is_draft, draft_at, head_sha, head_repo_id, head_repo_label, head_list_id, base_list_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, CASE WHEN $9 THEN NOW() END, $10, $11, $12,
		         CASE WHEN $1::bigint = $11::bigint THEN `+liveListOf("$1::bigint", "$7::text")+` END, `+liveListOf("$1::bigint", "$8::text")+`)
		 RETURNING id, created_at, updated_at, merged_at, closed_at, is_draft, draft_at, auto_merge_enabled, auto_merge_strategy, head_sha, head_list_id, base_list_id`,
		pr.RepoID, pr.Number, pr.AuthorID, pr.Title, pr.Body,
		string(pr.State), pr.HeadBranch, pr.BaseBranch, pr.IsDraft, sql.NullString{String: pr.HeadSHA, Valid: pr.HeadSHA != ""},
		headRepoID(pr), pr.HeadRepo,
	).Scan(&pr.ID, &pr.CreatedAt, &pr.UpdatedAt, &mergedAt, &closedAt,
		&pr.IsDraft, &draftAt, &pr.AutoMergeEnabled, &autoMergeStrategy, &headSHAOut, &pr.Lists.Head, &pr.Lists.Base)
	if headSHAOut.Valid {
		pr.HeadSHA = headSHAOut.String
	}
	if err != nil {
		return fmt.Errorf("pr create: %w", err)
	}
	if mergedAt.Valid {
		pr.MergedAt = &mergedAt.Time
	}
	if closedAt.Valid {
		pr.ClosedAt = &closedAt.Time
	}
	if draftAt.Valid {
		pr.DraftAt = &draftAt.Time
	}
	if autoMergeStrategy.Valid {
		pr.AutoMergeStrategy = autoMergeStrategy.String
	}
	return nil
}

func (s *PullStore) List(ctx context.Context, repoID int64, sight PullSight) ([]model.PullRequest, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, pr.repo_id, pr.number, pr.author_id, `+authorName("pr", "u")+` AS author_name,
		        pr.title, pr.body, pr.state, pr.head_branch, pr.base_branch,
		        pr.created_at, pr.updated_at, pr.merged_at, pr.closed_at, pr.is_draft, pr.draft_at,
		        pr.auto_merge_enabled, pr.auto_merge_strategy, pr.head_sha, pr.head_list_id, pr.base_list_id
		 FROM pull_requests pr
		 LEFT JOIN users u ON u.id = pr.author_id
		 WHERE pr.repo_id = $1 AND `+seenBy("pr", "$2")+` ORDER BY pr.number DESC`,
		repoID, sight.arg(),
	)
	if err != nil {
		return nil, fmt.Errorf("pr list: %w", err)
	}
	defer rows.Close()
	return scanPullRows(rows)
}

var pullAuthor = `(SELECT ` + authorName("pull_requests", "u") + ` FROM users u WHERE u.id = pull_requests.author_id), ` +
	importedAuthor("pull_requests") + `, ` + importedAccount("pull_requests")

func (s *PullStore) GetByNumber(ctx context.Context, repoID int64, number int) (*model.PullRequest, error) {
	pr := &model.PullRequest{Lists: &model.PullLists{}}
	var mergedAt, closedAt, draftAt sql.NullTime
	var autoMergeStrategy, headSHA sql.NullString
	var autoMergeBy sql.NullInt64
	var mergedBaseSHA, mergedHeadSHA, mergedCommitSHA sql.NullString
	var headRepo, stackID sql.NullInt64
	var headRepoLabel string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, repo_id, number, author_id, title, body, state, head_branch, base_branch,
		        created_at, updated_at, merged_at, closed_at, is_draft, draft_at,
		        auto_merge_enabled, auto_merge_strategy, head_sha, auto_merge_by, auto_merge_publish_to, auto_merge_head_sha,
		        merged_base_sha, merged_head_sha, merged_commit_sha, head_repo_id,
		        COALESCE((SELECT owner_name || '/' || name FROM repositories WHERE id = pull_requests.head_repo_id), head_repo_label),
		        stack_id, COALESCE(stack_position, 0), stack_base_sha, needs_restack, restack_reason, head_list_id, base_list_id, maintainer_edits_by,
		        `+pullAuthor+`
		 FROM pull_requests WHERE repo_id = $1 AND number = $2`,
		repoID, number,
	).Scan(&pr.ID, &pr.RepoID, &pr.Number, &pr.AuthorID, &pr.Title, &pr.Body,
		&pr.State, &pr.HeadBranch, &pr.BaseBranch,
		&pr.CreatedAt, &pr.UpdatedAt, &mergedAt, &closedAt,
		&pr.IsDraft, &draftAt, &pr.AutoMergeEnabled, &autoMergeStrategy, &headSHA, &autoMergeBy, &pr.AutoMergePublishTo, &pr.AutoMergeHeadSHA,
		&mergedBaseSHA, &mergedHeadSHA, &mergedCommitSHA, &headRepo, &headRepoLabel,
		&stackID, &pr.StackPosition, &pr.StackBaseSHA, &pr.NeedsRestack, &pr.RestackReason, &pr.Lists.Head, &pr.Lists.Base, &pr.MaintainerEditsBy, &pr.AuthorName, &pr.ImportedAuthor, &pr.ImportedAccountID)
	if err != nil {
		return nil, fmt.Errorf("pr get: %w", err)
	}
	if mergedAt.Valid {
		pr.MergedAt = &mergedAt.Time
	}
	if closedAt.Valid {
		pr.ClosedAt = &closedAt.Time
	}
	if draftAt.Valid {
		pr.DraftAt = &draftAt.Time
	}
	if autoMergeStrategy.Valid {
		pr.AutoMergeStrategy = autoMergeStrategy.String
	}
	if headSHA.Valid {
		pr.HeadSHA = headSHA.String
	}
	pr.MergedBaseSHA = mergedBaseSHA.String
	pr.MergedHeadSHA = mergedHeadSHA.String
	pr.MergedCommitSHA = mergedCommitSHA.String
	if autoMergeBy.Valid {
		pr.AutoMergeBy = &autoMergeBy.Int64
	}
	setHeadRepo(pr, headRepo, headRepoLabel)
	if stackID.Valid {
		pr.StackID = &stackID.Int64
	}
	return pr, nil
}

func (s *PullStore) UpdateState(ctx context.Context, id int64, state model.PRState) error {
	now := time.Now().UTC()
	switch state {
	case model.PRStateMerged:
		_, err := s.db.ExecContext(ctx,
			`UPDATE pull_requests SET state = $1, merged_at = $2, updated_at = $3, maintainer_edits_by = NULL WHERE id = $4`,
			string(state), sql.NullTime{Time: now, Valid: true}, now, id,
		)
		return err
	case model.PRStateClosed:
		_, err := s.db.ExecContext(ctx,
			// DECISION(maintainer-edits-end): every statement that closes or merges a pull request also turns off edits by
			// maintainers, because a writer of the base can reopen it and must not regain access to the fork. Remove only
			// with that switch.
			`UPDATE pull_requests SET state = $1, closed_at = $2, updated_at = $3, maintainer_edits_by = NULL WHERE id = $4`,
			string(state), sql.NullTime{Time: now, Valid: true}, now, id,
		)
		return err
	default:
		res, err := s.db.ExecContext(ctx,
			// A branch of its name may have become private while it was closed.
			`UPDATE pull_requests pr SET state = $1, updated_at = $2, `+keepLists+` WHERE id = $3 AND `+onAnotherList+` IS NOT TRUE`,
			string(state), now, id,
		)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return err
		}
		return ErrPullOnAnotherList
	}
}

// The tips a merge saw. A recorded range is kept; only one backfill left empty is replaced.
func (s *PullStore) SetMergedRange(ctx context.Context, id int64, baseSHA, headSHA string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests SET merged_base_sha = $2, merged_head_sha = $3
		 WHERE id = $1 AND state = 'merged' AND COALESCE(merged_head_sha, '') = ''`,
		id, baseSHA, headSHA,
	)
	return err
}

func (s *PullStore) SetMergedCommit(ctx context.Context, id int64, sha string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests SET merged_commit_sha = $2 WHERE id = $1 AND state = 'merged'`, id, sha)
	return err
}

func (s *PullStore) MergedWithoutRange(ctx context.Context) ([]model.PullRequest, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, r.owner_name, r.name, pr.number, pr.head_branch, pr.base_branch
		 FROM pull_requests pr
		 JOIN repositories r ON r.id = pr.repo_id AND r.deleted_at IS NULL
		 WHERE pr.state = 'merged' AND pr.merged_head_sha IS NULL
		 ORDER BY pr.id`,
	)
	if err != nil {
		return nil, fmt.Errorf("pr merged without range: %w", err)
	}
	defer rows.Close()
	var out []model.PullRequest
	for rows.Next() {
		var pr model.PullRequest
		if err := rows.Scan(&pr.ID, &pr.RepoOwner, &pr.RepoName, &pr.Number, &pr.HeadBranch, &pr.BaseBranch); err != nil {
			return nil, fmt.Errorf("pr merged without range scan: %w", err)
		}
		out = append(out, pr)
	}
	return out, rows.Err()
}

func (s *PullStore) SetDraft(ctx context.Context, id int64, isDraft bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests
		  SET is_draft = $1,
		      draft_at = CASE WHEN $1 = TRUE THEN NOW() ELSE draft_at END,
		      updated_at = NOW()
		WHERE id = $2`,
		isDraft, id,
	)
	return err
}

func (s *PullStore) UpdateTitle(ctx context.Context, id int64, title string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests SET title = $1, updated_at = NOW() WHERE id = $2`,
		title, id,
	)
	return err
}

func (s *PullStore) UpdateBody(ctx context.Context, id int64, body string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests SET body = $1, updated_at = NOW() WHERE id = $2`,
		body, id,
	)
	return err
}

func (s *PullStore) SetAutoMerge(ctx context.Context, id int64, enabled bool, strategy string, byUserID, publishTo *int64, headSHA string) error {
	var strat sql.NullString
	if strategy != "" {
		strat = sql.NullString{String: strategy, Valid: true}
	}
	if !enabled {
		byUserID, publishTo, headSHA = nil, nil, ""
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("set auto-merge: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockRows(ctx, tx, "KEY SHARE", "users", `id = $1`, byUserID); err != nil {
		return fmt.Errorf("set auto-merge: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE pull_requests
		 SET auto_merge_enabled  = $2,
		     auto_merge_strategy = $3,
		     auto_merge_by       = $4,
		     auto_merge_publish_to = $5,
		     auto_merge_head_sha = $6,
		     updated_at          = NOW()
		 WHERE id = $1`,
		id, enabled, strat, byUserID, publishTo, headSHA,
	); err != nil {
		return fmt.Errorf("set auto-merge: %w", err)
	}
	return tx.Commit()
}

func (s *PullStore) AutoMergePublishTo(ctx context.Context, id int64) (*int64, error) {
	var to *int64
	err := s.db.QueryRowContext(ctx, `SELECT auto_merge_publish_to FROM pull_requests WHERE id = $1 AND auto_merge_enabled`, id).Scan(&to)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return to, err
}

func (s *PullStore) ListOpen(ctx context.Context, repoID int64) ([]model.PullRequest, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, pr.repo_id, pr.number, pr.author_id, `+authorName("pr", "u")+` AS author_name,
		        pr.title, pr.body, pr.state, pr.head_branch, pr.base_branch,
		        pr.created_at, pr.updated_at, pr.merged_at, pr.closed_at, pr.is_draft, pr.draft_at,
		        pr.auto_merge_enabled, pr.auto_merge_strategy, pr.head_sha, pr.head_list_id, pr.base_list_id
		 FROM pull_requests pr
		 LEFT JOIN users u ON u.id = pr.author_id
		 WHERE pr.repo_id = $1 AND pr.state = 'open' ORDER BY pr.number DESC`,
		repoID,
	)
	if err != nil {
		return nil, fmt.Errorf("pr list open: %w", err)
	}
	defer rows.Close()
	return scanPullRows(rows)
}

func (s *PullStore) ListOpenByHeadBranch(ctx context.Context, repoID int64, branch string) ([]model.PullRequest, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, pr.repo_id, pr.number, pr.author_id, `+authorName("pr", "u")+` AS author_name,
		        pr.title, pr.body, pr.state, pr.head_branch, pr.base_branch,
		        pr.created_at, pr.updated_at, pr.merged_at, pr.closed_at, pr.is_draft, pr.draft_at,
		        pr.auto_merge_enabled, pr.auto_merge_strategy, pr.head_sha, pr.head_list_id, pr.base_list_id
		 FROM pull_requests pr
		 LEFT JOIN users u ON u.id = pr.author_id
		 WHERE pr.repo_id = $1 AND pr.state = 'open' AND pr.head_branch = $2
		   AND (pr.head_repo_id = pr.repo_id OR (pr.head_repo_id IS NULL AND pr.head_repo_label = ''))
		 ORDER BY pr.number DESC`,
		repoID, branch,
	)
	if err != nil {
		return nil, fmt.Errorf("pr list open by head branch: %w", err)
	}
	defer rows.Close()
	return scanPullRows(rows)
}

func (s *PullStore) GetByID(ctx context.Context, id int64) (*model.PullRequest, error) {
	pr := &model.PullRequest{Lists: &model.PullLists{}}
	var mergedAt, closedAt, draftAt sql.NullTime
	var autoMergeStrategy, headSHA sql.NullString
	var autoMergeBy sql.NullInt64
	var mergedBaseSHA, mergedHeadSHA, mergedCommitSHA sql.NullString
	var headRepo, stackID sql.NullInt64
	var headRepoLabel string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, repo_id, number, author_id, title, body, state, head_branch, base_branch,
		        created_at, updated_at, merged_at, closed_at, is_draft, draft_at,
		        auto_merge_enabled, auto_merge_strategy, head_sha, auto_merge_by, auto_merge_publish_to, auto_merge_head_sha,
		        merged_base_sha, merged_head_sha, merged_commit_sha, head_repo_id,
		        COALESCE((SELECT owner_name || '/' || name FROM repositories WHERE id = pull_requests.head_repo_id), head_repo_label),
		        stack_id, COALESCE(stack_position, 0), stack_base_sha, needs_restack, restack_reason, head_list_id, base_list_id, maintainer_edits_by,
		        `+pullAuthor+`
		 FROM pull_requests WHERE id = $1`,
		id,
	).Scan(&pr.ID, &pr.RepoID, &pr.Number, &pr.AuthorID, &pr.Title, &pr.Body,
		&pr.State, &pr.HeadBranch, &pr.BaseBranch,
		&pr.CreatedAt, &pr.UpdatedAt, &mergedAt, &closedAt,
		&pr.IsDraft, &draftAt, &pr.AutoMergeEnabled, &autoMergeStrategy, &headSHA, &autoMergeBy, &pr.AutoMergePublishTo, &pr.AutoMergeHeadSHA,
		&mergedBaseSHA, &mergedHeadSHA, &mergedCommitSHA, &headRepo, &headRepoLabel,
		&stackID, &pr.StackPosition, &pr.StackBaseSHA, &pr.NeedsRestack, &pr.RestackReason, &pr.Lists.Head, &pr.Lists.Base, &pr.MaintainerEditsBy, &pr.AuthorName, &pr.ImportedAuthor, &pr.ImportedAccountID)
	if err != nil {
		return nil, fmt.Errorf("pr get by id: %w", err)
	}
	if mergedAt.Valid {
		pr.MergedAt = &mergedAt.Time
	}
	if closedAt.Valid {
		pr.ClosedAt = &closedAt.Time
	}
	if draftAt.Valid {
		pr.DraftAt = &draftAt.Time
	}
	if autoMergeStrategy.Valid {
		pr.AutoMergeStrategy = autoMergeStrategy.String
	}
	if headSHA.Valid {
		pr.HeadSHA = headSHA.String
	}
	pr.MergedBaseSHA = mergedBaseSHA.String
	pr.MergedHeadSHA = mergedHeadSHA.String
	pr.MergedCommitSHA = mergedCommitSHA.String
	if autoMergeBy.Valid {
		pr.AutoMergeBy = &autoMergeBy.Int64
	}
	setHeadRepo(pr, headRepo, headRepoLabel)
	if stackID.Valid {
		pr.StackID = &stackID.Int64
	}
	return pr, nil
}

func scanPullRows(rows *sql.Rows) ([]model.PullRequest, error) {
	return scanPullRowsCounted(rows, nil)
}

func scanPullRowsCounted(rows *sql.Rows, total *int) ([]model.PullRequest, error) {
	prs := []model.PullRequest{}
	for rows.Next() {
		pr := model.PullRequest{Lists: &model.PullLists{}}
		var mergedAt, closedAt, draftAt sql.NullTime
		var autoMergeStrategy, headSHA sql.NullString
		dest := []any{
			&pr.ID, &pr.RepoID, &pr.Number, &pr.AuthorID, &pr.AuthorName, &pr.Title, &pr.Body,
			&pr.State, &pr.HeadBranch, &pr.BaseBranch,
			&pr.CreatedAt, &pr.UpdatedAt, &mergedAt, &closedAt,
			&pr.IsDraft, &draftAt, &pr.AutoMergeEnabled, &autoMergeStrategy, &headSHA, &pr.Lists.Head, &pr.Lists.Base,
		}
		if total != nil {
			dest = append(dest, total)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if mergedAt.Valid {
			pr.MergedAt = &mergedAt.Time
		}
		if closedAt.Valid {
			pr.ClosedAt = &closedAt.Time
		}
		if draftAt.Valid {
			pr.DraftAt = &draftAt.Time
		}
		if autoMergeStrategy.Valid {
			pr.AutoMergeStrategy = autoMergeStrategy.String
		}
		if headSHA.Valid {
			pr.HeadSHA = headSHA.String
		}
		prs = append(prs, pr)
	}
	return prs, rows.Err()
}

func (s *PullStore) CountCreatedSince(ctx context.Context, repoID int64, sight PullSight, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pull_requests p WHERE repo_id = $1 AND created_at >= $2 AND `+seenBy("p", "$3"),
		repoID, since, sight.arg(),
	).Scan(&n)
	return n, err
}

func (s *PullStore) CountMergedSince(ctx context.Context, repoID int64, sight PullSight, since time.Time) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pull_requests p WHERE repo_id = $1 AND state = 'merged' AND merged_at >= $2 AND `+seenBy("p", "$3"),
		repoID, since, sight.arg(),
	).Scan(&n)
	return n, err
}

func (s *PullStore) WeeklyCreated(ctx context.Context, repoID int64, sight PullSight, weeks int) ([]int, error) {
	weeks = clampWeeks(weeks)
	q := `
		WITH w AS (
			SELECT generate_series(
				date_trunc('week', (NOW() AT TIME ZONE 'UTC') - ($2::int - 1) * interval '1 week'),
				date_trunc('week', (NOW() AT TIME ZONE 'UTC')),
				interval '1 week'
			) AS ws
		)
		SELECT COALESCE(COUNT(p.id), 0)::int
		FROM w
		LEFT JOIN pull_requests p ON date_trunc('week', p.created_at AT TIME ZONE 'UTC') = w.ws AND p.repo_id = $1 AND ` + seenBy("p", "$3") + `
		GROUP BY w.ws
		ORDER BY w.ws ASC
	`
	rows, err := s.db.QueryContext(ctx, q, repoID, weeks, sight.arg())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var n int
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *PullStore) CountOpen(ctx context.Context, repoID int64, sight PullSight) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pull_requests p WHERE repo_id = $1 AND state = 'open' AND `+seenBy("p", "$2"),
		repoID, sight.arg(),
	).Scan(&n)
	return n, err
}

func (s *PullStore) CountOpenByRepoIDs(ctx context.Context, repoIDs []int64, viewer *int64) (map[int64]int, error) {
	if len(repoIDs) == 0 {
		return map[int64]int{}, nil
	}
	q := `SELECT p.repo_id, COUNT(*) FROM pull_requests p WHERE p.state = 'open' AND p.repo_id = ANY($1::bigint[])
	      AND ` + pullVisibleTo("p", "$2") + ` GROUP BY p.repo_id`
	rows, err := s.db.QueryContext(ctx, q, repoIDs, viewerID(viewer))
	if err != nil {
		return nil, fmt.Errorf("pr count open by repo ids: %w", err)
	}
	defer rows.Close()
	result := make(map[int64]int, len(repoIDs))
	for rows.Next() {
		var repoID int64
		var count int
		if err := rows.Scan(&repoID, &count); err != nil {
			return nil, err
		}
		result[repoID] = count
	}
	return result, rows.Err()
}

func (s *PullStore) CountOpenAssignedTo(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(DISTINCT p.id)
		 FROM pull_requests p
		 JOIN repositories r ON r.id = p.repo_id
		 JOIN pull_assignees a ON a.pull_id = p.id
		 WHERE p.state = 'open' AND r.deleted_at IS NULL AND a.user_id = $1
		   AND `+readableBy("r", "$1")+` AND `+pullVisibleTo("p", "$1"),
		userID,
	).Scan(&n)
	return n, err
}

// The Pull requests tab's badge: the count of the "Created by you" list that tab opens on.
func (s *PullStore) CountOpenAuthoredBy(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*)
		 FROM pull_requests p
		 JOIN repositories r ON r.id = p.repo_id
		 WHERE p.state = 'open' AND r.deleted_at IS NULL AND p.author_id = $1
		   AND `+readableBy("r", "$1")+` AND `+pullVisibleTo("p", "$1"),
		userID,
	).Scan(&n)
	return n, err
}

// The query is composed only from in-code fragments, never caller input, so the concatenation is injection-safe.
func (s *PullStore) CountsForUser(ctx context.Context, userID int64) (map[string]int, error) {
	vis := readableBy("r", "$1") + ` AND ` + pullVisibleTo("p", "$1")
	const (
		created         = `p.author_id = $1`
		assigned        = `EXISTS (SELECT 1 FROM pull_assignees pa WHERE pa.pull_id = p.id AND pa.user_id = $1)`
		reviewRequested = `EXISTS (SELECT 1 FROM pull_reviews prv WHERE prv.pull_id = p.id AND prv.author_id = $1 AND prv.state = 'requested')`
		mentioned       = `EXISTS (SELECT 1 FROM mentions m JOIN comments c ON c.id = m.comment_id WHERE c.pull_id = p.id AND m.user_id = $1)`
		all             = `(` + created + ` OR ` + assigned + ` OR ` + reviewRequested + ` OR ` + mentioned + `)`
	)
	sub := func(state, cond string) string {
		return `(SELECT COUNT(*) FROM pull_requests p JOIN repositories r ON r.id = p.repo_id
		         WHERE r.deleted_at IS NULL AND p.state = '` + state + `' AND ` + cond + ` AND ` + vis + `)`
	}
	q := `SELECT ` +
		sub("open", created) + `, ` + sub("closed", created) + `, ` +
		sub("open", assigned) + `, ` + sub("closed", assigned) + `, ` +
		sub("open", reviewRequested) + `, ` + sub("closed", reviewRequested) + `, ` +
		sub("open", mentioned) + `, ` + sub("closed", mentioned) + `, ` +
		sub("open", all) + `, ` + sub("closed", all)
	var co, cc, ao, ac, ro, rc, mo, mc, allOpen, allClosed int
	if err := s.db.QueryRowContext(ctx, q, userID).Scan(&co, &cc, &ao, &ac, &ro, &rc, &mo, &mc, &allOpen, &allClosed); err != nil {
		return nil, fmt.Errorf("pull counts for user: %w", err)
	}
	return map[string]int{
		"created:open": co, "created:closed": cc,
		"assigned:open": ao, "assigned:closed": ac,
		"review_requested:open": ro, "review_requested:closed": rc,
		"mentioned:open": mo, "mentioned:closed": mc,
		"all:open": allOpen, "all:closed": allClosed,
	}, nil
}

func (s *PullStore) ListLinkedToIssue(ctx context.Context, issueID int64, viewer *int64) ([]model.PullRequest, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, pr.repo_id, pr.number, pr.author_id, `+authorName("pr", "u")+` AS author_name,
		        pr.title, pr.body, pr.state, pr.head_branch, pr.base_branch,
		        pr.created_at, pr.updated_at, pr.merged_at, pr.closed_at, pr.is_draft, pr.draft_at,
		        pr.auto_merge_enabled, pr.auto_merge_strategy, pr.head_sha, pr.head_list_id, pr.base_list_id,
		        r.owner_name, r.name
		 FROM pull_requests pr
		 LEFT JOIN users u ON u.id = pr.author_id
		 JOIN pull_issue_links pil ON pil.pull_id = pr.id
		 JOIN repositories r ON r.id = pr.repo_id AND r.deleted_at IS NULL
		 WHERE pil.issue_id = $1 AND `+readableBy("r", "$2")+` AND `+pullVisibleTo("pr", "$2")+`
		 ORDER BY pr.repo_id = (SELECT repo_id FROM issues WHERE id = $1) DESC, r.owner_name, r.name, pr.number DESC`,
		issueID, viewerID(viewer),
	)
	if err != nil {
		return nil, fmt.Errorf("pr linked to issue: %w", err)
	}
	defer rows.Close()
	prs := []model.PullRequest{}
	for rows.Next() {
		pr := model.PullRequest{Lists: &model.PullLists{}}
		var mergedAt, closedAt, draftAt sql.NullTime
		var autoMergeStrategy, headSHA sql.NullString
		if err := rows.Scan(
			&pr.ID, &pr.RepoID, &pr.Number, &pr.AuthorID, &pr.AuthorName, &pr.Title, &pr.Body,
			&pr.State, &pr.HeadBranch, &pr.BaseBranch,
			&pr.CreatedAt, &pr.UpdatedAt, &mergedAt, &closedAt,
			&pr.IsDraft, &draftAt, &pr.AutoMergeEnabled, &autoMergeStrategy, &headSHA, &pr.Lists.Head, &pr.Lists.Base,
			&pr.RepoOwner, &pr.RepoName,
		); err != nil {
			return nil, err
		}
		if mergedAt.Valid {
			pr.MergedAt = &mergedAt.Time
		}
		if closedAt.Valid {
			pr.ClosedAt = &closedAt.Time
		}
		if draftAt.Valid {
			pr.DraftAt = &draftAt.Time
		}
		pr.AutoMergeStrategy = autoMergeStrategy.String
		pr.HeadSHA = headSHA.String
		prs = append(prs, pr)
	}
	return prs, rows.Err()
}

func (s *PullStore) AssignedAtForUser(ctx context.Context, userID int64) (map[int64]time.Time, error) {
	const q = `
		SELECT pa.pull_id, pa.created_at
		FROM pull_assignees pa
		JOIN pull_requests p  ON p.id = pa.pull_id
		JOIN repositories r   ON r.id = p.repo_id
		WHERE pa.user_id = $1 AND p.state = 'open' AND r.deleted_at IS NULL
	`
	rows, err := s.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[int64]time.Time)
	for rows.Next() {
		var id int64
		var t time.Time
		if err := rows.Scan(&id, &t); err != nil {
			return nil, err
		}
		m[id] = t
	}
	return m, rows.Err()
}

// mode is "created" or "assigned"; state is "open" or "closed". For "review_requested" and "mentioned", use ListByIDs.
func (s *PullStore) ListForUser(ctx context.Context, userID int64, mode, state string) ([]PullListItem, error) {
	join, cond := "", ""
	switch mode {
	case "assigned":
		join = `JOIN pull_assignees pa ON pa.pull_id = p.id`
		cond = `pa.user_id = $1`
	default:
		cond = `p.author_id = $1`
	}
	q := `SELECT DISTINCT p.id, p.number, p.title, p.state, p.is_draft, p.author_id, ` + authorName("p", "u") + `,
	             r.owner_name || '/' || r.name AS repo_full_name, p.updated_at, p.created_at, p.head_branch, p.base_branch,
	             ` + crossRepoColumn("p") + `, p.head_list_id IS NOT NULL OR p.base_list_id IS NOT NULL
	      FROM pull_requests p
	      JOIN repositories r ON r.id = p.repo_id
	      LEFT JOIN users u ON u.id = p.author_id
	      ` + join + `
	      WHERE r.deleted_at IS NULL AND p.state = $2 AND ` + cond + `
	        AND ` + readableBy("r", "$1") + ` AND ` + pullVisibleTo("p", "$1") + `
	      ORDER BY p.updated_at DESC LIMIT 100`
	return s.scanPullListItems(ctx, q, userID, state)
}

// Restricted to repos visible to userID — the ID sets can include PRs in private repos the user cannot read.
func (s *PullStore) ListByIDs(ctx context.Context, userID int64, ids []int64, state string) ([]PullListItem, error) {
	if len(ids) == 0 {
		return []PullListItem{}, nil
	}
	placeholders := make([]string, len(ids))
	args := []any{userID, state}
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+3)
		args = append(args, id)
	}
	q := `SELECT DISTINCT p.id, p.number, p.title, p.state, p.is_draft, p.author_id, ` + authorName("p", "u") + `,
	             r.owner_name || '/' || r.name AS repo_full_name, p.updated_at, p.created_at, p.head_branch, p.base_branch,
	             ` + crossRepoColumn("p") + `, p.head_list_id IS NOT NULL OR p.base_list_id IS NOT NULL
	      FROM pull_requests p
	      JOIN repositories r ON r.id = p.repo_id
	      LEFT JOIN users u ON u.id = p.author_id
	      WHERE r.deleted_at IS NULL AND p.state = $2
	        AND p.id IN (` + strings.Join(placeholders, ",") + `)
	        AND ` + readableBy("r", "$1") + ` AND ` + pullVisibleTo("p", "$1") + `
	      ORDER BY p.updated_at DESC LIMIT 100`
	return s.scanPullListItems(ctx, q, args...)
}

func (s *PullStore) scanPullListItems(ctx context.Context, q string, args ...any) ([]PullListItem, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("scan pull list items: %w", err)
	}
	defer rows.Close()
	out := []PullListItem{}
	for rows.Next() {
		var it PullListItem
		if err := rows.Scan(&it.ID, &it.Number, &it.Title, &it.State, &it.IsDraft, &it.AuthorID, &it.AuthorName, &it.RepoFullName, &it.UpdatedAt, &it.CreatedAt, &it.HeadBranch, &it.BaseBranch, &it.CrossRepo, &it.Private); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// moveHead keeps the head that sha replaces: the outer SELECT still reads the row as it was before the UPDATE.
func moveHead(where, sha string) string {
	return `WITH locked AS (` + pullsByID(where) + `),
		moved AS (UPDATE pull_requests pr SET head_sha = ` + sha + ` FROM locked WHERE pr.id = locked.id RETURNING pr.id)
		INSERT INTO pull_earlier_heads (pull_id, sha)
		SELECT pr.id, pr.head_sha FROM pull_requests pr JOIN moved ON moved.id = pr.id
		WHERE pr.head_sha <> '' AND pr.head_sha <> ` + sha + `
		ON CONFLICT DO NOTHING`
}

func (s *PullStore) UpdateHeadSHA(ctx context.Context, pullID int64, sha string) error {
	_, err := s.db.ExecContext(ctx, moveHead(`id = $1`, `$2`), pullID, sha)
	return err
}

// FollowForkHead is UpdateHeadSHA for a pull request from a fork. Auto-merge that is on for the commit from moves on to the
// commit to, when from is set.
func (s *PullStore) FollowForkHead(ctx context.Context, pullID int64, sha, from, to string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("follow fork head: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, moveHead(`id = $1`, `$2`), pullID, sha); err != nil {
		return fmt.Errorf("follow fork head: %w", err)
	}
	if from != "" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE pull_requests SET auto_merge_head_sha = $3 WHERE id = $1 AND auto_merge_enabled AND auto_merge_head_sha = $2`, pullID, from, to); err != nil {
			return fmt.Errorf("follow fork head: %w", err)
		}
	}
	return tx.Commit()
}

// DisarmStrategy turns off an auto-merge with this method, and reports whether it did, so that only one caller tells people.
func (s *PullStore) DisarmStrategy(ctx context.Context, pullID int64, strategy string) (off bool, err error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests
		 SET auto_merge_enabled = FALSE, auto_merge_strategy = NULL, auto_merge_by = NULL, auto_merge_publish_to = NULL,
		     auto_merge_head_sha = '', updated_at = NOW()
		 WHERE id = $1 AND auto_merge_enabled AND COALESCE(auto_merge_strategy, '') = $2`, pullID, strategy)
	if err != nil {
		return false, fmt.Errorf("disarm auto-merge: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// DisarmOutrun turns off an auto-merge that is on for another commit than the head of its fork. It reports whether it did,
// so that only one caller tells people, and who had turned it on.
func (s *PullStore) DisarmOutrun(ctx context.Context, pullID int64) (armer *int64, off bool, err error) {
	err = s.db.QueryRowContext(ctx,
		`WITH armed AS (
		     SELECT id, auto_merge_by FROM pull_requests pr
		     WHERE id = $1 AND auto_merge_enabled AND state <> 'merged' AND auto_merge_head_sha IS DISTINCT FROM head_sha AND `+headIsHere("pr")+` IS NOT TRUE
		     FOR NO KEY UPDATE
		 )
		 UPDATE pull_requests pr
		 SET auto_merge_enabled = FALSE, auto_merge_strategy = NULL, auto_merge_by = NULL, auto_merge_publish_to = NULL,
		     auto_merge_head_sha = '', updated_at = NOW()
		 FROM armed WHERE pr.id = armed.id RETURNING armed.auto_merge_by`, pullID).Scan(&armer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("disarm outrun auto-merge: %w", err)
	}
	return armer, true, nil
}

func (s *PullStore) UpdateHeadSHAByBranch(ctx context.Context, repoID int64, headBranch, sha string) error {
	_, err := s.db.ExecContext(ctx,
		moveHead(`repo_id = $1 AND (head_repo_id = repo_id OR (head_repo_id IS NULL AND head_repo_label = '')) AND head_branch = $2 AND state = 'open'`, `$3`),
		repoID, headBranch, sha,
	)
	return err
}

func (s *PullStore) GetManyByIDs(ctx context.Context, ids []int64) ([]model.PullRequest, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = fmt.Sprintf("$%d", i+1)
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.id, pr.repo_id, pr.number, pr.author_id, `+authorName("pr", "u")+` AS author_name,
		        pr.title, pr.body, pr.state, pr.head_branch, pr.base_branch,
		        pr.created_at, pr.updated_at, pr.merged_at, pr.closed_at, pr.is_draft, pr.draft_at,
		        pr.auto_merge_enabled, pr.auto_merge_strategy, pr.head_sha, pr.head_list_id, pr.base_list_id
		 FROM pull_requests pr
		 LEFT JOIN users u ON u.id = pr.author_id
		 WHERE pr.id IN (`+strings.Join(placeholders, ",")+`)`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("pr get many by ids: %w", err)
	}
	defer rows.Close()
	return scanPullRows(rows)
}

func (s *PullStore) ListOpenFromHead(ctx context.Context, headRepoID int64, branch string) ([]model.PullRequest, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.id, p.repo_id, p.number, p.author_id, r.owner_name, r.name
		 FROM pull_requests p JOIN repositories r ON r.id = p.repo_id
		 WHERE p.head_repo_id = $1 AND p.repo_id <> $1 AND p.head_branch = $2 AND p.state = 'open'`,
		headRepoID, branch,
	)
	if err != nil {
		return nil, fmt.Errorf("list open pulls from head: %w", err)
	}
	defer rows.Close()
	var prs []model.PullRequest
	for rows.Next() {
		pr := model.PullRequest{HeadBranch: branch, HeadRepoID: &headRepoID, CrossRepo: true}
		if err := rows.Scan(&pr.ID, &pr.RepoID, &pr.Number, &pr.AuthorID, &pr.RepoOwner, &pr.RepoName); err != nil {
			return nil, fmt.Errorf("scan pull from head: %w", err)
		}
		prs = append(prs, pr)
	}
	return prs, rows.Err()
}

func (s *PullStore) ListOpenFromForks(ctx context.Context, repoID int64) ([]model.PullRequest, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.id, p.repo_id, p.number, p.author_id, p.head_repo_id, p.head_branch, p.head_sha, r.owner_name, r.name
		 FROM pull_requests p JOIN repositories r ON r.id = p.repo_id
		 WHERE p.repo_id = $1 AND p.head_repo_id <> $1 AND p.state = 'open' AND NOT `+bansAny("p.repo_id", "= p.author_id")+` ORDER BY p.id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("list open pulls from forks: %w", err)
	}
	defer rows.Close()
	var prs []model.PullRequest
	for rows.Next() {
		pr := model.PullRequest{CrossRepo: true}
		var sha sql.NullString
		if err := rows.Scan(&pr.ID, &pr.RepoID, &pr.Number, &pr.AuthorID, &pr.HeadRepoID, &pr.HeadBranch, &sha, &pr.RepoOwner, &pr.RepoName); err != nil {
			return nil, fmt.Errorf("scan pull from fork: %w", err)
		}
		pr.HeadSHA = sha.String
		prs = append(prs, pr)
	}
	return prs, rows.Err()
}

// RepoID, RepoOwner and RepoName are the repository it merges into.
type HeadPull struct {
	RepoID              int64
	RepoOwner, RepoName string
	Number              int
	Title               string
}

func (s *PullStore) ListOpenByHeadBranches(ctx context.Context, repoID int64, branches []string, viewer *int64) (map[string][]HeadPull, error) {
	out := map[string][]HeadPull{}
	if len(branches) == 0 {
		return out, nil
	}
	in, params := textPlaceholders(3, branches)
	args := append([]any{repoID, viewerID(viewer)}, params...)
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.head_branch, p.repo_id, r.owner_name, r.name, p.number, p.title
		 FROM pull_requests p JOIN repositories r ON r.id = p.repo_id
		 WHERE p.state = 'open' AND p.head_branch IN (`+in+`)
		   AND (p.head_repo_id = $1 OR (p.repo_id = $1 AND p.head_repo_id IS NULL AND p.head_repo_label = ''))
		   AND `+pullVisibleTo("p", "$2")+`
		 ORDER BY p.repo_id <> $1, r.owner_name, r.name, p.number`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("list open pulls by head branch: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var branch string
		var p HeadPull
		if err := rows.Scan(&branch, &p.RepoID, &p.RepoOwner, &p.RepoName, &p.Number, &p.Title); err != nil {
			return nil, fmt.Errorf("scan head pull: %w", err)
		}
		out[branch] = append(out[branch], p)
	}
	return out, rows.Err()
}

// An empty branch closes for every branch. The reason goes on each timeline as the ghost user: nobody on the base
// acted.
func (s *PullStore) CloseFromHead(ctx context.Context, headRepoID int64, branch, reason string, actorID int64, keep []int64) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`WITH locked AS (`+pullsByID(`head_repo_id = $1 AND repo_id <> $1 AND state = 'open' AND ($2 = '' OR head_branch = $2)
		       AND NOT `+bansAny("pull_requests.repo_id", "IN (pull_requests.author_id, $4)")+`
		       AND pull_requests.id <> ALL($5)`)+`
		 ), closed AS (
		     UPDATE pull_requests pr SET state = 'closed', closed_at = NOW(), updated_at = NOW(), maintainer_edits_by = NULL
		     FROM locked WHERE pr.id = locked.id RETURNING pr.id
		 )
		 INSERT INTO pull_events (pull_id, actor_id, actor_name, event_type, detail)
		 SELECT id, ghost_user_id(), 'Cloudzilla', 'closed', $3 FROM closed`,
		headRepoID, branch, reason, actorID, keep,
	)
	if err != nil {
		return 0, fmt.Errorf("close pulls from head: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
