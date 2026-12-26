package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgconn"
)

// ErrOwnerMoveInterrupted: another instance started up and cleared the journal while this rename waited.
var ErrOwnerMoveInterrupted = errors.New("the rename was interrupted; try again")

var errOwnerMoveTargetTaken = errors.New("another rename to this name is running")

const ownerMoveLock = `SELECT pg_advisory_xact_lock(hashtext('owner_move'), 0)`

// OwnerDirs moves an owner's directory to its new name and back.
type OwnerDirs struct {
	Move func() error
	Undo func()
}

// moveOwner runs update and then the directory move in one transaction. The journal row is committed ahead of the move
// and deleted by that transaction, so after a crash its presence alone says that the rename never happened. The lock
// keeps RepairOwnerMoves of a starting instance off a rename in progress.
func moveOwner(ctx context.Context, db *sql.DB, from, to string, dirs OwnerDirs, update func(*sql.Tx) error) error {
	var journalID int64
	if err := db.QueryRowContext(ctx,
		`INSERT INTO owner_moves (from_name, to_name) VALUES ($1, $2) RETURNING id`, from, to,
	).Scan(&journalID); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return errOwnerMoveTargetTaken
		}
		return fmt.Errorf("owner move journal: %w", err)
	}
	clean := context.WithoutCancel(ctx)
	dropJournal := func() {
		if _, err := db.ExecContext(clean, `DELETE FROM owner_moves WHERE id = $1`, journalID); err != nil {
			slog.Error("drop owner move journal", "from", from, "to", to, "error", err)
		}
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		dropJournal()
		return fmt.Errorf("owner move: %w", err)
	}
	fail := func(err error) error {
		_ = tx.Rollback()
		dropJournal()
		return err
	}
	if _, err := tx.ExecContext(ctx, ownerMoveLock); err != nil {
		return fail(fmt.Errorf("owner move lock: %w", err))
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM owner_moves WHERE id = $1`, journalID)
	if err != nil {
		return fail(fmt.Errorf("owner move journal: %w", err))
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return fail(errors.Join(ErrOwnerMoveInterrupted, err))
	}
	if err := update(tx); err != nil {
		return fail(err)
	}
	if err := dirs.Move(); err != nil {
		return fail(err)
	}
	commitErr := tx.Commit()
	if commitErr == nil {
		return nil
	}

	// A lost connection doesn't say whether the commit went through; the journal row does.
	var pending bool
	if err := db.QueryRowContext(clean, `SELECT EXISTS (SELECT 1 FROM owner_moves WHERE id = $1)`, journalID).Scan(&pending); err != nil {
		return fmt.Errorf("owner move commit, outcome unknown until the next start: %w", errors.Join(commitErr, err))
	}
	if !pending {
		return nil
	}
	dirs.Undo()
	dropJournal()
	return fmt.Errorf("owner move commit: %w", commitErr)
}

// RepairOwnerMoves hands putBack every move whose rename never committed. A move that can't be put back keeps its row
// for the next start.
func (s *RepoStore) RepairOwnerMoves(ctx context.Context, putBack func(from, to string) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("repair owner moves: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, ownerMoveLock); err != nil {
		return fmt.Errorf("repair owner moves lock: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, from_name, to_name FROM owner_moves ORDER BY id DESC`)
	if err != nil {
		return fmt.Errorf("repair owner moves: %w", err)
	}
	type move struct {
		id       int64
		from, to string
	}
	var moves []move
	for rows.Next() {
		var m move
		if err := rows.Scan(&m.id, &m.from, &m.to); err != nil {
			rows.Close()
			return fmt.Errorf("repair owner moves scan: %w", err)
		}
		moves = append(moves, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return fmt.Errorf("repair owner moves: %w", err)
	}
	for _, m := range moves {
		// When somebody holds the target, the directory there is theirs. A case-only rename meets its own account here.
		var held bool
		if err := tx.QueryRowContext(ctx,
			`SELECT lower($1) <> lower($2) AND (EXISTS (SELECT 1 FROM users WHERE lower(username) = lower($1))
			     OR EXISTS (SELECT 1 FROM organizations WHERE lower(name) = lower($1)))`, m.to, m.from).Scan(&held); err != nil {
			return fmt.Errorf("repair owner moves: %w", err)
		}
		if !held {
			if err := putBack(m.from, m.to); err != nil {
				slog.Error("put back owner directory", "from", m.from, "to", m.to, "error", err)
				continue
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM owner_moves WHERE id = $1`, m.id); err != nil {
			return fmt.Errorf("repair owner moves: %w", err)
		}
		slog.Warn("cleared an interrupted owner rename", "from", m.from, "to", m.to, "undone", !held)
	}
	return tx.Commit()
}

// renameOwnerText rewrites the owner in text copied onto the owner's repositories' rows. column is org_id or owner_id.
func renameOwnerText(ctx context.Context, tx *sql.Tx, column string, id int64, oldName, newName string) error {
	repos := `(SELECT id FROM repositories WHERE ` + column + ` = $1)`
	if _, err := tx.ExecContext(ctx, `UPDATE repositories SET owner_name = $2 WHERE `+column+` = $1`, id, newName); err != nil {
		return fmt.Errorf("owner rename repos: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE events SET owner_name = $2 WHERE repo_id IN `+repos+` AND owner_name <> $2`, id, newName,
	); err != nil {
		return fmt.Errorf("owner rename events: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE notifications SET owner_name = $2,
		        subject_url = CASE WHEN left(subject_url, length($3::text) + 1) = $3::text || '/'
		                           THEN '/' || $2::text || substr(subject_url, length($3::text) + 1)
		                           ELSE subject_url END
		 WHERE repo_id IN `+repos, id, newName, "/"+oldName,
	); err != nil {
		return fmt.Errorf("owner rename notifications: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE imports SET owner_name = $2 WHERE `+column+` = $1`, id, newName); err != nil {
		return fmt.Errorf("owner rename imports: %w", err)
	}
	return nil
}
