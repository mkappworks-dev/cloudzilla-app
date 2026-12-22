package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

// ErrStackChanged means the chain, or a pull request joining it, changed after the caller read it.
var ErrStackChanged = errors.New("the stack changed meanwhile")

// StackAppend is a pull request to put on top of a chain.
type StackAppend struct {
	PullID  int64
	BaseSHA string
}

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
		        COALESCE(head_sha, ''), stack_position, stack_base_sha, needs_restack, restack_reason
		 FROM pull_requests WHERE stack_id = $1 ORDER BY stack_position`, id)
	if err != nil {
		return nil, fmt.Errorf("stack members: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		pr := model.PullRequest{StackID: &st.ID}
		if err := rows.Scan(&pr.ID, &pr.RepoID, &pr.Number, &pr.AuthorID, &pr.Title, &pr.State, &pr.IsDraft,
			&pr.HeadBranch, &pr.BaseBranch, &pr.HeadSHA, &pr.StackPosition, &pr.StackBaseSHA,
			&pr.NeedsRestack, &pr.RestackReason); err != nil {
			return nil, fmt.Errorf("stack member scan: %w", err)
		}
		st.Members = append(st.Members, pr)
	}
	return st, rows.Err()
}

// Create makes a new Stack of prs, Bottom first.
func (s *StackStore) Create(ctx context.Context, repoID int64, prs []StackAppend) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("stack create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var id int64
	if err := tx.QueryRowContext(ctx, `INSERT INTO pull_stacks (repo_id) VALUES ($1) RETURNING id`, repoID).Scan(&id); err != nil {
		return 0, fmt.Errorf("stack create: %w", err)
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
	if err := appendMembers(ctx, tx, stackID, position, prs); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("stack append: %w", err)
	}
	return nil
}

func appendMembers(ctx context.Context, tx *sql.Tx, stackID int64, position int, prs []StackAppend) error {
	for i, p := range prs {
		res, err := tx.ExecContext(ctx,
			`UPDATE pull_requests
			 SET stack_id = $2, stack_position = $3, stack_base_sha = $4, needs_restack = FALSE, restack_reason = ''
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
