package store

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrBranchAlreadyPrivate = errors.New("branch is already private")
	ErrPullListsChanged     = errors.New("the pull request changed meanwhile; try again")
	ErrPullOnAnotherList    = errors.New("a private branch with another invite list has the name of this pull request's branch")
)

type InviteListStore struct {
	db txConn
}

func NewInviteListStore(database *sql.DB) *InviteListStore {
	return &InviteListStore{db: txConn{database}}
}

func (s *InviteListStore) Create(ctx context.Context, repoID, createdBy int64) (*model.InviteList, error) {
	l := &model.InviteList{RepoID: repoID, CreatedBy: &createdBy}
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO invite_lists (repo_id, created_by) VALUES ($1, $2) RETURNING id, created_at`, repoID, createdBy,
	).Scan(&l.ID, &l.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("invite list create: %w", err)
	}
	return l, nil
}

// AddMember returns false for somebody who was on the list already.
func (s *InviteListStore) AddMember(ctx context.Context, listID, userID, invitedBy int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO invite_list_members (list_id, user_id, invited_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		listID, userID, invitedBy)
	if err != nil {
		return false, fmt.Errorf("invite list add member: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// PullBefore is what AddBranch changed on a pull request.
type PullBefore struct {
	ID    int64
	Lists model.PullLists
}

// lockForPrivacy lets one change to a repository's private branches run at a time: they lock branches and pull requests
// in different orders.
func lockForPrivacy(ctx context.Context, tx *sql.Tx, by *int64, repo string, arg int64) error {
	if err := lockRows(ctx, tx, "KEY SHARE", "users", `id = $1`, by); err != nil {
		return err
	}
	return lockRows(ctx, tx, "NO KEY UPDATE", "repositories", repo, arg)
}

// AddBranch must run before the ref is written: a row without its ref hides nothing, a ref without its row is public.
// It returns what RemoveBranch needs. A pull request that is on a list already stays there: the name of a deleted branch
// is free, so whoever takes it must not take its pull requests.
func (s *InviteListStore) AddBranch(ctx context.Context, repoID int64, name string, listID int64, createdBy *int64) ([]PullBefore, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("private branch add: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockForPrivacy(ctx, tx, createdBy, `id = $1`, repoID); err != nil {
		return nil, fmt.Errorf("private branch add: %w", err)
	}
	// One statement, so the repository is strict in the same instant that it has a private branch. An open pull request
	// can already name the branch, from before it was deleted or from before it ever existed.
	rows, err := tx.QueryContext(ctx,
		`WITH strict AS (
		     UPDATE repositories SET private_refs_since = NOW() WHERE id = $1 AND private_refs_since IS NULL
		 ), before AS (
		     SELECT id, head_list_id, base_list_id FROM pull_requests
		     WHERE repo_id = $1 AND state = 'open' AND (head_branch = $2 OR base_branch = $2) ORDER BY id FOR UPDATE
		 ), pulls AS (
		     UPDATE pull_requests pr
		     SET head_list_id = CASE WHEN pr.head_branch = $2 AND `+headIsHere("pr")+` THEN COALESCE(pr.head_list_id, $3) ELSE pr.head_list_id END,
		         base_list_id = CASE WHEN pr.base_branch = $2 THEN COALESCE(pr.base_list_id, $3) ELSE pr.base_list_id END, auto_merge_publish_to = NULL
		     FROM before WHERE pr.id = before.id
		 ), made AS (
		     INSERT INTO private_branches (repo_id, name, list_id, created_by) VALUES ($1, $2, $3, $4)
		 )
		 SELECT id, head_list_id, base_list_id FROM before ORDER BY id`,
		repoID, name, listID, createdBy)
	var before []PullBefore
	if err == nil {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var p PullBefore
			if err := rows.Scan(&p.ID, &p.Lists.Head, &p.Lists.Base); err != nil {
				return nil, fmt.Errorf("private branch add scan: %w", err)
			}
			before = append(before, p)
		}
		err = rows.Err()
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, ErrBranchAlreadyPrivate
	}
	if err != nil {
		return nil, fmt.Errorf("private branch add: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("private branch add: %w", err)
	}
	return before, nil
}

// OpenPullLists returns the lists of the open pull requests from or into the named branches, for the side that names one.
func (s *InviteListStore) OpenPullLists(ctx context.Context, repoID int64, branches []string) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT pr.head_list_id FROM pull_requests pr
		 WHERE pr.repo_id = $1 AND pr.state = 'open' AND pr.head_branch = ANY($2) AND pr.head_list_id IS NOT NULL AND `+headIsHere("pr")+`
		 UNION SELECT base_list_id FROM pull_requests
		 WHERE repo_id = $1 AND state = 'open' AND base_branch = ANY($2) AND base_list_id IS NOT NULL ORDER BY 1`, repoID, branches)
	if err != nil {
		return nil, fmt.Errorf("lists of open pulls: %w", err)
	}
	return scanIDs(rows)
}

// RemoveBranch takes AddBranch back for a branch whose ref was never written, but not the auto-merge consent that it
// cleared: only a person gives that. A deleted branch keeps its row: see BranchDeleted.
func (s *InviteListStore) RemoveBranch(ctx context.Context, repoID int64, name string, before []PullBefore) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockForPrivacy(ctx, tx, nil, `id = $1`, repoID); err != nil {
		return fmt.Errorf("private branch remove: %w", err)
	}
	var list int64
	if err := tx.QueryRowContext(ctx, `DELETE FROM private_branches WHERE repo_id = $1 AND name = $2 AND deleted_at IS NULL RETURNING list_id`, repoID, name).Scan(&list); err != nil {
		return fmt.Errorf("private branch remove: %w", err)
	}
	for _, p := range before {
		if _, err := tx.ExecContext(ctx, `UPDATE pull_requests SET head_list_id = CASE WHEN $2 AND head_list_id = $4 THEN NULL ELSE head_list_id END,
			base_list_id = CASE WHEN $3 AND base_list_id = $4 THEN NULL ELSE base_list_id END WHERE id = $1`,
			p.ID, p.Lists.Head == nil, p.Lists.Base == nil, list); err != nil {
			return fmt.Errorf("private branch remove, pull requests: %w", err)
		}
	}
	return tx.Commit()
}

func (s *InviteListStore) BranchDeleted(ctx context.Context, repoID int64, name string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE private_branches SET deleted_at = NOW() WHERE repo_id = $1 AND name = $2 AND deleted_at IS NULL`, repoID, name); err != nil {
		return fmt.Errorf("private branch deleted: %w", err)
	}
	return nil
}

func (s *InviteListStore) DeleteUnused(ctx context.Context, listID int64) error {
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM invite_lists l WHERE l.id = $1 AND NOT EXISTS (SELECT 1 FROM private_branches b WHERE b.list_id = l.id)
		   AND NOT EXISTS (SELECT 1 FROM pull_requests p WHERE l.id IN (p.head_list_id, p.base_list_id))
		   AND NOT EXISTS (SELECT 1 FROM workflow_runs r WHERE r.list_id = l.id)
		   AND NOT EXISTS (SELECT 1 FROM secret_scan_locations s WHERE s.list_id = l.id)
		   AND NOT EXISTS (SELECT 1 FROM secret_scan_events s WHERE s.list_id = l.id)`, listID); err != nil {
		return fmt.Errorf("invite list delete unused: %w", err)
	}
	return nil
}

// Strict reports whether a commit that nothing visible holds is hidden: the repository had a private branch, or a pull
// request of it was deleted.
func (s *InviteListStore) Strict(ctx context.Context, repoID int64) (bool, error) {
	return s.since(ctx, repoID, `COALESCE(private_refs_since, strict_commits_since)`)
}

func (s *InviteListStore) HadPrivateBranch(ctx context.Context, repoID int64) (bool, error) {
	return s.since(ctx, repoID, `private_refs_since`)
}

func (s *InviteListStore) since(ctx context.Context, repoID int64, column string) (bool, error) {
	var set bool
	err := s.db.QueryRowContext(ctx, `SELECT `+column+` IS NOT NULL FROM repositories WHERE id = $1`, repoID).Scan(&set)
	if err != nil {
		return false, fmt.Errorf("private refs state: %w", err)
	}
	return set, nil
}

func (s *InviteListStore) LiveBranches(ctx context.Context, repoID int64) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name, list_id FROM private_branches WHERE repo_id = $1 AND deleted_at IS NULL`, repoID)
	if err != nil {
		return nil, fmt.Errorf("private branches: %w", err)
	}
	defer func() { _ = rows.Close() }()
	branches := map[string]int64{}
	for rows.Next() {
		var name string
		var list int64
		if err := rows.Scan(&name, &list); err != nil {
			return nil, fmt.Errorf("private branches scan: %w", err)
		}
		branches[name] = list
	}
	return branches, rows.Err()
}

// BranchesEver returns the branches with a row and whether one of its rows is live.
func (s *InviteListStore) BranchesEver(ctx context.Context, repoID int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name, BOOL_OR(deleted_at IS NULL) FROM private_branches WHERE repo_id = $1 GROUP BY name`, repoID)
	if err != nil {
		return nil, fmt.Errorf("branches ever private: %w", err)
	}
	defer func() { _ = rows.Close() }()
	names := map[string]bool{}
	for rows.Next() {
		var name string
		var live bool
		if err := rows.Scan(&name, &live); err != nil {
			return nil, fmt.Errorf("branches ever private scan: %w", err)
		}
		names[name] = live
	}
	return names, rows.Err()
}

// ListsOf leaves out whether the user can still read the repository, which the caller has to ask.
func (s *InviteListStore) ListsOf(ctx context.Context, repoID, userID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT l.id FROM invite_lists l
		 WHERE l.repo_id = $1 AND (l.created_by = $2
		    OR EXISTS (SELECT 1 FROM invite_list_members m WHERE m.list_id = l.id AND m.user_id = $2))
		 ORDER BY l.id`, repoID, userID)
	if err != nil {
		return nil, fmt.Errorf("invite lists of user: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("invite lists of user scan: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *InviteListStore) PullVisible(ctx context.Context, repoID int64, number int, lists []int64) (bool, error) {
	var sees bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM pull_requests WHERE repo_id = $1 AND number = $2 AND `+pullOpenTo("pull_requests", "$3")+`)`,
		repoID, number, notNil(lists)).Scan(&sees)
	if err != nil {
		return false, fmt.Errorf("pull visible: %w", err)
	}
	return sees, nil
}

// liveListOf selects the list that a branch name is private to now.
func liveListOf(repo, branch string) string {
	return `(SELECT b.list_id FROM private_branches b WHERE b.repo_id = ` + repo + ` AND b.name = ` + branch + ` AND b.deleted_at IS NULL)`
}

// lastListOf is liveListOf that also answers for a private branch which is deleted.
func lastListOf(repo, branch string) string {
	return `(SELECT b.list_id FROM private_branches b WHERE b.repo_id = ` + repo + ` AND b.name = ` + branch + ` ORDER BY b.deleted_at DESC NULLS FIRST LIMIT 1)`
}

// LastListOf returns the list of the branch that has the name or had it last, or nil if that one was visible.
func (s *InviteListStore) LastListOf(ctx context.Context, repoID int64, branch string) (*int64, error) {
	var list *int64
	if err := s.db.QueryRowContext(ctx, `SELECT `+lastListOf("$1::bigint", "$2::text"), repoID, branch).Scan(&list); err != nil {
		return nil, fmt.Errorf("last list of a branch: %w", err)
	}
	return list, nil
}

func headIsHere(pr string) string {
	return `(` + pr + `.head_repo_id = ` + pr + `.repo_id OR (` + pr + `.head_repo_id IS NULL AND ` + pr + `.head_repo_label = ''))`
}

// followLists puts pr on the lists of the branches it names, and leaves the list it had where they are visible: only a
// person reveals a pull request.
func followLists(head, base string) string {
	return `head_list_id = COALESCE(CASE WHEN ` + headIsHere("pr") + ` THEN ` + liveListOf("pr.repo_id", head) + ` END, pr.head_list_id),
		base_list_id = COALESCE(` + liveListOf("pr.repo_id", base) + `, pr.base_list_id)`
}

// keepLists is followLists for a pull request whose branches stay the same. The branch may be gone and its name taken by
// a private branch of other people, so a list it has wins; onAnotherList finds the pull requests that this is about.
var keepLists = `head_list_id = COALESCE(pr.head_list_id, CASE WHEN ` + headIsHere("pr") + ` THEN ` + liveListOf("pr.repo_id", "pr.head_branch") + ` END),
		base_list_id = COALESCE(pr.base_list_id, ` + liveListOf("pr.repo_id", "pr.base_branch") + `)`

var onAnotherList = `(` + headIsHere("pr") + ` AND pr.head_list_id <> ` + liveListOf("pr.repo_id", "pr.head_branch") + `
		OR pr.base_list_id <> ` + liveListOf("pr.repo_id", "pr.base_branch") + `)`

// pullOpenTo is RefView.SeesPull for the lists in the array placeholder.
func pullOpenTo(p, lists string) string {
	return `(` + p + `.head_list_id IS NULL OR ` + p + `.head_list_id = ANY(` + lists + `)) AND (` + p + `.base_list_id IS NULL OR ` + p + `.base_list_id = ANY(` + lists + `))`
}

// A nil slice is sent as NULL, and = ANY(NULL) is neither true nor false.
func notNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

func notNilNames(names []string) []string {
	if names == nil {
		return []string{}
	}
	return names
}

type PullTips struct {
	Numbers map[int]bool
	SHAs    map[string]bool
}

// VisiblePullTips returns the pull requests that lists open and the commits the server recorded for them. It leaves out
// the SHAs on reviews, which come from the client.
func (s *InviteListStore) VisiblePullTips(ctx context.Context, repoID int64, lists []int64) (PullTips, error) {
	tips := PullTips{Numbers: map[int]bool{}, SHAs: map[string]bool{}}
	rows, err := s.db.QueryContext(ctx,
		`WITH seen AS (
		     SELECT * FROM pull_requests
		     WHERE repo_id = $1 AND `+pullOpenTo("pull_requests", "$2")+`
		 )
		 SELECT seen.number, COALESCE(c.sha, '') FROM seen
		 CROSS JOIN LATERAL (VALUES (seen.head_sha), (seen.merged_base_sha), (seen.merged_head_sha), (seen.merged_commit_sha), (seen.stack_base_sha)) c (sha)
		 UNION
		 SELECT seen.number, h.sha FROM seen JOIN pull_earlier_heads h ON h.pull_id = seen.id`,
		repoID, notNil(lists))
	if err != nil {
		return tips, fmt.Errorf("visible pull tips: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var number int
		var sha string
		if err := rows.Scan(&number, &sha); err != nil {
			return tips, fmt.Errorf("visible pull tips scan: %w", err)
		}
		tips.Numbers[number] = true
		if sha != "" {
			tips.SHAs[sha] = true
		}
	}
	return tips, rows.Err()
}

func (s *InviteListStore) Get(ctx context.Context, repoID, listID int64) (*model.InviteList, error) {
	l := &model.InviteList{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, repo_id, created_by, created_at FROM invite_lists WHERE id = $1 AND repo_id = $2`, listID, repoID,
	).Scan(&l.ID, &l.RepoID, &l.CreatedBy, &l.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("invite list get: %w", err)
	}
	return l, nil
}

func (s *InviteListStore) IDsByRepo(ctx context.Context, repoID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM invite_lists WHERE repo_id = $1 ORDER BY id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("invite lists by repo: %w", err)
	}
	return scanIDs(rows)
}

func scanIDs(rows *sql.Rows) ([]int64, error) {
	defer func() { _ = rows.Close() }()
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

type InviteListMember struct {
	ListID, UserID int64
	Username       string
	// Empty once the account that invited is deleted.
	InvitedBy string
	Creator   bool
	// Whether they wrote a pull request or created a branch that the list hides.
	HasWork bool
}

// hasWorkOn holds for somebody whom removal from the list would keep from their own work.
func hasWorkOn(list, user string) string {
	return `(EXISTS (SELECT 1 FROM pull_requests wp WHERE wp.author_id = ` + user + ` AND ` + list + ` IN (wp.head_list_id, wp.base_list_id))
	      OR EXISTS (SELECT 1 FROM private_branches wb WHERE wb.list_id = ` + list + ` AND wb.created_by = ` + user + ` AND wb.deleted_at IS NULL))`
}

// Members returns the creators too, first on their list.
func (s *InviteListStore) Members(ctx context.Context, listIDs []int64) ([]InviteListMember, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT list_id, user_id, username, invited_by, creator, `+hasWorkOn("p.list_id", "p.user_id")+` FROM (
		     SELECT l.id AS list_id, u.id AS user_id, u.username, '' AS invited_by, TRUE AS creator, l.created_at
		     FROM invite_lists l JOIN users u ON u.id = l.created_by WHERE l.id = ANY($1)
		     UNION ALL
		     SELECT m.list_id, u.id, u.username, COALESCE(i.username, ''), FALSE, m.created_at
		     FROM invite_list_members m JOIN invite_lists l ON l.id = m.list_id
		     JOIN users u ON u.id = m.user_id LEFT JOIN users i ON i.id = m.invited_by
		     WHERE m.list_id = ANY($1) AND m.user_id IS DISTINCT FROM l.created_by
		 ) p ORDER BY list_id, creator DESC, created_at, username`, notNil(listIDs))
	if err != nil {
		return nil, fmt.Errorf("invite list members: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []InviteListMember
	for rows.Next() {
		var m InviteListMember
		if err := rows.Scan(&m.ListID, &m.UserID, &m.Username, &m.InvitedBy, &m.Creator, &m.HasWork); err != nil {
			return nil, fmt.Errorf("invite list members scan: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// RemoveMember keeps somebody who has work on the list, unless evenWithWork is set.
func (s *InviteListStore) RemoveMember(ctx context.Context, listID, userID int64, evenWithWork bool) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM invite_list_members m WHERE m.list_id = $1 AND m.user_id = $2 AND ($3 OR NOT `+hasWorkOn("m.list_id", "m.user_id")+`)`,
		listID, userID, evenWithWork)
	if err != nil {
		return false, fmt.Errorf("invite list remove member: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

type ListedPull struct {
	Number     int
	HeadBranch string
}

// OpenPullsOf returns the open pull requests whose head a list hides.
func (s *InviteListStore) OpenPullsOf(ctx context.Context, listID int64) ([]ListedPull, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT number, head_branch FROM pull_requests WHERE head_list_id = $1 AND state = 'open' ORDER BY number`, listID)
	if err != nil {
		return nil, fmt.Errorf("open pulls of invite list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ListedPull
	for rows.Next() {
		var p ListedPull
		if err := rows.Scan(&p.Number, &p.HeadBranch); err != nil {
			return nil, fmt.Errorf("open pulls of invite list scan: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// OpenPullsOnlyOn returns the open pull requests that MakeVisible shows to everyone: no other list hides them. One of them
// can come from a fork, or from a branch that was deleted.
func (s *InviteListStore) OpenPullsOnlyOn(ctx context.Context, listID int64) ([]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT number FROM pull_requests WHERE state = 'open' AND $1 IN (head_list_id, base_list_id)
		   AND COALESCE(head_list_id, $1) = $1 AND COALESCE(base_list_id, $1) = $1 ORDER BY number`, listID)
	if err != nil {
		return nil, fmt.Errorf("open pulls only on invite list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []int
	for rows.Next() {
		var number int
		if err := rows.Scan(&number); err != nil {
			return nil, fmt.Errorf("open pulls only on invite list scan: %w", err)
		}
		out = append(out, number)
	}
	return out, rows.Err()
}

// SecretCommits returns the commits with a secret alert that an Invite list hides.
func (s *InviteListStore) SecretCommits(ctx context.Context, repoID int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT s.commit_sha FROM secret_scan_locations s JOIN secret_scan_alerts a ON a.id = s.alert_id WHERE a.repo_id = $1 AND s.list_id IS NOT NULL
		 UNION
		 SELECT s.commit_sha FROM secret_scan_events s JOIN secret_scan_alerts a ON a.id = s.alert_id WHERE a.repo_id = $1 AND s.list_id IS NOT NULL`, repoID)
	if err != nil {
		return nil, fmt.Errorf("private secret commits: %w", err)
	}
	return scanNames(rows)
}

func (s *InviteListStore) ReleaseSecrets(ctx context.Context, repoID int64, commits []string) error {
	for _, table := range []string{"secret_scan_locations", "secret_scan_events"} {
		if _, err := s.db.ExecContext(ctx,
			`UPDATE `+table+` s SET list_id = NULL FROM secret_scan_alerts a
			 WHERE a.id = s.alert_id AND a.repo_id = $1 AND s.list_id IS NOT NULL AND s.commit_sha = ANY($2)`,
			repoID, notNilNames(commits)); err != nil {
			return fmt.Errorf("release %s: %w", table, err)
		}
	}
	return nil
}

type HiddenTip struct {
	SHA  string
	List int64
	// Whether only the server's note of where a Stack member starts names the commit: nobody on List was shown it.
	Boundary bool
}

// HiddenPullTips returns the commits recorded for hidden pull requests. They stay private when the branch is
// gone.
func (s *InviteListStore) HiddenPullTips(ctx context.Context, repoID int64) ([]HiddenTip, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT c.sha, c.list, c.boundary FROM pull_requests p
		 CROSS JOIN LATERAL (VALUES (p.head_sha, p.head_list_id, false), (p.merged_head_sha, p.head_list_id, false),
		     (p.merged_base_sha, p.base_list_id, false), (p.merged_commit_sha, p.base_list_id, false),
		     (p.stack_base_sha, p.base_list_id, true)) c (sha, list, boundary)
		 WHERE p.repo_id = $1 AND (p.head_list_id IS NOT NULL OR p.base_list_id IS NOT NULL) AND c.list IS NOT NULL AND COALESCE(c.sha, '') <> ''
		 UNION
		 SELECT h.sha, p.head_list_id, false FROM pull_requests p JOIN pull_earlier_heads h ON h.pull_id = p.id
		 WHERE p.repo_id = $1 AND p.head_list_id IS NOT NULL`, repoID)
	if err != nil {
		return nil, fmt.Errorf("hidden pull tips: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var tips []HiddenTip
	for rows.Next() {
		var t HiddenTip
		if err := rows.Scan(&t.SHA, &t.List, &t.Boundary); err != nil {
			return nil, fmt.Errorf("hidden pull tips scan: %w", err)
		}
		tips = append(tips, t)
	}
	return tips, rows.Err()
}

// MakeVisible opens the list's live branches and open pull requests, and returns the branches. Merged and closed pull
// requests stay hidden until somebody reveals each. Whoever agreed that auto-merge publishes meant the people who saw the
// base then, so that answer goes.
func (s *InviteListStore) MakeVisible(ctx context.Context, listID int64) ([]string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockForPrivacy(ctx, tx, nil, `id = (SELECT repo_id FROM invite_lists WHERE id = $1)`, listID); err != nil {
		return nil, fmt.Errorf("invite list make visible: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `DELETE FROM private_branches WHERE list_id = $1 AND deleted_at IS NULL RETURNING name`, listID)
	if err != nil {
		return nil, fmt.Errorf("invite list make visible: %w", err)
	}
	names, err := scanNames(rows)
	if err != nil {
		return nil, fmt.Errorf("invite list make visible: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`WITH locked AS (`+pullsByID(`state = 'open' AND $1 IN (head_list_id, base_list_id)`)+`)
		 UPDATE pull_requests pr SET head_list_id = NULLIF(head_list_id, $1), base_list_id = NULLIF(base_list_id, $1), auto_merge_publish_to = NULL
		 FROM locked WHERE pr.id = locked.id`, listID); err != nil {
		return nil, fmt.Errorf("invite list open pulls: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE workflow_runs SET list_id = NULL WHERE list_id = $1 AND ref IN (SELECT 'refs/heads/' || n FROM unnest($2::text[]) n)`,
		listID, notNilNames(names)); err != nil {
		return nil, fmt.Errorf("invite list runs: %w", err)
	}
	if err := takeBackQueueConsent(ctx, tx, listID, names); err != nil {
		return nil, err
	}
	return names, tx.Commit()
}

// Reveal clears the lists that the caller was checked against. It returns ErrPullListsChanged when the pull request was
// reopened or got another list meanwhile.
func (s *InviteListStore) Reveal(ctx context.Context, pullID int64, was model.PullLists) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests SET head_list_id = NULL, base_list_id = NULL
		 WHERE id = $1 AND state <> 'open' AND head_list_id IS NOT DISTINCT FROM $2 AND base_list_id IS NOT DISTINCT FROM $3`,
		pullID, was.Head, was.Base)
	if err != nil {
		return fmt.Errorf("pull request reveal: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return cmp.Or(err, ErrPullListsChanged)
	}
	return nil
}

// takeBackQueueConsent is for queued pull requests what auto_merge_publish_to = NULL is for armed ones.
func takeBackQueueConsent(ctx context.Context, tx *sql.Tx, listID int64, branches []string) error {
	if _, err := tx.ExecContext(ctx,
		`UPDATE merge_queue_entries SET publish_to = NULL
		 WHERE publish_to IS NOT NULL AND id IN (
		     SELECT p.entry_id FROM merge_queue_entry_pulls p JOIN pull_requests pr ON pr.id = p.pull_id
		     WHERE pr.repo_id = (SELECT repo_id FROM invite_lists WHERE id = $1) AND (pr.head_branch = ANY($2) OR pr.base_branch = ANY($2)))`,
		listID, notNilNames(branches)); err != nil {
		return fmt.Errorf("merge queue consent: %w", err)
	}
	return nil
}

func scanNames(rows *sql.Rows) ([]string, error) {
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names, rows.Err()
}

// fromOwnBranch holds for a pull request whose author pushed to its branch. Anybody who can write may open one from
// another person's branch, which must not let them hide that branch. No push by anybody proves nothing: pushes to a
// private branch aren't recorded.
func fromOwnBranch(p string) string {
	return `EXISTS (SELECT 1 FROM events e WHERE e.repo_id = ` + p + `.repo_id AND e.event_type = 'push' AND e.payload->>'branch' = ` + p + `.head_branch AND e.actor_id = ` + p + `.author_id)`
}

// BranchesAbove follows the open pull requests from this repository that are built on a branch, and returns it first.
func (s *InviteListStore) BranchesAbove(ctx context.Context, repoID int64, branch, defaultBranch string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`WITH RECURSIVE above (name) AS (
		     SELECT $2::text
		     UNION
		     SELECT pr.head_branch FROM pull_requests pr JOIN above ON pr.base_branch = above.name
		     WHERE pr.repo_id = $1 AND pr.state = 'open' AND pr.head_branch <> $3 AND `+headIsHere("pr")+` AND `+fromOwnBranch("pr")+`
		 )
		 SELECT a.name FROM above a
		 WHERE NOT EXISTS (SELECT 1 FROM private_branches b WHERE b.repo_id = $1 AND b.name = a.name AND b.deleted_at IS NULL)`,
		repoID, branch, defaultBranch)
	if err != nil {
		return nil, fmt.Errorf("branches above: %w", err)
	}
	names, err := scanNames(rows)
	if err != nil {
		return nil, fmt.Errorf("branches above: %w", err)
	}
	slices.SortStableFunc(names, func(a, b string) int {
		switch {
		case a == branch:
			return -1
		case b == branch:
			return 1
		}
		return 0
	})
	return names, nil
}

// BranchMoved keeps branch_pushers in step with one move of a branch. from is empty for a new branch and to for a deleted
// one; userID is 0 for a deploy key. A move that the row doesn't lead up to removes it, so that somebody else's push stays
// known after a force push back.
func (s *InviteListStore) BranchMoved(ctx context.Context, repoID, userID int64, branch, from, to string) error {
	var err error
	switch {
	case to == "" || userID == 0:
		_, err = s.db.ExecContext(ctx, `DELETE FROM branch_pushers WHERE repo_id = $1 AND branch = $2`, repoID, branch)
	case from == "":
		_, err = s.db.ExecContext(ctx,
			`INSERT INTO branch_pushers (user_id, repo_id, branch, tip) VALUES ($1, $2, $3, $4)
			 ON CONFLICT (repo_id, branch) DO UPDATE SET user_id = EXCLUDED.user_id, tip = EXCLUDED.tip`, userID, repoID, branch, to)
	default:
		_, err = s.db.ExecContext(ctx,
			`WITH others AS (DELETE FROM branch_pushers WHERE repo_id = $2 AND branch = $3 AND (user_id <> $1 OR tip <> $4))
			 UPDATE branch_pushers SET tip = $5 WHERE repo_id = $2 AND branch = $3 AND user_id = $1 AND tip = $4`,
			userID, repoID, branch, from, to)
	}
	if err != nil {
		return fmt.Errorf("branch moved: %w", err)
	}
	return nil
}

// SolePusherTips returns the commit that each of the branches has to be at for the user to be its only pusher.
func (s *InviteListStore) SolePusherTips(ctx context.Context, repoID, userID int64, branches []string) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT branch, tip FROM branch_pushers WHERE repo_id = $1 AND user_id = $2 AND branch = ANY($3)`, repoID, userID, notNilNames(branches))
	if err != nil {
		return nil, fmt.Errorf("sole pusher: %w", err)
	}
	defer func() { _ = rows.Close() }()
	tips := map[string]string{}
	for rows.Next() {
		var branch, tip string
		if err := rows.Scan(&branch, &tip); err != nil {
			return nil, fmt.Errorf("sole pusher scan: %w", err)
		}
		tips[branch] = tip
	}
	return tips, rows.Err()
}

// HidesOthersPulls reports whether hiding the branches would hide a pull request that somebody else wrote. openOnly is
// for a new branch, which takes only the open ones along.
func (s *InviteListStore) HidesOthersPulls(ctx context.Context, repoID, userID int64, branches []string, openOnly bool) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM pull_requests pr
		 WHERE pr.repo_id = $1 AND (pr.author_id <> $2 OR pr.imported_author_id IS NOT NULL) AND (pr.state = 'open' OR NOT $4)
		   AND (pr.base_branch = ANY($3) AND pr.base_list_id IS NULL
		     OR pr.head_branch = ANY($3) AND pr.head_list_id IS NULL AND pr.state <> 'merged' AND `+headIsHere("pr")+`))`,
		repoID, userID, branches, openOnly).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("others' pulls: %w", err)
	}
	return found, nil
}

// BasesOf returns the bases of the open pull requests from the branches.
func (s *InviteListStore) BasesOf(ctx context.Context, repoID int64, branches []string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT pr.base_branch FROM pull_requests pr
		 WHERE pr.repo_id = $1 AND pr.state = 'open' AND pr.head_branch = ANY($2) AND `+headIsHere("pr"), repoID, branches)
	if err != nil {
		return nil, fmt.Errorf("bases of branches: %w", err)
	}
	names, err := scanNames(rows)
	if err != nil {
		return nil, fmt.Errorf("bases of branches: %w", err)
	}
	return names, nil
}

// MakePrivate puts existing branches on a list, a new one of createdBy's when listID is 0, with every pull request into
// them and every unmerged one from them. commits are those that no other ref holds, whose secret alerts go with them. It
// returns the list and the authors of the open pull requests.
func (s *InviteListStore) MakePrivate(ctx context.Context, repoID, listID, createdBy int64, branches, commits []string) (int64, []int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockForPrivacy(ctx, tx, &createdBy, `id = $1`, repoID); err != nil {
		return 0, nil, fmt.Errorf("make private: %w", err)
	}
	if listID == 0 {
		if err := tx.QueryRowContext(ctx, `INSERT INTO invite_lists (repo_id, created_by) VALUES ($1, $2) RETURNING id`, repoID, createdBy).Scan(&listID); err != nil {
			return 0, nil, fmt.Errorf("make private, list: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE repositories SET private_refs_since = NOW() WHERE id = $1 AND private_refs_since IS NULL`, repoID); err != nil {
		return 0, nil, fmt.Errorf("make private, repository: %w", err)
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO private_branches (repo_id, name, list_id, created_by) SELECT $1, n, $2, $3 FROM unnest($4::text[]) n`,
		repoID, listID, createdBy, branches)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return 0, nil, ErrBranchAlreadyPrivate
	}
	if err != nil {
		return 0, nil, fmt.Errorf("make private, branches: %w", err)
	}
	// Rows of a former default branch, which the next index run would remove.
	if _, err := tx.ExecContext(ctx, `DELETE FROM code_search_index WHERE repo_id = $1 AND ref = ANY($2)`, repoID, branches); err != nil {
		return 0, nil, fmt.Errorf("make private, code search: %w", err)
	}
	// A pull request's Run follows the pull request.
	if _, err := tx.ExecContext(ctx,
		`UPDATE workflow_runs SET list_id = $3
		 WHERE repo_id = $1 AND pull_request_id IS NULL AND list_id IS NULL AND ref IN (SELECT 'refs/heads/' || n FROM unnest($2::text[]) n)`,
		repoID, branches, listID); err != nil {
		return 0, nil, fmt.Errorf("make private, runs: %w", err)
	}
	// commits lacks what a force push took off a branch, and a blocked push never put on it: those have only their events.
	if _, err := tx.ExecContext(ctx,
		`UPDATE secret_scan_locations s SET list_id = $3 FROM secret_scan_alerts a
		 WHERE a.id = s.alert_id AND a.repo_id = $1 AND s.list_id IS NULL AND (s.commit_sha = ANY($2)
		   OR (SELECT BOOL_AND(e.ref IN (SELECT 'refs/heads/' || n FROM unnest($4::text[]) n))
		       FROM secret_scan_events e WHERE e.alert_id = s.alert_id AND e.commit_sha = s.commit_sha AND e.ref <> ''))`,
		repoID, notNilNames(commits), listID, branches); err != nil {
		return 0, nil, fmt.Errorf("make private, secret locations: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE secret_scan_events s SET list_id = $3 FROM secret_scan_alerts a
		 WHERE a.id = s.alert_id AND a.repo_id = $1 AND s.list_id IS NULL
		   AND (s.commit_sha = ANY($2) OR s.ref IN (SELECT 'refs/heads/' || n FROM unnest($4::text[]) n))`,
		repoID, notNilNames(commits), listID, branches); err != nil {
		return 0, nil, fmt.Errorf("make private, secret events: %w", err)
	}
	// A merged pull request into a branch still shows commits of it. One merged from it shows what its base shows. One that
	// is on a list was hidden with an earlier branch of the name, and stays with the people of that one.
	rows, err := tx.QueryContext(ctx,
		`WITH locked AS (`+pullsByID(`repo_id = $1 AND (base_branch = ANY($2) OR state <> 'merged' AND head_branch = ANY($2) AND `+headIsHere("pull_requests")+`)`)+`
		 ), hidden AS (
		     UPDATE pull_requests pr
		     SET head_list_id = CASE WHEN state <> 'merged' AND head_branch = ANY($2) AND `+headIsHere("pr")+` THEN COALESCE(head_list_id, $3) ELSE head_list_id END,
		         base_list_id = CASE WHEN base_branch = ANY($2) THEN COALESCE(base_list_id, $3) ELSE base_list_id END, auto_merge_publish_to = NULL
		     FROM locked WHERE pr.id = locked.id
		     RETURNING number, author_id, state
		 ), events_of_pulls AS (
		     DELETE FROM events e USING hidden h
		     WHERE e.repo_id = $1 AND e.payload->>'number' = h.number::text
		       AND (e.event_type IN ('pr_opened', 'pr_merged', 'pr_closed') OR e.event_type = 'comment' AND e.payload->>'kind' = 'pull')
		 ), pushes AS (
		     DELETE FROM events WHERE repo_id = $1 AND event_type = 'push' AND payload->>'branch' = ANY($2)
		 )
		 SELECT DISTINCT author_id FROM hidden WHERE state = 'open' ORDER BY author_id`, repoID, branches, listID)
	if err != nil {
		return 0, nil, fmt.Errorf("make private, pull requests: %w", err)
	}
	authors, err := scanIDs(rows)
	if err != nil {
		return 0, nil, fmt.Errorf("make private, pull requests: %w", err)
	}
	if err := takeBackQueueConsent(ctx, tx, listID, branches); err != nil {
		return 0, nil, err
	}
	return listID, authors, tx.Commit()
}
