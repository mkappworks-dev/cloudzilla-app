package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrRepoNameInUse = errors.New("repository name already in use")

var ErrRepoChanged = errors.New("repository changed while the request ran; reload and try again")

func repoWriteErr(op string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrRepoNameInUse
	}
	return fmt.Errorf("%s: %w", op, err)
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// Zero matches no user.
type zeroIfNull struct{ dst *int64 }

func (z zeroIfNull) Scan(src any) error {
	var n sql.NullInt64
	if err := n.Scan(src); err != nil {
		return err
	}
	*z.dst = n.Int64
	return nil
}

// Must match RepoService.IsOwner outside admin mode.
func ownedBy(r, u string) string {
	return `(` + r + `.owner_id = ` + u +
		` OR EXISTS (SELECT 1 FROM org_members om WHERE om.org_id = ` + r + `.org_id AND om.user_id = ` + u + ` AND om.role = 'owner'))`
}

// Must match RepoService.CanRead outside admin mode.
func readableBy(r, u string) string {
	return `(NOT ` + r + `.private OR ` + ownedBy(r, u) +
		` OR EXISTS (SELECT 1 FROM permissions perm WHERE perm.repo_id = ` + r + `.id AND perm.user_id = ` + u + `)` +
		` OR ` + teamGrants(r, u, "") + `)`
}

func teamGrants(r, u, roles string) string {
	q := `EXISTS (SELECT 1 FROM team_repos tr JOIN team_members tm ON tm.team_id = tr.team_id` +
		` WHERE tr.repo_id = ` + r + `.id AND tm.user_id = ` + u
	if roles != "" {
		q += ` AND tr.role IN (` + roles + `) AND ` + notBanned(r+`.id`, u)
	}
	return q + `)`
}

func notBanned(repoID, u string) string {
	return `NOT EXISTS (SELECT 1 FROM repo_bans ban WHERE ban.repo_id = ` + repoID + ` AND ban.user_id = ` + u + `)`
}

func bansAny(repoID, users string) string {
	return `EXISTS (SELECT 1 FROM repo_bans ban JOIN repositories banr ON banr.id = ban.repo_id
	   WHERE ban.repo_id = ` + repoID + ` AND ban.user_id ` + users + ` AND ` + ownedBy("banr", "ban.user_id") + ` IS NOT TRUE)`
}

// No user, owner or permission row holds 0, so readableBy and issueVisibleTo need no anonymous form.
func viewerID(u *int64) int64 {
	if u == nil {
		return 0
	}
	return *u
}

type RepoStore struct {
	db txConn
}

func NewRepoStore(database *sql.DB) *RepoStore {
	return &RepoStore{db: txConn{database}}
}

func (s *RepoStore) Create(ctx context.Context, r *model.Repository) error {
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO repositories (owner_id, created_by, name, description, private, default_branch)
		 VALUES ($1, $1, $2, $3, $4, $5)
		 RETURNING id, created_at, updated_at`,
		r.OwnerID, r.Name, r.Description, r.Private, r.DefaultBranch,
	).Scan(&r.ID, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return fmt.Errorf("repo create: %w", err)
	}
	return nil
}

func (s *RepoStore) CreateWithOwnerName(ctx context.Context, r *model.Repository) error {
	return insertRepo(ctx, s.db, r, 0)
}

// Long enough for the largest fork; after a crash it is how long the owner can't be renamed.
const repoFillLease = time.Hour

// CreateToFill is for a caller that writes the directory next and then calls EndFill.
func (s *RepoStore) CreateToFill(ctx context.Context, r *model.Repository) error {
	return insertRepo(ctx, s.db, r, repoFillLease)
}

func (s *RepoStore) EndFill(ctx context.Context, repoID int64) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE repositories SET filling_until = NULL WHERE id = $1`, repoID); err != nil {
		return fmt.Errorf("end repo fill: %w", err)
	}
	return nil
}

// The repository's owner by the name it is stored under. Locking the row makes an insert wait for a rename in progress
// and then find no owner, rather than store the old name.
const namedOwnerCTE = `named_owner AS MATERIALIZED (SELECT 1 FROM users WHERE id = $1 AND username = $2 FOR KEY SHARE)`

const namedOwnerCond = `($1::bigint IS NULL OR EXISTS (SELECT 1 FROM named_owner))`

func requireNamedOwner(ctx context.Context, tx *sql.Tx, userID int64, username string) error {
	var one int
	err := tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = $1 AND username = $2 FOR KEY SHARE`, userID, username).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserRenamed
	}
	if err != nil {
		return fmt.Errorf("lock repo owner: %w", err)
	}
	return nil
}

func insertRepo(ctx context.Context, db queryRower, r *model.Repository, fill time.Duration) error {
	now := time.Now().UTC()
	err := db.QueryRowContext(ctx,
		`WITH dropped AS (
		   DELETE FROM repo_aliases WHERE lower(owner_name) = lower($2) AND lower(name) = lower($5)
		 ), `+namedOwnerCTE+`
		 INSERT INTO repositories (owner_id, owner_name, org_id, created_by, name, description, private, default_branch, created_at, updated_at, number_floor, filling_until)
		 SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9::timestamptz, $10::timestamptz, $11, NOW() + make_interval(secs => NULLIF($12::float8, 0)) WHERE `+namedOwnerCond+`
		 RETURNING id, allow_issues, allow_discussions, allow_projects, allow_wiki, allow_code_navigation`,
		nullID(r.OwnerID), r.OwnerName, nullID(r.OrgID), nullID(r.CreatedBy), r.Name, r.Description, r.Private, r.DefaultBranch, now, now, r.NumberFloor, fill.Seconds(),
	).Scan(&r.ID, &r.AllowIssues, &r.AllowDiscussions, &r.AllowProjects, &r.AllowWiki, &r.AllowCodeNavigation)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserRenamed
	}
	if err != nil {
		return repoWriteErr("repo create with owner name", err)
	}
	r.CreatedAt = now
	r.UpdatedAt = now
	return nil
}

func (s *RepoStore) GetByOwnerName(ctx context.Context, ownerName, name string) (*model.Repository, error) {
	r := &model.Repository{}
	var orgID, forkOfID sql.NullInt64
	var archivedAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, website, license, private, default_branch, created_at, updated_at,
		        is_fork, fork_of_id, fork_count, is_archived, archived_at, is_template,
		        allow_issues, allow_discussions, allow_projects, allow_wiki, allow_code_navigation, created_by,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories WHERE owner_name = $1 AND name = $2 AND deleted_at IS NULL`,
		ownerName, name,
	).Scan(&r.ID, zeroIfNull{&r.OwnerID}, &r.OwnerName, &orgID, &r.Name, &r.Description, &r.Website, &r.License, &r.Private, &r.DefaultBranch, &r.CreatedAt, &r.UpdatedAt,
		&r.IsFork, &forkOfID, &r.ForkCount, &r.IsArchived, &archivedAt, &r.IsTemplate,
		&r.AllowIssues, &r.AllowDiscussions, &r.AllowProjects, &r.AllowWiki, &r.AllowCodeNavigation, zeroIfNull{&r.CreatedBy}, &r.IsMirror)
	if err != nil {
		return nil, fmt.Errorf("repo get by owner name: %w", err)
	}
	if orgID.Valid {
		r.OrgID = orgID.Int64
	}
	if forkOfID.Valid {
		r.ForkOfID = &forkOfID.Int64
	}
	if archivedAt.Valid {
		r.ArchivedAt = &archivedAt.Time
	}
	return r, nil
}

// Counts soft-deleted rows too, and ignores the case of both names as a case-insensitive filesystem would.
func (s *RepoStore) NameHeld(ctx context.Context, ownerName, name string) (bool, error) {
	var held bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM repositories WHERE lower(owner_name) = lower($1) AND lower(name) = lower($2))`,
		ownerName, name,
	).Scan(&held)
	if err != nil {
		return false, fmt.Errorf("repo name held: %w", err)
	}
	return held, nil
}

func (s *RepoStore) GetByOwnerNameList(ctx context.Context, ownerName string) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch, created_at, updated_at,
		        is_fork, fork_of_id, fork_count, is_archived, archived_at, is_template, primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories WHERE owner_name = $1 AND deleted_at IS NULL ORDER BY created_at DESC`,
		ownerName,
	)
	if err != nil {
		return nil, fmt.Errorf("repo list by owner name: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

func (s *RepoStore) ListByOwnerReadableBy(ctx context.Context, ownerName string, viewer int64) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.owner_id, r.owner_name, r.org_id, r.name, r.description, r.private, r.default_branch, r.created_at, r.updated_at,
		        r.is_fork, r.fork_of_id, r.fork_count, r.is_archived, r.archived_at, r.is_template, r.primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = r.id)
		 FROM repositories r WHERE r.owner_name = $1 AND r.deleted_at IS NULL AND `+readableBy("r", "$2")+`
		 ORDER BY r.created_at DESC`,
		ownerName, viewer,
	)
	if err != nil {
		return nil, fmt.Errorf("repo list by owner readable: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

// unfiltered skips the read check, for a superadmin in admin mode.
func (s *RepoStore) ListNamesByOwnerReadableBy(ctx context.Context, ownerName string, viewer int64, unfiltered bool, limit int) ([]string, int, error) {
	filter, args := " AND "+readableBy("r", "$3"), []any{ownerName, limit, viewer}
	if unfiltered {
		filter, args = "", args[:2]
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.name, COUNT(*) OVER () FROM repositories r
		 WHERE r.owner_name = $1 AND r.deleted_at IS NULL`+filter+`
		 ORDER BY r.created_at DESC LIMIT $2`,
		args...,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("repo names by owner readable: %w", err)
	}
	defer rows.Close()
	var names []string
	total := 0
	for rows.Next() {
		var n string
		if err := rows.Scan(&n, &total); err != nil {
			return nil, 0, err
		}
		names = append(names, n)
	}
	return names, total, rows.Err()
}

func (s *RepoStore) ListPublic(ctx context.Context) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch, created_at, updated_at,
		        is_fork, fork_of_id, fork_count, is_archived, archived_at, is_template, primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories WHERE NOT private AND deleted_at IS NULL ORDER BY created_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("repo list public: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

func (s *RepoStore) ListReadableBy(ctx context.Context, userID int64) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.owner_id, r.owner_name, r.org_id, r.name, r.description, r.private, r.default_branch, r.created_at, r.updated_at,
		        r.is_fork, r.fork_of_id, r.fork_count, r.is_archived, r.archived_at, r.is_template, r.primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = r.id)
		 FROM repositories r WHERE r.deleted_at IS NULL AND `+readableBy("r", "$1")+` ORDER BY r.created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("repo list readable: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

func (s *RepoStore) ListAll(ctx context.Context) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch, created_at, updated_at,
		        is_fork, fork_of_id, fork_count, is_archived, archived_at, is_template, primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories WHERE deleted_at IS NULL ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("repo list all: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

func (s *RepoStore) GetByOwnerAndName(ctx context.Context, ownerName, name string) (*model.Repository, error) {
	return s.GetByOwnerName(ctx, ownerName, name)
}

func (s *RepoStore) GetByOwnerID(ctx context.Context, ownerID int64) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch, created_at, updated_at,
		        is_fork, fork_of_id, fork_count, is_archived, archived_at, is_template, primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories WHERE owner_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC`,
		ownerID,
	)
	if err != nil {
		return nil, fmt.Errorf("repo list by owner: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

// Includes soft-deleted repos, which deleting the owner cascades away too. Only the fields that locate a repo on disk
// are set.
func (s *RepoStore) ListAllByOwnerID(ctx context.Context, ownerID int64) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_name, name, deleted_at FROM repositories WHERE owner_id = $1`,
		ownerID,
	)
	if err != nil {
		return nil, fmt.Errorf("repo list all by owner: %w", err)
	}
	defer rows.Close()
	var repos []model.Repository
	for rows.Next() {
		r := model.Repository{OwnerID: ownerID}
		var deletedAt sql.NullTime
		if err := rows.Scan(&r.ID, &r.OwnerName, &r.Name, &deletedAt); err != nil {
			return nil, err
		}
		if deletedAt.Valid {
			r.DeletedAt = &deletedAt.Time
		}
		repos = append(repos, r)
	}
	return repos, rows.Err()
}

func (s *RepoStore) GetByOrgID(ctx context.Context, orgID int64) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch, created_at, updated_at,
		        is_fork, fork_of_id, fork_count, is_archived, archived_at, is_template, primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories WHERE org_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC`,
		orgID,
	)
	if err != nil {
		return nil, fmt.Errorf("repo list by org: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

func (s *RepoStore) GetPermission(ctx context.Context, repoID, userID int64) (string, error) {
	var role string
	err := s.db.QueryRowContext(ctx,
		`SELECT role FROM permissions WHERE repo_id = $1 AND user_id = $2`,
		repoID, userID,
	).Scan(&role)
	if err != nil {
		return "", fmt.Errorf("get permission: %w", err)
	}
	return role, nil
}

func (s *RepoStore) EffectiveRole(ctx context.Context, repoID, userID int64) (string, error) {
	return s.role(ctx, `CASE WHEN `+notBanned("$1", "$2")+` THEN role ELSE 'reader' END`, repoID, userID)
}

func (s *RepoStore) RoleBeforeBan(ctx context.Context, repoID, userID int64) (string, error) {
	return s.role(ctx, `role`, repoID, userID)
}

func (s *RepoStore) role(ctx context.Context, column string, repoID, userID int64) (string, error) {
	var role sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT `+column+` FROM (
		   SELECT role FROM permissions WHERE repo_id = $1 AND user_id = $2
		   UNION ALL
		   SELECT tr.role FROM team_repos tr JOIN team_members tm ON tm.team_id = tr.team_id
		    WHERE tr.repo_id = $1 AND tm.user_id = $2
		 ) roles
		 ORDER BY CASE role WHEN 'admin' THEN 3 WHEN 'writer' THEN 2 ELSE 1 END DESC LIMIT 1`,
		repoID, userID,
	).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("effective role: %w", err)
	}
	return role.String, nil
}

// Every user for whom RepoService.CanManage is true outside admin mode.
func (s *RepoStore) ListManagerIDs(ctx context.Context, repo *model.Repository) ([]int64, error) {
	owners := `SELECT owner_id FROM repositories WHERE id = $1 AND org_id IS NULL AND owner_id IS NOT NULL`
	if repo.OrgID != 0 {
		owners = `SELECT om.user_id FROM org_members om JOIN repositories r ON r.org_id = om.org_id WHERE r.id = $1 AND om.role = 'owner'`
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT user_id FROM (
		   `+owners+`
		   UNION ALL
		   SELECT p.user_id FROM permissions p WHERE p.repo_id = $1 AND p.role = 'admin' AND `+notBanned("$1", "p.user_id")+`
		   UNION ALL
		   SELECT tm.user_id FROM team_repos tr JOIN team_members tm ON tm.team_id = tr.team_id
		    WHERE tr.repo_id = $1 AND tr.role = 'admin' AND `+notBanned("$1", "tm.user_id")+`
		 ) m(user_id) ORDER BY user_id`, repo.ID)
	if err != nil {
		return nil, fmt.Errorf("repo list managers: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *RepoStore) SetDefaultBranch(ctx context.Context, repoID int64, branch string) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET default_branch = $1, updated_at = $2 WHERE id = $3`, branch, time.Now().UTC(), repoID); err != nil {
		return fmt.Errorf("repo set default branch: %w", err)
	}
	return nil
}

func (s *RepoStore) UpdateGeneral(ctx context.Context, repoID int64, description, website, defaultBranch string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET description = $1, website = $2, default_branch = $3, updated_at = $4 WHERE id = $5`,
		description, website, defaultBranch, time.Now().UTC(), repoID,
	)
	if err != nil {
		return fmt.Errorf("update repo general settings: %w", err)
	}
	return nil
}

func (s *RepoStore) UpdateFeatureToggles(ctx context.Context, repoID int64, f model.FeatureSettings) error {
	return updateFeatureToggles(ctx, s.db, repoID, f)
}

func updateFeatureToggles(ctx context.Context, q querier, repoID int64, f model.FeatureSettings) error {
	_, err := q.ExecContext(ctx,
		`UPDATE repositories SET allow_issues = $1, allow_discussions = $2, allow_projects = $3, allow_wiki = $4, allow_code_navigation = $5, updated_at = $6 WHERE id = $7`,
		f.Issues, f.Discussions, f.Projects, f.Wiki, f.CodeNavigation, time.Now().UTC(), repoID,
	)
	if err != nil {
		return fmt.Errorf("update repo feature toggles: %w", err)
	}
	return nil
}

func (s *RepoStore) SetCodeNavigation(ctx context.Context, repoID int64, on bool) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE repositories SET allow_code_navigation = $1, updated_at = $2 WHERE id = $3`, on, time.Now().UTC(), repoID); err != nil {
		return fmt.Errorf("set repo code navigation: %w", err)
	}
	return nil
}

func (s *RepoStore) GetPullSettings(ctx context.Context, repoID int64) (model.PullSettings, error) {
	return getPullSettings(ctx, s.db, repoID)
}

func getPullSettings(ctx context.Context, q querier, repoID int64) (model.PullSettings, error) {
	var p model.PullSettings
	err := q.QueryRowContext(ctx,
		`SELECT allow_fast_forward, allow_merge_commit, allow_squash_merge, allow_rebase_merge, delete_branch_on_merge
		 FROM repositories WHERE id = $1`, repoID,
	).Scan(&p.AllowFastForward, &p.AllowMergeCommit, &p.AllowSquashMerge, &p.AllowRebaseMerge, &p.DeleteBranchOnMerge)
	if err != nil {
		return p, fmt.Errorf("get pull settings: %w", err)
	}
	return p, nil
}

func (s *RepoStore) UpdatePullSettings(ctx context.Context, repoID int64, p model.PullSettings) error {
	return updatePullSettings(ctx, s.db, repoID, p)
}

func updatePullSettings(ctx context.Context, q querier, repoID int64, p model.PullSettings) error {
	_, err := q.ExecContext(ctx,
		`UPDATE repositories SET allow_fast_forward = $1, allow_merge_commit = $2, allow_squash_merge = $3,
		        allow_rebase_merge = $4, delete_branch_on_merge = $5, updated_at = $6 WHERE id = $7`,
		p.AllowFastForward, p.AllowMergeCommit, p.AllowSquashMerge, p.AllowRebaseMerge, p.DeleteBranchOnMerge,
		time.Now().UTC(), repoID,
	)
	if err != nil {
		return fmt.Errorf("update pull settings: %w", err)
	}
	return nil
}

func (s *RepoStore) UpdateVisibility(ctx context.Context, repoID int64, private bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET private = $1, updated_at = NOW() WHERE id = $2`,
		private, repoID,
	)
	if err != nil {
		return fmt.Errorf("update repo visibility: %w", err)
	}
	return nil
}

// moveDirs runs once the rows are locked, so a rename of either owner comes wholly before or after it. The caller puts the
// directories back when the whole call fails.
type moveDirs = func() error

// Also ends any pending transfer of the repo: one offered from the old namespace must not move it out of the new one.
func (s *RepoStore) UpdateOwner(ctx context.Context, repoID int64, oldOwnerName, repoName string, newOwnerID, newOrgID int64, newOwnerName string, move moveDirs) error {
	return retryDeadlockUntilMoved(move, func(move moveDirs) error {
		return s.updateOwner(ctx, repoID, oldOwnerName, repoName, newOwnerID, newOrgID, newOwnerName, move)
	})
}

func (s *RepoStore) updateOwner(ctx context.Context, repoID int64, oldOwnerName, repoName string, newOwnerID, newOrgID int64, newOwnerName string, move moveDirs) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("update repo owner: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if newOwnerID != 0 {
		if err := requireNamedOwner(ctx, tx, newOwnerID, newOwnerName); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE repositories SET owner_id = $1, org_id = $2, owner_name = $3, share_ci_sources = false, updated_at = $4
		 WHERE id = $5 AND owner_name = $6 AND name = $7 AND deleted_at IS NULL`,
		nullID(newOwnerID), nullID(newOrgID), newOwnerName, time.Now().UTC(), repoID, oldOwnerName, repoName,
	)
	if err != nil {
		return repoWriteErr("update repo owner", err)
	}
	if err := requireRow(res, "update repo owner"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM repo_transfers WHERE repo_id = $1`, repoID); err != nil {
		return fmt.Errorf("end pending repo transfer: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM team_repos WHERE repo_id = $1`, repoID); err != nil {
		return fmt.Errorf("drop team grants: %w", err)
	}
	if err := contributionsAfterTransfer(ctx, tx, repoID); err != nil {
		return err
	}
	if err := maintainerEditsAfterTransfer(ctx, tx, repoID); err != nil {
		return err
	}
	if err := repathRepo(ctx, tx, repoID, oldOwnerName, repoName, newOwnerName, repoName); err != nil {
		return err
	}
	if err := move(); err != nil {
		return err
	}
	return tx.Commit()
}

// A rename always beats an alias, so a stale alias at the new path goes.
func (s *RepoStore) Rename(ctx context.Context, repoID int64, ownerName, oldName, newName string, move moveDirs) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("rename repo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`UPDATE repositories SET name = $1, updated_at = $2
		 WHERE id = $3 AND owner_name = $4 AND name = $5 AND deleted_at IS NULL`,
		newName, time.Now().UTC(), repoID, ownerName, oldName,
	)
	if err != nil {
		return repoWriteErr("rename repo", err)
	}
	if err := requireRow(res, "rename repo"); err != nil {
		return err
	}
	if err := repathRepo(ctx, tx, repoID, ownerName, oldName, ownerName, newName); err != nil {
		return err
	}
	if err := move(); err != nil {
		return err
	}
	return tx.Commit()
}

// Must run in the transaction that updates the repositories row.
func repathRepo(ctx context.Context, x dbExec, repoID int64, oldOwner, oldName, newOwner, newName string) error {
	if err := DropRepoAlias(ctx, x, newOwner, newName); err != nil {
		return err
	}
	if !strings.EqualFold(oldOwner, newOwner) || !strings.EqualFold(oldName, newName) {
		if err := AddRepoAlias(ctx, x, repoID, oldOwner, oldName); err != nil {
			return err
		}
	}
	if err := renameEventText(ctx, x, repoID, newOwner, newName); err != nil {
		return err
	}
	return renameNotificationText(ctx, x, repoID, oldOwner, oldName, newOwner, newName)
}

func requireRow(res sql.Result, op string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s rows affected: %w", op, err)
	}
	if n == 0 {
		return ErrRepoChanged
	}
	return nil
}

func (s *RepoStore) AddPermission(ctx context.Context, repoID, userID int64, role string) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO permissions (repo_id, user_id, role, created_at)
		 VALUES ($1, $2, $3, NOW())
		 ON CONFLICT(repo_id, user_id) DO UPDATE SET role = excluded.role`,
		repoID, userID, role,
	)
	if err != nil {
		return fmt.Errorf("add permission: %w", err)
	}
	return nil
}

func (s *RepoStore) UpdatePermission(ctx context.Context, repoID, userID int64, role string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE permissions SET role = $1 WHERE repo_id = $2 AND user_id = $3`,
		role, repoID, userID,
	)
	if err != nil {
		return fmt.Errorf("update permission: %w", err)
	}
	return nil
}

func (s *RepoStore) RemovePermission(ctx context.Context, repoID, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM permissions WHERE repo_id = $1 AND user_id = $2`,
		repoID, userID,
	)
	if err != nil {
		return fmt.Errorf("remove permission: %w", err)
	}
	return nil
}

func (s *RepoStore) ListPermissionsWithUsername(ctx context.Context, repoID int64) ([]model.Permission, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT p.id, p.repo_id, p.user_id, p.role, u.username, p.created_at
		 FROM permissions p
		 JOIN users u ON p.user_id = u.id
		 WHERE p.repo_id = $1
		 ORDER BY p.created_at ASC`,
		repoID,
	)
	if err != nil {
		return nil, fmt.Errorf("list permissions: %w", err)
	}
	defer rows.Close()
	var perms []model.Permission
	for rows.Next() {
		var p model.Permission
		if err := rows.Scan(&p.ID, &p.RepoID, &p.UserID, &p.Role, &p.Username, &p.CreatedAt); err != nil {
			return nil, err
		}
		perms = append(perms, p)
	}
	return perms, rows.Err()
}

func (s *RepoStore) ListPermissionsByUser(ctx context.Context, userID int64) ([]model.Permission, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT ON (repo_id) repo_id, user_id, CASE WHEN `+notBanned("roles.repo_id", "$1")+` THEN role ELSE 'reader' END FROM (
		   SELECT repo_id, user_id, role FROM permissions WHERE user_id = $1
		   UNION ALL
		   SELECT tr.repo_id, tm.user_id, tr.role FROM team_repos tr JOIN team_members tm ON tm.team_id = tr.team_id
		    WHERE tm.user_id = $1
		 ) roles
		 ORDER BY repo_id, CASE role WHEN 'admin' THEN 3 WHEN 'writer' THEN 2 ELSE 1 END DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list permissions by user: %w", err)
	}
	defer rows.Close()
	var perms []model.Permission
	for rows.Next() {
		var p model.Permission
		if err := rows.Scan(&p.RepoID, &p.UserID, &p.Role); err != nil {
			return nil, err
		}
		perms = append(perms, p)
	}
	return perms, rows.Err()
}

// Fork needs EndFill, as CreateToFill does.
func (s *RepoStore) Fork(ctx context.Context, r *model.Repository) error {
	now := time.Now().UTC()
	err := s.db.QueryRowContext(ctx,
		`WITH dropped AS (
		   DELETE FROM repo_aliases WHERE lower(owner_name) = lower($2) AND lower(name) = lower($5)
		 ), `+namedOwnerCTE+`
		 INSERT INTO repositories (owner_id, owner_name, org_id, created_by, name, description, private, default_branch, is_fork, fork_of_id, created_at, updated_at, filling_until)
		 SELECT $1, $2, $3, $4, $5, $6, $7, $8, TRUE, $9, $10::timestamptz, $11::timestamptz, NOW() + make_interval(secs => $12) WHERE `+namedOwnerCond+` RETURNING id`,
		nullID(r.OwnerID), r.OwnerName, nullID(r.OrgID), nullID(r.CreatedBy), r.Name, r.Description, r.Private, r.DefaultBranch, r.ForkOfID, now, now, repoFillLease.Seconds(),
	).Scan(&r.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserRenamed
	}
	if err != nil {
		return repoWriteErr("repo fork", err)
	}
	r.IsFork = true
	r.CreatedAt = now
	r.UpdatedAt = now
	return nil
}

func (s *RepoStore) IncrementForkCount(ctx context.Context, repoID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET fork_count = fork_count + 1 WHERE id = $1`,
		repoID,
	)
	if err != nil {
		return fmt.Errorf("increment fork count: %w", err)
	}
	return nil
}

func (s *RepoStore) ListForks(ctx context.Context, repoID int64) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch, created_at, updated_at,
		        is_fork, fork_of_id, fork_count, is_archived, archived_at, is_template, primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories WHERE fork_of_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC`,
		repoID,
	)
	if err != nil {
		return nil, fmt.Errorf("list forks: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

func (s *RepoStore) ListForksOwnedBy(ctx context.Context, repoID, userID int64) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch, created_at, updated_at,
		        is_fork, fork_of_id, fork_count, is_archived, archived_at, is_template, primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories WHERE fork_of_id = $1 AND deleted_at IS NULL AND `+ownedBy("repositories", "$2")+`
		 ORDER BY owner_name, name`,
		repoID, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list forks owned by: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

func (s *RepoStore) GetByID(ctx context.Context, id int64) (*model.Repository, error) {
	r := &model.Repository{}
	var orgID, forkOfID sql.NullInt64
	var archivedAt sql.NullTime
	var primaryLang sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, website, license, private, default_branch, created_at, updated_at,
		        is_fork, fork_of_id, fork_count, is_archived, archived_at, is_template,
		        allow_issues, allow_discussions, allow_projects, allow_wiki, allow_code_navigation, primary_language, created_by,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories WHERE id = $1 AND deleted_at IS NULL`,
		id,
	).Scan(&r.ID, zeroIfNull{&r.OwnerID}, &r.OwnerName, &orgID, &r.Name, &r.Description, &r.Website, &r.License, &r.Private, &r.DefaultBranch, &r.CreatedAt, &r.UpdatedAt,
		&r.IsFork, &forkOfID, &r.ForkCount, &r.IsArchived, &archivedAt, &r.IsTemplate,
		&r.AllowIssues, &r.AllowDiscussions, &r.AllowProjects, &r.AllowWiki, &r.AllowCodeNavigation, &primaryLang, zeroIfNull{&r.CreatedBy}, &r.IsMirror)
	if err != nil {
		return nil, fmt.Errorf("repo get by id: %w", err)
	}
	if orgID.Valid {
		r.OrgID = orgID.Int64
	}
	if forkOfID.Valid {
		r.ForkOfID = &forkOfID.Int64
	}
	if archivedAt.Valid {
		r.ArchivedAt = &archivedAt.Time
	}
	if primaryLang.Valid {
		r.PrimaryLanguage = &primaryLang.String
	}
	return r, nil
}

func (s *RepoStore) SetArchived(ctx context.Context, repoID int64, archived bool) error {
	var archivedAt interface{}
	if archived {
		archivedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET is_archived = $1, archived_at = $2, updated_at = $3 WHERE id = $4`,
		archived, archivedAt, time.Now().UTC(), repoID,
	)
	if err != nil {
		return fmt.Errorf("set archived: %w", err)
	}
	return nil
}

func (s *RepoStore) SetTemplate(ctx context.Context, repoID int64, isTemplate bool) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET is_template = $1, updated_at = $2 WHERE id = $3`,
		isTemplate, time.Now().UTC(), repoID,
	)
	if err != nil {
		return fmt.Errorf("set template: %w", err)
	}
	return nil
}

func (s *RepoStore) UpdatePrimaryLanguage(ctx context.Context, repoID int64, lang string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET primary_language = $2, updated_at = $3 WHERE id = $1`,
		repoID, lang, time.Now().UTC(),
	)
	if err != nil {
		return fmt.Errorf("update repo primary language: %w", err)
	}
	return nil
}

// Writes only a NULL column, so a value computed from an older tree can't clobber one a push wrote meanwhile, including
// a push's "" for "no code". It leaves updated_at alone so a page view can't reorder recently-updated lists.
func (s *RepoStore) FillPrimaryLanguage(ctx context.Context, repoID int64, lang string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET primary_language = $2
		 WHERE id = $1 AND primary_language IS NULL`,
		repoID, lang,
	)
	if err != nil {
		return fmt.Errorf("fill repo primary language: %w", err)
	}
	return nil
}

func (s *RepoStore) UpdateMeta(ctx context.Context, repoID int64, description, website, license string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET description = $1, website = $2, license = $3, updated_at = $4 WHERE id = $5`,
		description, website, license, time.Now().UTC(), repoID,
	)
	if err != nil {
		return fmt.Errorf("update repo meta: %w", err)
	}
	return nil
}

func (s *RepoStore) ListTemplates(ctx context.Context) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch,
		        created_at, updated_at, is_fork, fork_of_id, fork_count,
		        is_archived, archived_at, is_template, primary_language,
		        EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = repositories.id)
		 FROM repositories
		 WHERE is_template = TRUE AND private = FALSE AND is_archived = FALSE AND deleted_at IS NULL
		 ORDER BY name ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list templates: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

func (s *RepoStore) DeleteByID(ctx context.Context, id int64) error {
	return retryDeadlock(func() error {
		_, err := s.db.ExecContext(ctx, `DELETE FROM repositories WHERE id = $1`, id)
		return err
	})
}

func (s *RepoStore) Delete(ctx context.Context, repoID int64, ownerName string, deletedByID int64, deletedAt time.Time, move moveDirs) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("soft delete repo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM users WHERE id = $1 FOR KEY SHARE`, deletedByID); err != nil {
		return fmt.Errorf("soft delete repo: %w", err)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE repositories SET deleted_at = $3, deleted_by = $2, updated_at = NOW()
		 WHERE id = $1 AND owner_name = $4 AND deleted_at IS NULL`,
		repoID, deletedByID, deletedAt, ownerName,
	)
	if err != nil {
		return fmt.Errorf("soft delete repo: %w", err)
	}
	if err := requireRow(res, "soft delete repo"); err != nil {
		return err
	}
	if err := move(); err != nil {
		return err
	}
	return tx.Commit()
}

// A live repo beats an alias, including one that points at a trashed repo, so the aliases the restored path outranks
// are dropped.
func (s *RepoStore) Restore(ctx context.Context, repoID int64, ownerName string, move moveDirs) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("restore repo begin tx: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`UPDATE repositories SET deleted_at = NULL, deleted_by = NULL, updated_at = NOW()
		 WHERE id = $1 AND owner_name = $2 AND deleted_at IS NOT NULL`,
		repoID, ownerName,
	)
	if err != nil {
		return repoWriteErr("restore repo", err)
	}
	if err := requireRow(res, "restore repo"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM repo_aliases a
		  USING repositories r
		  WHERE r.id = $1
		    AND ((lower(a.owner_name) = lower(r.owner_name) AND lower(a.name) = lower(r.name))
		      OR (a.repo_id = r.id AND EXISTS (
		            SELECT 1 FROM repositories l
		             WHERE l.id <> r.id AND l.deleted_at IS NULL
		               AND lower(l.owner_name) = lower(a.owner_name) AND lower(l.name) = lower(a.name))))`,
		repoID,
	); err != nil {
		return fmt.Errorf("restore repo drop aliases: %w", err)
	}
	if err := move(); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("restore repo commit: %w", err)
	}
	return nil
}

func (s *RepoStore) GetDeletedByID(ctx context.Context, id int64) (*model.Repository, error) {
	r := &model.Repository{}
	var orgID, forkOfID, deletedBy sql.NullInt64
	var deletedAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch,
		        created_at, updated_at, is_fork, fork_of_id, fork_count, deleted_at, deleted_by
		 FROM repositories WHERE id = $1 AND deleted_at IS NOT NULL`,
		id,
	).Scan(&r.ID, zeroIfNull{&r.OwnerID}, &r.OwnerName, &orgID, &r.Name, &r.Description, &r.Private, &r.DefaultBranch,
		&r.CreatedAt, &r.UpdatedAt, &r.IsFork, &forkOfID, &r.ForkCount, &deletedAt, &deletedBy)
	if err != nil {
		return nil, fmt.Errorf("get deleted repo by id: %w", err)
	}
	if orgID.Valid {
		r.OrgID = orgID.Int64
	}
	if forkOfID.Valid {
		r.ForkOfID = &forkOfID.Int64
	}
	if deletedAt.Valid {
		r.DeletedAt = &deletedAt.Time
	}
	if deletedBy.Valid {
		r.DeletedBy = &deletedBy.Int64
	}
	return r, nil
}

func (s *RepoStore) GetDeletedByOwnerAndName(ctx context.Context, ownerName, name string) (*model.Repository, error) {
	r := &model.Repository{}
	var orgID, forkOfID, deletedBy sql.NullInt64
	var deletedAt sql.NullTime
	err := s.db.QueryRowContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch,
		        created_at, updated_at, is_fork, fork_of_id, fork_count, deleted_at, deleted_by
		 FROM repositories
		 WHERE owner_name = $1 AND name = $2 AND deleted_at IS NOT NULL
		 ORDER BY deleted_at DESC LIMIT 1`,
		ownerName, name,
	).Scan(&r.ID, zeroIfNull{&r.OwnerID}, &r.OwnerName, &orgID, &r.Name, &r.Description, &r.Private, &r.DefaultBranch,
		&r.CreatedAt, &r.UpdatedAt, &r.IsFork, &forkOfID, &r.ForkCount, &deletedAt, &deletedBy)
	if err != nil {
		return nil, fmt.Errorf("get deleted repo: %w", err)
	}
	if orgID.Valid {
		r.OrgID = orgID.Int64
	}
	if forkOfID.Valid {
		r.ForkOfID = &forkOfID.Int64
	}
	if deletedAt.Valid {
		r.DeletedAt = &deletedAt.Time
	}
	if deletedBy.Valid {
		r.DeletedBy = &deletedBy.Int64
	}
	return r, nil
}

func (s *RepoStore) ListDeleted(ctx context.Context, ownerID int64) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch,
		        created_at, updated_at, is_fork, fork_of_id, fork_count, deleted_at, deleted_by
		 FROM repositories
		 WHERE deleted_at IS NOT NULL
		   AND owner_id = $1
		   AND deleted_at > NOW() - INTERVAL '30 days'
		 ORDER BY deleted_at DESC`,
		ownerID,
	)
	if err != nil {
		return nil, fmt.Errorf("list deleted repos: %w", err)
	}
	defer rows.Close()
	var repos []model.Repository
	for rows.Next() {
		var r model.Repository
		var orgID, forkOfID, deletedBy sql.NullInt64
		var deletedAt sql.NullTime
		if err := rows.Scan(
			&r.ID, zeroIfNull{&r.OwnerID}, &r.OwnerName, &orgID, &r.Name, &r.Description, &r.Private, &r.DefaultBranch,
			&r.CreatedAt, &r.UpdatedAt, &r.IsFork, &forkOfID, &r.ForkCount, &deletedAt, &deletedBy,
		); err != nil {
			return nil, err
		}
		if orgID.Valid {
			r.OrgID = orgID.Int64
		}
		if forkOfID.Valid {
			r.ForkOfID = &forkOfID.Int64
		}
		if deletedAt.Valid {
			r.DeletedAt = &deletedAt.Time
		}
		if deletedBy.Valid {
			r.DeletedBy = &deletedBy.Int64
		}
		repos = append(repos, r)
	}
	return repos, rows.Err()
}

func (s *RepoStore) PurgeExpired(ctx context.Context, before time.Time) (purged []model.Repository, err error) {
	err = retryDeadlock(func() error {
		purged, err = s.purgeExpired(ctx, before)
		return err
	})
	return purged, err
}

func (s *RepoStore) purgeExpired(ctx context.Context, before time.Time) ([]model.Repository, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("purge expired begin tx: %w", err)
	}
	defer tx.Rollback()

	rows, err := tx.QueryContext(ctx,
		`SELECT id, owner_id, owner_name, org_id, name, description, private, default_branch,
		        created_at, updated_at, is_fork, fork_of_id, fork_count, deleted_at, deleted_by
		 FROM repositories
		 WHERE deleted_at IS NOT NULL AND deleted_at < $1
		 FOR UPDATE SKIP LOCKED`,
		before,
	)
	if err != nil {
		return nil, fmt.Errorf("purge expired select: %w", err)
	}
	var repos []model.Repository
	for rows.Next() {
		var r model.Repository
		var orgID, forkOfID, deletedBy sql.NullInt64
		var deletedAt sql.NullTime
		if err := rows.Scan(
			&r.ID, zeroIfNull{&r.OwnerID}, &r.OwnerName, &orgID, &r.Name, &r.Description, &r.Private, &r.DefaultBranch,
			&r.CreatedAt, &r.UpdatedAt, &r.IsFork, &forkOfID, &r.ForkCount, &deletedAt, &deletedBy,
		); err != nil {
			rows.Close()
			return nil, err
		}
		if orgID.Valid {
			r.OrgID = orgID.Int64
		}
		if forkOfID.Valid {
			r.ForkOfID = &forkOfID.Int64
		}
		if deletedAt.Valid {
			r.DeletedAt = &deletedAt.Time
		}
		if deletedBy.Valid {
			r.DeletedBy = &deletedBy.Int64
		}
		repos = append(repos, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, r := range repos {
		if _, err := tx.ExecContext(ctx, `DELETE FROM repositories WHERE id = $1`, r.ID); err != nil {
			return nil, fmt.Errorf("purge expired hard delete %d: %w", r.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("purge expired commit: %w", err)
	}
	return repos, nil
}

func (s *RepoStore) CountForUser(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM repositories
		 WHERE owner_id = $1 AND deleted_at IS NULL`,
		userID,
	).Scan(&n)
	return n, err
}

func (s *RepoStore) OwnerUsage(ctx context.Context, userID, orgID int64) (repos int, bytes int64, err error) {
	col, id := "owner_id", userID
	if orgID != 0 {
		col, id = "org_id", orgID
	}
	err = s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), COALESCE(SUM(size_bytes), 0) FROM repositories
		 WHERE `+col+` = $1 AND deleted_at IS NULL`,
		id,
	).Scan(&repos, &bytes)
	return repos, bytes, err
}

func (s *RepoStore) SetSize(ctx context.Context, repoID, bytes int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE repositories SET size_bytes = $2 WHERE id = $1`, repoID, bytes)
	return err
}

func (s *RepoStore) SetSizeByName(ctx context.Context, ownerName, name string, bytes int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET size_bytes = $3 WHERE owner_name = $1 AND name = $2 AND deleted_at IS NULL`,
		ownerName, name, bytes)
	return err
}

func (s *RepoStore) ListUnmeasured(ctx context.Context) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, owner_name, name FROM repositories WHERE size_bytes IS NULL AND deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var repos []model.Repository
	for rows.Next() {
		var r model.Repository
		if err := rows.Scan(&r.ID, &r.OwnerName, &r.Name); err != nil {
			return nil, err
		}
		repos = append(repos, r)
	}
	return repos, rows.Err()
}

func (s *RepoStore) ListForUser(ctx context.Context, userID int64, scope string) ([]model.Repository, error) {
	const cols = `r.id, r.owner_id, r.owner_name, r.org_id, r.name, r.description, r.private, r.default_branch, r.created_at, r.updated_at, r.is_fork, r.fork_of_id, r.fork_count, r.is_archived, r.archived_at, r.is_template, r.primary_language, EXISTS (SELECT 1 FROM repo_mirrors rm WHERE rm.repo_id = r.id)`
	q := `SELECT ` + cols + ` FROM repositories r WHERE r.deleted_at IS NULL AND (` + userRepoScope(scope) + `) ORDER BY r.updated_at DESC`
	rows, err := s.db.QueryContext(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("repo list for user: %w", err)
	}
	defer rows.Close()
	return scanRepoRows(rows)
}

// Must count what ListForUser(userID, "all") returns.
func (s *RepoStore) CountListedForUser(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM repositories r WHERE r.deleted_at IS NULL AND (`+userRepoScope("all")+`)`, userID,
	).Scan(&n)
	return n, err
}

func userRepoScope(scope string) string {
	switch scope {
	case "owned":
		return `r.owner_id = $1`
	case "collaborator":
		return `r.owner_id IS DISTINCT FROM $1 AND (EXISTS (SELECT 1 FROM permissions p WHERE p.repo_id = r.id AND p.user_id = $1) OR ` + teamGrants("r", "$1", "") + `)`
	}
	return `(r.owner_id = $1 OR EXISTS (SELECT 1 FROM permissions p WHERE p.repo_id = r.id AND p.user_id = $1) OR ` + teamGrants("r", "$1", "") + `)`
}

func scanRepoRows(rows *sql.Rows) ([]model.Repository, error) {
	var repos []model.Repository
	for rows.Next() {
		var r model.Repository
		var orgID, forkOfID sql.NullInt64
		var archivedAt sql.NullTime
		var primaryLang sql.NullString
		if err := rows.Scan(&r.ID, zeroIfNull{&r.OwnerID}, &r.OwnerName, &orgID, &r.Name, &r.Description, &r.Private, &r.DefaultBranch, &r.CreatedAt, &r.UpdatedAt,
			&r.IsFork, &forkOfID, &r.ForkCount, &r.IsArchived, &archivedAt, &r.IsTemplate, &primaryLang, &r.IsMirror); err != nil {
			return nil, err
		}
		if orgID.Valid {
			r.OrgID = orgID.Int64
		}
		if forkOfID.Valid {
			r.ForkOfID = &forkOfID.Int64
		}
		if archivedAt.Valid {
			r.ArchivedAt = &archivedAt.Time
		}
		if primaryLang.Valid {
			r.PrimaryLanguage = &primaryLang.String
		}
		repos = append(repos, r)
	}
	return repos, rows.Err()
}

// The 64-step bound stops a cycle in bad data from looping.
func (s *RepoStore) ForkRootID(ctx context.Context, id int64) (int64, error) {
	var root int64
	err := s.db.QueryRowContext(ctx,
		`WITH RECURSIVE chain(id, fork_of_id, depth) AS (
		     SELECT id, fork_of_id, 0 FROM repositories WHERE id = $1
		     UNION ALL
		     SELECT r.id, r.fork_of_id, c.depth + 1 FROM repositories r JOIN chain c ON r.id = c.fork_of_id WHERE c.depth < 64
		 )
		 SELECT id FROM chain ORDER BY depth DESC LIMIT 1`,
		id,
	).Scan(&root)
	if err != nil {
		return 0, fmt.Errorf("fork root: %w", err)
	}
	return root, nil
}

func (s *RepoStore) ForkTree(ctx context.Context, rootID int64, limit int) ([]model.Repository, error) {
	rows, err := s.db.QueryContext(ctx,
		`WITH RECURSIVE tree(id, depth) AS (
		     SELECT id, 0 FROM repositories WHERE id = $1
		     UNION ALL
		     SELECT r.id, t.depth + 1 FROM repositories r JOIN tree t ON r.fork_of_id = t.id WHERE t.depth < 64
		 )
		 SELECT r.id, r.owner_id, r.org_id, r.owner_name, r.name, r.private
		 FROM repositories r JOIN tree t ON t.id = r.id
		 WHERE r.deleted_at IS NULL
		 ORDER BY r.id LIMIT $2`,
		rootID, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("fork tree: %w", err)
	}
	defer rows.Close()
	var out []model.Repository
	for rows.Next() {
		var r model.Repository
		var ownerID, orgID sql.NullInt64
		if err := rows.Scan(&r.ID, &ownerID, &orgID, &r.OwnerName, &r.Name, &r.Private); err != nil {
			return nil, fmt.Errorf("scan fork tree: %w", err)
		}
		r.OwnerID, r.OrgID = ownerID.Int64, orgID.Int64
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *RepoStore) ListAssignable(ctx context.Context, repoID, orgID int64) ([]model.Permission, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT repo_id, user_id, role, username, created_at FROM (
		   SELECT DISTINCT ON (a.user_id) $1::bigint AS repo_id, a.user_id, a.role, u.username, a.created_at
		   FROM (
		     SELECT p.user_id, p.role, p.created_at FROM permissions p WHERE p.repo_id = $1 AND `+notBanned("$1", "p.user_id")+`
		     UNION ALL
		     SELECT tm.user_id, tr.role, tr.created_at FROM team_repos tr JOIN team_members tm ON tm.team_id = tr.team_id
		      WHERE tr.repo_id = $1 AND tr.role IN ('writer', 'admin') AND `+notBanned("$1", "tm.user_id")+`
		     UNION ALL
		     SELECT user_id, 'admin', created_at FROM org_members WHERE org_id = $2 AND role = 'owner'
		   ) a JOIN users u ON u.id = a.user_id
		   ORDER BY a.user_id, CASE a.role WHEN 'admin' THEN 3 WHEN 'writer' THEN 2 ELSE 1 END DESC
		 ) best ORDER BY created_at ASC, user_id ASC`, repoID, orgID)
	if err != nil {
		return nil, fmt.Errorf("list assignable: %w", err)
	}
	defer rows.Close()
	var perms []model.Permission
	for rows.Next() {
		var p model.Permission
		if err := rows.Scan(&p.RepoID, &p.UserID, &p.Role, &p.Username, &p.CreatedAt); err != nil {
			return nil, err
		}
		perms = append(perms, p)
	}
	return perms, rows.Err()
}
