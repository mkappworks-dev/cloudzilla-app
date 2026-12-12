package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// LFSStore persists LFS objects and the links that let a repository read them.
type LFSStore struct{ db *sql.DB }

func NewLFSStore(db *sql.DB) *LFSStore { return &LFSStore{db: db} }

// lfsParamBatch keeps an IN list under Postgres's limit of 65535 parameters.
const lfsParamBatch = 10000

// oidList renders oids as numbered parameters following args.
func oidList(args []any, oids []string) (string, []any) {
	params := make([]string, len(oids))
	for i, oid := range oids {
		args = append(args, oid)
		params[i] = "$" + strconv.Itoa(len(args))
	}
	return strings.Join(params, ","), args
}

// LinkedSizes returns the size of each of oids that repoID links.
func (s *LFSStore) LinkedSizes(ctx context.Context, repoID int64, oids []string) (map[string]int64, error) {
	out := make(map[string]int64, len(oids))
	for batch := range slices.Chunk(oids, lfsParamBatch) {
		in, args := oidList([]any{repoID}, batch)
		rows, err := s.db.QueryContext(ctx, `SELECT b.oid, b.size FROM lfs_objects o JOIN lfs_blobs b ON b.oid = o.oid
			WHERE o.repo_id = $1 AND o.oid IN (`+in+`)`, args...)
		if err != nil {
			return nil, fmt.Errorf("linked lfs objects: %w", err)
		}
		if err := scanSizes(rows, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanSizes(rows *sql.Rows, into map[string]int64) error {
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var oid string
		var size int64
		if err := rows.Scan(&oid, &size); err != nil {
			return fmt.Errorf("scan lfs object: %w", err)
		}
		into[oid] = size
	}
	return rows.Err()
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
	for batch := range slices.Chunk(oids, lfsParamBatch) {
		in, args := oidList([]any{userID, orgID}, batch)
		rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT o.oid FROM lfs_objects o
			JOIN repositories r ON r.id = o.repo_id WHERE `+lfsOwnedBy+` AND o.oid IN (`+in+`)`, args...)
		if err != nil {
			return nil, fmt.Errorf("owner linked lfs objects: %w", err)
		}
		if err := scanOIDs(rows, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanOIDs(rows *sql.Rows, into map[string]bool) error {
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var oid string
		if err := rows.Scan(&oid); err != nil {
			return fmt.Errorf("scan lfs oid: %w", err)
		}
		into[oid] = true
	}
	return rows.Err()
}

// LinkStored links an object that already has a row, reporting false when it has none.
func (s *LFSStore) LinkStored(ctx context.Context, repoID int64, oid string) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin link lfs object: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	held, err := holdLFS(ctx, tx, oid)
	if err != nil || !held {
		return false, err
	}
	if err := linkLFS(ctx, tx, repoID, oid); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// holdLFS clears a sweep's stamp and share-locks the row, reporting false when there is none. A sweep that is
// deleting the row makes it wait and then finds it gone. The stamp is cleared before the share lock because two
// linkers upgrading from FOR SHARE would deadlock, and only a stamped row is written so live objects don't queue.
func holdLFS(ctx context.Context, tx *sql.Tx, oid string) (bool, error) {
	if _, err := tx.ExecContext(ctx, `UPDATE lfs_blobs SET unlinked_at = NULL WHERE oid = $1 AND unlinked_at IS NOT NULL`, oid); err != nil {
		return false, fmt.Errorf("clear unlinked_at: %w", err)
	}
	var held string
	err := tx.QueryRowContext(ctx, `SELECT oid FROM lfs_blobs WHERE oid = $1 FOR SHARE`, oid).Scan(&held)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock lfs object: %w", err)
	}
	return true, nil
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
	if _, err := holdLFS(ctx, tx, oid); err != nil {
		return err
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
	return nil
}

// MarkUnlinked stamps up to limit objects that have no link and no stamp yet, and reports how many.
func (s *LFSStore) MarkUnlinked(ctx context.Context, now time.Time, limit int) (int, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE lfs_blobs SET unlinked_at = $1 WHERE oid IN (
		SELECT b.oid FROM lfs_blobs b WHERE b.unlinked_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM lfs_objects o WHERE o.oid = b.oid) LIMIT $2)`, now, limit)
	if err != nil {
		return 0, fmt.Errorf("mark unlinked lfs objects: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// UnlinkedAfter lists up to limit oids above after whose last link went before cutoff.
func (s *LFSStore) UnlinkedAfter(ctx context.Context, cutoff time.Time, after string, limit int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT oid FROM lfs_blobs
		WHERE unlinked_at IS NOT NULL AND unlinked_at <= $1 AND oid > $2 ORDER BY oid LIMIT $3`, cutoff, after, limit)
	if err != nil {
		return nil, fmt.Errorf("list unlinked lfs objects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var oid string
		if err := rows.Scan(&oid); err != nil {
			return nil, fmt.Errorf("scan lfs oid: %w", err)
		}
		out = append(out, oid)
	}
	return out, rows.Err()
}

// Reap deletes the object's bytes through deleteObject and then its row, in one transaction holding the row lock, so
// a concurrent LinkStored waits and then finds no row. A locked or relinked object is left alone, and a failed
// deleteObject rolls the row back.
func (s *LFSStore) Reap(ctx context.Context, oid string, cutoff time.Time, deleteObject func(context.Context) error) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("begin reap lfs object: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var held string
	err = tx.QueryRowContext(ctx, `SELECT oid FROM lfs_blobs
		WHERE oid = $1 AND unlinked_at IS NOT NULL AND unlinked_at <= $2 FOR UPDATE SKIP LOCKED`, oid, cutoff).Scan(&held)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock lfs object: %w", err)
	}
	var linked bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM lfs_objects WHERE oid = $1)`, oid).Scan(&linked); err != nil {
		return false, fmt.Errorf("recheck lfs links: %w", err)
	}
	if linked {
		if _, err := tx.ExecContext(ctx, `UPDATE lfs_blobs SET unlinked_at = NULL WHERE oid = $1`, oid); err != nil {
			return false, fmt.Errorf("clear unlinked_at: %w", err)
		}
		return false, tx.Commit()
	}
	if err := deleteObject(ctx); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM lfs_blobs WHERE oid = $1`, oid); err != nil {
		return false, fmt.Errorf("delete lfs row: %w", err)
	}
	return true, tx.Commit()
}

// AllLinked returns the size of every object repoID links.
func (s *LFSStore) AllLinked(ctx context.Context, repoID int64) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT b.oid, b.size FROM lfs_objects o JOIN lfs_blobs b ON b.oid = o.oid
		WHERE o.repo_id = $1`, repoID)
	if err != nil {
		return nil, fmt.Errorf("list linked lfs objects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int64{}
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

// CopyLinks gives toRepo every object fromRepo links, for a copy of fromRepo.
func (s *LFSStore) CopyLinks(ctx context.Context, fromRepo, toRepo int64) error {
	if _, err := s.db.ExecContext(ctx, `INSERT INTO lfs_objects (repo_id, oid)
		SELECT $2, oid FROM lfs_objects WHERE repo_id = $1 ON CONFLICT DO NOTHING`, fromRepo, toRepo); err != nil {
		return fmt.Errorf("copy lfs links: %w", err)
	}
	return nil
}

// TouchLinked stamps repoID's links to oids as referenced now and reports which exist. Verifying and stamping in one
// statement means a prune either sees the new stamp or has already removed the link, which the caller then sees as
// missing.
func (s *LFSStore) TouchLinked(ctx context.Context, repoID int64, oids []string) (map[string]bool, error) {
	out := make(map[string]bool, len(oids))
	for batch := range slices.Chunk(oids, lfsParamBatch) {
		in, args := oidList([]any{repoID}, batch)
		rows, err := s.db.QueryContext(ctx, `UPDATE lfs_objects SET last_referenced_at = NOW() WHERE repo_id = $1 AND oid IN (`+in+`) RETURNING oid`, args...)
		if err != nil {
			return nil, fmt.Errorf("touch lfs links: %w", err)
		}
		if err := scanOIDs(rows, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// LinkedBefore lists the oids repoID has linked, and no push has referenced since, before cutoff.
func (s *LFSStore) LinkedBefore(ctx context.Context, repoID int64, cutoff time.Time) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT oid FROM lfs_objects WHERE repo_id = $1 AND GREATEST(created_at, last_referenced_at) < $2 ORDER BY oid`, repoID, cutoff)
	if err != nil {
		return nil, fmt.Errorf("list old lfs links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var oid string
		if err := rows.Scan(&oid); err != nil {
			return nil, fmt.Errorf("scan lfs oid: %w", err)
		}
		out = append(out, oid)
	}
	return out, rows.Err()
}

// Unlink drops repoID's links to oids that are still older than cutoff, so one a push stamped after the caller listed
// it survives; the sweep deletes an object once nothing links it.
func (s *LFSStore) Unlink(ctx context.Context, repoID int64, oids []string, cutoff time.Time) error {
	for batch := range slices.Chunk(oids, lfsParamBatch) {
		in, args := oidList([]any{repoID, cutoff}, batch)
		if _, err := s.db.ExecContext(ctx, `DELETE FROM lfs_objects WHERE repo_id = $1 AND GREATEST(created_at, last_referenced_at) < $2 AND oid IN (`+in+`)`, args...); err != nil {
			return fmt.Errorf("unlink lfs objects: %w", err)
		}
	}
	return nil
}
