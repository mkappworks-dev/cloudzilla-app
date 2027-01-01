package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrTransferNotFound = errors.New("repository transfer not found or expired")

// Expired rows are never swept: they read as gone, and the next transfer of
// the repo replaces them.
const pendingTransferSelect = `SELECT t.id, t.repo_id, r.owner_name, r.name, r.description, r.private,
	        t.requester_id, rq.username, t.recipient_id, rc.username, t.by_admin, t.expires_at, t.created_at
	   FROM repo_transfers t
	   JOIN repositories r ON r.id = t.repo_id AND r.deleted_at IS NULL
	   JOIN users rq ON rq.id = t.requester_id
	   JOIN users rc ON rc.id = t.recipient_id
	  WHERE t.expires_at > NOW()`

type RepoTransferStore struct {
	db *sql.DB
}

func NewRepoTransferStore(db *sql.DB) *RepoTransferStore {
	return &RepoTransferStore{db: db}
}

// Like UpdateOwner, refuses with ErrRepoChanged unless the repo is still live under ownerName, the owner it was read with.
func (s *RepoTransferStore) Create(ctx context.Context, t *model.RepoTransfer, ownerName string) error {
	return retryDeadlock(func() error { return s.create(ctx, t, ownerName) })
}

func (s *RepoTransferStore) create(ctx context.Context, t *model.RepoTransfer, ownerName string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("repo transfer create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM repo_transfers WHERE repo_id = $1`, t.RepoID); err != nil {
		return fmt.Errorf("repo transfer replace: %w", err)
	}
	err = tx.QueryRowContext(ctx,
		`INSERT INTO repo_transfers (repo_id, requester_id, recipient_id, expires_at, by_admin)
		 SELECT id, $2, $3, $4, $6 FROM repositories WHERE id = $1 AND owner_name = $5 AND deleted_at IS NULL
		 RETURNING id, created_at`,
		t.RepoID, t.RequesterID, t.RecipientID, t.ExpiresAt, ownerName, t.ByAdmin,
	).Scan(&t.ID, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRepoChanged
	}
	if err != nil {
		return fmt.Errorf("repo transfer create: %w", err)
	}
	return tx.Commit()
}

func (s *RepoTransferStore) GetPending(ctx context.Context, id int64) (*model.RepoTransfer, error) {
	return s.getOne(ctx, pendingTransferSelect+` AND t.id = $1`, id)
}

func (s *RepoTransferStore) GetPendingByRepo(ctx context.Context, repoID int64) (*model.RepoTransfer, error) {
	return s.getOne(ctx, pendingTransferSelect+` AND t.repo_id = $1`, repoID)
}

func (s *RepoTransferStore) ListPendingForRecipient(ctx context.Context, userID int64) ([]model.RepoTransfer, error) {
	rows, err := s.db.QueryContext(ctx, pendingTransferSelect+` AND t.recipient_id = $1 ORDER BY t.created_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("repo transfer list for recipient: %w", err)
	}
	defer rows.Close()
	var out []model.RepoTransfer
	for rows.Next() {
		t, err := scanRepoTransfer(rows)
		if err != nil {
			return nil, fmt.Errorf("repo transfer list for recipient: %w", err)
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *RepoTransferStore) Delete(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM repo_transfers WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("repo transfer delete: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("repo transfer delete rows affected: %w", err)
	} else if n == 0 {
		return ErrTransferNotFound
	}
	return nil
}

// One transaction, so a transfer cancelled, declined or expired meanwhile moves nothing.
func (s *RepoTransferStore) Accept(ctx context.Context, id, recipientID int64, oldOwnerName, repoName, newOwnerName string, move moveDirs) error {
	return retryDeadlockUntilMoved(move, func(move moveDirs) error {
		return s.accept(ctx, id, recipientID, oldOwnerName, repoName, newOwnerName, move)
	})
}

func (s *RepoTransferStore) accept(ctx context.Context, id, recipientID int64, oldOwnerName, repoName, newOwnerName string, move moveDirs) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("repo transfer accept: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := requireNamedOwner(ctx, tx, recipientID, newOwnerName); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`SELECT 1 FROM repositories WHERE id = (SELECT repo_id FROM repo_transfers WHERE id = $1) FOR NO KEY UPDATE`, id); err != nil {
		return fmt.Errorf("repo transfer accept: %w", err)
	}
	var repoID int64
	err = tx.QueryRowContext(ctx,
		`DELETE FROM repo_transfers WHERE id = $1 AND recipient_id = $2 AND expires_at > NOW() RETURNING repo_id`,
		id, recipientID,
	).Scan(&repoID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTransferNotFound
	}
	if err != nil {
		return fmt.Errorf("repo transfer accept: %w", err)
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE repositories SET owner_id = $1, org_id = NULL, owner_name = $2, share_ci_sources = false, updated_at = NOW()
		 WHERE id = $3 AND owner_name = $4 AND name = $5 AND deleted_at IS NULL`,
		recipientID, newOwnerName, repoID, oldOwnerName, repoName,
	)
	if err != nil {
		return repoWriteErr("accept repo transfer", err)
	}
	if err := requireRow(res, "accept repo transfer"); err != nil {
		return err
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

func (s *RepoTransferStore) getOne(ctx context.Context, query string, arg int64) (*model.RepoTransfer, error) {
	t, err := scanRepoTransfer(s.db.QueryRowContext(ctx, query, arg))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTransferNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("repo transfer get: %w", err)
	}
	return t, nil
}

func scanRepoTransfer(row interface{ Scan(...any) error }) (*model.RepoTransfer, error) {
	t := &model.RepoTransfer{}
	err := row.Scan(&t.ID, &t.RepoID, &t.OwnerName, &t.RepoName, &t.Description, &t.Private,
		&t.RequesterID, &t.RequesterName, &t.RecipientID, &t.RecipientName, &t.ByAdmin, &t.ExpiresAt, &t.CreatedAt)
	if err != nil {
		return nil, err
	}
	return t, nil
}
