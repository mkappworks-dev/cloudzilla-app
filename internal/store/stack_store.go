package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ErrStackChanged means the chain, or a pull request joining it, changed after the caller read it.
var ErrStackChanged = errors.New("the stack changed meanwhile")

// StackAppend is a pull request to put on top of a chain.
type StackAppend struct {
	PullID  int64
	BaseSHA string
}

var retarget = `UPDATE pull_requests pr SET base_branch = $2, ` + followLists("pr.head_branch", "$2") + ` WHERE id = $1`

type StackStore struct {
	db *sql.DB
}

func NewStackStore(database *sql.DB) *StackStore {
	return &StackStore{db: database}
}

// Get returns the Stack with its members from the Bottom up, or sql.ErrNoRows.
func (s *StackStore) Get(ctx context.Context, id int64) (*model.Stack, error) {
	st := &model.Stack{ID: id}
	if err := s.db.QueryRowContext(ctx, `SELECT repo_id FROM pull_stacks WHERE id = $1`, id).Scan(&st.RepoID); err != nil {
		return nil, fmt.Errorf("stack get: %w", err)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, repo_id, number, author_id, title, state, is_draft, head_branch, base_branch,
		        COALESCE(head_sha, ''), stack_position, stack_base_sha, needs_restack, restack_reason, head_list_id, base_list_id
		 FROM pull_requests WHERE stack_id = $1 ORDER BY stack_position`, id)
	if err != nil {
		return nil, fmt.Errorf("stack members: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		pr := model.PullRequest{StackID: &st.ID, Lists: &model.PullLists{}}
		if err := rows.Scan(&pr.ID, &pr.RepoID, &pr.Number, &pr.AuthorID, &pr.Title, &pr.State, &pr.IsDraft,
			&pr.HeadBranch, &pr.BaseBranch, &pr.HeadSHA, &pr.StackPosition, &pr.StackBaseSHA,
			&pr.NeedsRestack, &pr.RestackReason, &pr.Lists.Head, &pr.Lists.Base); err != nil {
			return nil, fmt.Errorf("stack member scan: %w", err)
		}
		st.Members = append(st.Members, pr)
	}
	return st, rows.Err()
}

// lockAboveStack takes the locks that come before the Stack in DECISION(lock-order), for the pull requests that match.
func lockAboveStack(ctx context.Context, tx *sql.Tx, pulls string, args ...any) error {
	for _, lock := range []string{
		`SELECT 1 FROM users WHERE id IN (SELECT unnest(ARRAY[author_id, auto_merge_by]) FROM pull_requests WHERE ` + pulls + `) ORDER BY id FOR KEY SHARE`,
		`SELECT 1 FROM repositories WHERE id IN (SELECT repo_id FROM pull_requests WHERE ` + pulls + `) ORDER BY id FOR KEY SHARE`,
	} {
		if _, err := tx.ExecContext(ctx, lock, args...); err != nil {
			return fmt.Errorf("stack locks: %w", err)
		}
	}
	return nil
}

// lockMembers is stronger than pullsByID: a place in a Stack is a unique key, which Postgres locks FOR UPDATE to change.
func lockMembers(ctx context.Context, tx *sql.Tx, pulls string, args ...any) error {
	return lockRows(ctx, tx, "UPDATE", "pull_requests", pulls, args...)
}

func pullIDs(prs []StackAppend) []int64 {
	ids := make([]int64, len(prs))
	for i, p := range prs {
		ids[i] = p.PullID
	}
	return ids
}

// Create makes a new Stack of prs, Bottom first.
func (s *StackStore) Create(ctx context.Context, repoID int64, prs []StackAppend) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("stack create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockAboveStack(ctx, tx, `id = ANY($1)`, pullIDs(prs)); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO pull_stacks (repo_id) VALUES ($1) RETURNING id`, repoID).Scan(&id); err != nil {
		return 0, fmt.Errorf("stack create: %w", err)
	}
	if err := lockMembers(ctx, tx, `id = ANY($1)`, pullIDs(prs)); err != nil {
		return 0, err
	}
	if err := appendMembers(ctx, tx, id, 0, prs); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("stack create: %w", err)
	}
	return id, nil
}

// Append puts prs above topID, which must still be the Stack's top.
func (s *StackStore) Append(ctx context.Context, stackID, topID int64, prs []StackAppend) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("stack append: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockAboveStack(ctx, tx, `id = ANY($1)`, pullIDs(prs)); err != nil {
		return err
	}
	var locked int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM pull_stacks WHERE id = $1 FOR UPDATE`, stackID).Scan(&locked); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrStackChanged
		}
		return fmt.Errorf("stack append: %w", err)
	}
	var top int64
	var position int
	err = tx.QueryRowContext(ctx,
		`SELECT id, stack_position FROM pull_requests WHERE stack_id = $1 ORDER BY stack_position DESC LIMIT 1`, stackID,
	).Scan(&top, &position)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("stack append: %w", err)
	}
	if top != topID {
		return ErrStackChanged
	}
	if err := lockMembers(ctx, tx, `id = ANY($1)`, pullIDs(prs)); err != nil {
		return err
	}
	if err := appendMembers(ctx, tx, stackID, position, prs); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("stack append: %w", err)
	}
	return nil
}

// appendMembers keeps a Needs restack mark and the commit it was recorded with: joining a Stack resolves nothing. Above the
// Bottom it disarms auto-merge, which was armed for a merge into the pull request's own base, not where the Stack lands.
func appendMembers(ctx context.Context, tx *sql.Tx, stackID int64, position int, prs []StackAppend) error {
	for i, p := range prs {
		res, err := tx.ExecContext(ctx,
			`UPDATE pull_requests
			 SET stack_id = $2, stack_position = $3,
			     stack_base_sha      = CASE WHEN needs_restack THEN stack_base_sha ELSE $4 END,
			     auto_merge_enabled  = auto_merge_enabled AND $3 = 1,
			     auto_merge_strategy = CASE WHEN $3 = 1 THEN auto_merge_strategy END,
			     auto_merge_by       = CASE WHEN $3 = 1 THEN auto_merge_by END
			 WHERE id = $1 AND stack_id IS NULL AND state = 'open'`,
			p.PullID, stackID, position+i+1, p.BaseSHA)
		if err != nil {
			return fmt.Errorf("stack member: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("stack member: %w", err)
		}
		if n != 1 {
			return ErrStackChanged
		}
	}
	return nil
}

// Leave removes the pull requests in ids from the Stack and closes the gap they leave. A non-zero childID is moved to
// newBase in the same step, so no reader sees it based on a branch that left. A Stack left with one member is
// dissolved.
func (s *StackStore) Leave(ctx context.Context, stackID int64, ids []int64, childID int64, newBase string) (dissolved bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("stack leave: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockAboveStack(ctx, tx, `stack_id = $1 OR id = $2`, stackID, childID); err != nil {
		return false, err
	}
	var locked int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM pull_stacks WHERE id = $1 FOR UPDATE`, stackID).Scan(&locked); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrStackChanged
		}
		return false, fmt.Errorf("stack leave: %w", err)
	}
	if err := lockMembers(ctx, tx, `stack_id = $1 OR id = $2`, stackID, childID); err != nil {
		return false, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM pull_requests WHERE stack_id = $1 ORDER BY stack_position`, stackID)
	if err != nil {
		return false, fmt.Errorf("stack leave: %w", err)
	}
	staying, err := scanIDs(rows)
	if err != nil {
		return false, fmt.Errorf("stack leave: %w", err)
	}
	staying = slices.DeleteFunc(staying, func(id int64) bool { return slices.Contains(ids, id) })
	// Each row is updated once: a second update in the transaction checks all its foreign keys again, and those locks,
	// such as the milestone's, would come after the pull request's.
	if _, err := tx.ExecContext(ctx,
		`UPDATE pull_requests
		 SET stack_id = NULL, stack_position = NULL, stack_base_sha = '', needs_restack = FALSE, restack_reason = ''
		 WHERE stack_id = $1 AND id = ANY($2)`, stackID, ids); err != nil {
		return false, fmt.Errorf("stack leave: %w", err)
	}
	for i, id := range staying {
		place, args := `stack_position = $2`, []any{id, i + 1}
		if len(staying) == 1 {
			place, args = `stack_id = NULL, stack_position = NULL`, args[:1]
		}
		if id == childID {
			args = append(args, newBase)
			base := "$" + strconv.Itoa(len(args))
			place += `, base_branch = ` + base + `, ` + followLists("pr.head_branch", base)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE pull_requests pr SET `+place+` WHERE id = $1`, args...); err != nil {
			return false, fmt.Errorf("stack member: %w", err)
		}
	}
	if childID != 0 && !slices.Contains(staying, childID) {
		if _, err := tx.ExecContext(ctx, retarget, childID, newBase); err != nil {
			return false, fmt.Errorf("stack retarget: %w", err)
		}
	}
	if len(staying) < 2 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM pull_stacks WHERE id = $1`, stackID); err != nil {
			return false, fmt.Errorf("stack dissolve: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("stack leave: %w", err)
	}
	return len(staying) == 1, nil
}

// SetBase records the branch a member landed on, which for one above the Bottom was never its own base.
func (s *StackStore) SetBase(ctx context.Context, pullID int64, base string) error {
	_, err := s.db.ExecContext(ctx, retarget, pullID, base)
	return err
}

// SetRestacked records that a pull request sits on baseSHA, empty for one with no Parent.
func (s *StackStore) SetRestacked(ctx context.Context, pullID int64, baseSHA string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests SET stack_base_sha = $2, needs_restack = FALSE, restack_reason = '' WHERE id = $1`, pullID, baseSHA)
	return err
}

// SetNeedsRestack records why a pull request couldn't be restacked, and baseSHA, where its own commits start.
func (s *StackStore) SetNeedsRestack(ctx context.Context, pullID int64, baseSHA, reason string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE pull_requests SET stack_base_sha = $2, needs_restack = TRUE, restack_reason = $3 WHERE id = $1`, pullID, baseSHA, reason)
	return err
}

// Places returns the place of each pull request in ids that is in a Stack, counting only the members viewer sees.
func (s *StackStore) Places(ctx context.Context, ids []int64, viewer *int64) (map[int64]model.StackPlace, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := []any{viewerID(viewer)}
	params := make([]string, len(ids))
	for i, id := range ids {
		args = append(args, id)
		params[i] = "$" + strconv.Itoa(i+2)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, stack_id, number FROM pull_requests p
		 WHERE stack_id IN (SELECT stack_id FROM pull_requests WHERE id IN (`+strings.Join(params, ",")+`)) AND `+pullVisibleTo("p", "$1")+`
		 ORDER BY stack_id, stack_position`, args...)
	if err != nil {
		return nil, fmt.Errorf("stack places: %w", err)
	}
	defer rows.Close()
	numbers := map[int64][]int{}
	stackOf := map[int64]int64{}
	out := map[int64]model.StackPlace{}
	for rows.Next() {
		var id, stack int64
		var number int
		if err := rows.Scan(&id, &stack, &number); err != nil {
			return nil, fmt.Errorf("stack places scan: %w", err)
		}
		numbers[stack] = append(numbers[stack], number)
		stackOf[id] = stack
		out[id] = model.StackPlace{Position: len(numbers[stack])}
	}
	for id, p := range out {
		if p.Numbers = numbers[stackOf[id]]; len(p.Numbers) < 2 {
			delete(out, id)
			continue
		}
		out[id] = p
	}
	return out, rows.Err()
}

// HasMemberOn reports whether an open pull request in a Stack is based on branch.
func (s *StackStore) HasMemberOn(ctx context.Context, repoID int64, branch string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM pull_requests
		 WHERE repo_id = $1 AND base_branch = $2 AND state = 'open' AND stack_id IS NOT NULL)`, repoID, branch).Scan(&ok)
	return ok, err
}
