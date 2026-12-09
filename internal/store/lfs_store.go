package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// LFSStore persists LFS objects and the links that let a repository read them.
type LFSStore struct{ db *sql.DB }

func NewLFSStore(db *sql.DB) *LFSStore { return &LFSStore{db: db} }

// LinkedSizes returns the size of each of oids that repoID links.
func (s *LFSStore) LinkedSizes(ctx context.Context, repoID int64, oids []string) (map[string]int64, error) {
	out := make(map[string]int64, len(oids))
	if len(oids) == 0 {
		return out, nil
	}
	args := []any{repoID}
	params := make([]string, len(oids))
	for i, oid := range oids {
		args = append(args, oid)
		params[i] = "$" + strconv.Itoa(len(args))
	}
	rows, err := s.db.QueryContext(ctx, `SELECT b.oid, b.size FROM lfs_objects o JOIN lfs_blobs b ON b.oid = o.oid
		WHERE o.repo_id = $1 AND o.oid IN (`+strings.Join(params, ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("linked lfs objects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var oid string
		var size int64
		if err := rows.Scan(&oid, &size); err != nil {
			return nil, fmt.Errorf("scan lfs object: %w", err)
		}
		out[oid] = size
	}
	return out, rows.Err()
}

// lfsOwnedBy matches the live repositories of the org $2, or of the user $1 when $2 is 0.
const lfsOwnedBy = `r.deleted_at IS NULL AND CASE WHEN $2::bigint <> 0 THEN r.org_id = $2 ELSE r.owner_id = $1 END`

// OwnerBytes totals the distinct objects the owner's live repositories link.
func (s *LFSStore) OwnerBytes(ctx context.Context, userID, orgID int64) (int64, error) {
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(b.size), 0) FROM lfs_blobs b WHERE b.oid IN (
		SELECT o.oid FROM lfs_objects o JOIN repositories r ON r.id = o.repo_id WHERE `+lfsOwnedBy+`)`, userID, orgID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("owner lfs usage: %w", err)
	}
	return n, nil
}

// OwnerLinked reports which of oids already count against the owner.
func (s *LFSStore) OwnerLinked(ctx context.Context, userID, orgID int64, oids []string) (map[string]bool, error) {
	out := make(map[string]bool, len(oids))
	if len(oids) == 0 {
		return out, nil
	}
	args := []any{userID, orgID}
	params := make([]string, len(oids))
	for i, oid := range oids {
		args = append(args, oid)
		params[i] = "$" + strconv.Itoa(len(args))
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT o.oid FROM lfs_objects o JOIN repositories r ON r.id = o.repo_id
		WHERE `+lfsOwnedBy+` AND o.oid IN (`+strings.Join(params, ",")+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("owner linked lfs objects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var oid string
		if err := rows.Scan(&oid); err != nil {
			return nil, fmt.Errorf("scan lfs oid: %w", err)
		}
		out[oid] = true
	}
	return out, rows.Err()
}

// LinkStored links an object that already has a row, reporting false when it has none. FOR SHARE makes it wait for a
// sweep that is deleting the row, which then reads as gone.
func (s *LFSStore) LinkStored(ctx context.Context, repoID int64, oid string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin link lfs object: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var held string
	err = tx.QueryRowContext(ctx, `SELECT oid FROM lfs_blobs WHERE oid = $1 FOR SHARE`, oid).Scan(&held)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock lfs object: %w", err)
	}
	if err := linkLFS(ctx, tx, repoID, oid); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// InsertAndLink records an object whose bytes are already stored and links it.
func (s *LFSStore) InsertAndLink(ctx context.Context, repoID int64, oid string, size int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin insert lfs object: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `INSERT INTO lfs_blobs (oid, size) VALUES ($1, $2) ON CONFLICT DO NOTHING`, oid, size); err != nil {
		return fmt.Errorf("insert lfs object: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM lfs_blobs WHERE oid = $1 FOR SHARE`, oid); err != nil {
		return fmt.Errorf("lock lfs object: %w", err)
	}
	if err := linkLFS(ctx, tx, repoID, oid); err != nil {
		return err
	}
	return tx.Commit()
}

func linkLFS(ctx context.Context, tx *sql.Tx, repoID int64, oid string) error {
	if _, err := tx.ExecContext(ctx, `INSERT INTO lfs_objects (repo_id, oid) VALUES ($1, $2) ON CONFLICT DO NOTHING`, repoID, oid); err != nil {
		return fmt.Errorf("link lfs object: %w", err)
	}
	// Only a stamped row is written, so concurrent links of a live object don't queue on its FOR SHARE lock.
	if _, err := tx.ExecContext(ctx, `UPDATE lfs_blobs SET unlinked_at = NULL WHERE oid = $1 AND unlinked_at IS NOT NULL`, oid); err != nil {
		return fmt.Errorf("clear unlinked_at: %w", err)
	}
	return nil
}
