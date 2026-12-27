package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrBranchAlreadyPrivate = errors.New("branch is already private")

type InviteListStore struct {
	db *sql.DB
}

func NewInviteListStore(database *sql.DB) *InviteListStore {
	return &InviteListStore{db: database}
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

func (s *InviteListStore) AddMember(ctx context.Context, listID, userID, invitedBy int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO invite_list_members (list_id, user_id, invited_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		listID, userID, invitedBy)
	if err != nil {
		return fmt.Errorf("invite list add member: %w", err)
	}
	return nil
}

// AddBranch must run before the ref is written: a row without its ref hides nothing, a ref without its row is public.
func (s *InviteListStore) AddBranch(ctx context.Context, repoID int64, name string, listID int64, createdBy *int64) error {
	// One statement, so the repository is strict in the same instant that it has a private branch. An open pull request
	// can already name the branch, from before it was deleted or from before it ever existed.
	_, err := s.db.ExecContext(ctx,
		`WITH strict AS (
		     UPDATE repositories SET private_refs_since = NOW() WHERE id = $1 AND private_refs_since IS NULL
		 ), pulls AS (
		     UPDATE pull_requests pr
		     SET head_list_id = CASE WHEN head_branch = $2 AND `+headIsHere("pr")+` THEN $3 ELSE head_list_id END,
		         base_list_id = CASE WHEN base_branch = $2 THEN $3 ELSE base_list_id END
		     WHERE repo_id = $1 AND state = 'open' AND (head_branch = $2 OR base_branch = $2)
		 )
		 INSERT INTO private_branches (repo_id, name, list_id, created_by) VALUES ($1, $2, $3, $4)`,
		repoID, name, listID, createdBy)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrBranchAlreadyPrivate
	}
	if err != nil {
		return fmt.Errorf("private branch add: %w", err)
	}
	return nil
}

// RemoveBranch forgets a branch whose ref was never written. A deleted branch keeps its row: see BranchDeleted.
func (s *InviteListStore) RemoveBranch(ctx context.Context, repoID int64, name string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM private_branches WHERE repo_id = $1 AND name = $2 AND deleted_at IS NULL`, repoID, name); err != nil {
		return fmt.Errorf("private branch remove: %w", err)
	}
	return nil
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
		   AND NOT EXISTS (SELECT 1 FROM pull_requests p WHERE l.id IN (p.head_list_id, p.base_list_id))`, listID); err != nil {
		return fmt.Errorf("invite list delete unused: %w", err)
	}
	return nil
}

// Strict reports whether the repository ever had a private branch.
func (s *InviteListStore) Strict(ctx context.Context, repoID int64) (bool, error) {
	var strict bool
	err := s.db.QueryRowContext(ctx, `SELECT private_refs_since IS NOT NULL FROM repositories WHERE id = $1`, repoID).Scan(&strict)
	if err != nil {
		return false, fmt.Errorf("private refs state: %w", err)
	}
	return strict, nil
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

func headIsHere(pr string) string {
	return `(` + pr + `.head_repo_id = ` + pr + `.repo_id OR (` + pr + `.head_repo_id IS NULL AND ` + pr + `.head_repo_label = ''))`
}

// followLists puts pr on the lists of the branches it names. One that was hidden stays hidden: only a person reveals it.
func followLists(head, base string) string {
	return `head_list_id = COALESCE(CASE WHEN ` + headIsHere("pr") + ` THEN ` + liveListOf("pr.repo_id", head) + ` END, pr.head_list_id),
		base_list_id = COALESCE(` + liveListOf("pr.repo_id", base) + `, pr.base_list_id)`
}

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
