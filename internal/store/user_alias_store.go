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

var (
	ErrUserRenamed    = errors.New("the account was renamed meanwhile")
	ErrTooManyHeld    = errors.New("too many held names")
	ErrNameNotHeld    = errors.New("no such held name")
	ErrUserNotRenamed = errors.New("this account can't be renamed")
)

// UserRename is one rename. MaxHeld 0 means no limit.
type UserRename struct {
	UserID   int64
	Old, New string
	Hold     time.Duration
	MaxHeld  int
}

// Usernames copied into rows that no user id in ghostReassignments covers. The audit log is left out on purpose: it
// keeps the name of the time.
var renamedNameColumns = []struct{ table, idCol, nameCol string }{
	{"events", "actor_id", "actor_name"},
	{"gists", "owner_id", "owner_name"},
}

func (s *UserStore) Rename(ctx context.Context, r UserRename, dirs OwnerDirs) error {
	err := moveOwner(ctx, s.db, r.Old, r.New, dirs, func(tx *sql.Tx) error { return renameUser(ctx, tx, r) })
	if errors.Is(err, errOwnerMoveTargetTaken) {
		return ErrUsernameTaken
	}
	return err
}

func renameUser(ctx context.Context, tx *sql.Tx, r UserRename) error {
	var current string
	var createdAt time.Time
	err := tx.QueryRowContext(ctx,
		`SELECT username, created_at FROM users WHERE id = $1 AND `+notBuiltIn+` FOR UPDATE`, r.UserID).Scan(&current, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrUserNotRenamed
	}
	if err != nil {
		return fmt.Errorf("user rename lock: %w", err)
	}
	if current != r.Old {
		return ErrUserRenamed
	}
	// The trigger drops the user's own alias of the new name, so it must run before the held names are counted.
	if _, err := tx.ExecContext(ctx, `UPDATE users SET username = $2, updated_at = NOW() WHERE id = $1`, r.UserID, r.New); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrUsernameTaken
		}
		return fmt.Errorf("user rename: %w", err)
	}
	if !strings.EqualFold(r.Old, r.New) {
		if err := holdName(ctx, tx, r); err != nil {
			return err
		}
	}
	if err := renameOwnerText(ctx, tx, "owner_id", r.UserID, r.Old, r.New); err != nil {
		return err
	}
	for _, c := range append(renamedNameColumns, ghostReassignments...) {
		if c.nameCol == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			`UPDATE `+c.table+` SET `+c.nameCol+` = $2 WHERE `+c.idCol+` = $1 AND `+c.nameCol+` = $3`,
			r.UserID, r.New, r.Old,
		); err != nil {
			return fmt.Errorf("user rename %s.%s: %w", c.table, c.nameCol, err)
		}
	}
	// This name has no user id beside it. Rows from before the account belong to an earlier holder of the name.
	if _, err := tx.ExecContext(ctx,
		`UPDATE pull_reviews SET dismissed_by_name = $1 WHERE dismissed_by_name = $2 AND dismissed_at >= $3`, r.New, r.Old, createdAt,
	); err != nil {
		return fmt.Errorf("user rename dismissals: %w", err)
	}
	return nil
}

func holdName(ctx context.Context, tx *sql.Tx, r UserRename) error {
	if r.MaxHeld > 0 {
		var held int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM user_aliases WHERE user_id = $1 AND held_until > NOW()`, r.UserID).Scan(&held); err != nil {
			return fmt.Errorf("user rename count held: %w", err)
		}
		if held >= r.MaxHeld {
			return ErrTooManyHeld
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO user_aliases (user_id, name, held_until) VALUES ($1, $2, NOW() + $3 * INTERVAL '1 second')
		 ON CONFLICT (lower(name)) DO UPDATE SET user_id = EXCLUDED.user_id, name = EXCLUDED.name, held_until = EXCLUDED.held_until,
		   redirects = TRUE, created_at = NOW()`,
		r.UserID, r.Old, r.Hold.Seconds(),
	); err != nil {
		return fmt.Errorf("user rename alias: %w", err)
	}
	return nil
}

// RenameBlockers reports work that holds the account's directory by its old path.
func (s *UserStore) RenameBlockers(ctx context.Context, userID int64) (syncing, importing bool, err error) {
	err = s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM repo_mirrors m JOIN repositories r ON r.id = m.repo_id
		                 WHERE r.owner_id = $1 AND m.lease_until >= NOW()),
		        EXISTS (SELECT 1 FROM imports WHERE owner_id = $1 AND `+importUnfinished+`)`, userID).Scan(&syncing, &importing)
	if err != nil {
		return false, false, fmt.Errorf("user rename blockers: %w", err)
	}
	return syncing, importing, nil
}

// OwnerNameTakenFor is OwnerNameTaken, except that the user's own held name is free to them.
func (s *UserStore) OwnerNameTakenFor(ctx context.Context, userID int64, name string) (bool, error) {
	var taken bool
	if err := s.db.QueryRowContext(ctx,
		`SELECT `+ownerNameTakenCond+` AND NOT EXISTS (SELECT 1 FROM user_aliases WHERE lower(name) = lower($1) AND user_id = $2)`,
		name, userID).Scan(&taken); err != nil {
		return false, fmt.Errorf("owner name taken: %w", err)
	}
	return taken, nil
}

func (s *UserStore) ResolveAlias(ctx context.Context, name string) (*model.User, error) {
	u, err := s.queryUser(ctx, `WHERE id = (SELECT user_id FROM user_aliases WHERE lower(name) = lower($1) AND redirects)`, name)
	if err != nil {
		return nil, fmt.Errorf("user alias resolve: %w", err)
	}
	return u, nil
}

// GetManyByNamedUsers finds the users that names in a file or a comment mean, following a former name while it
// redirects. Keys are the names as given; a name that means nobody is left out.
func (s *UserStore) GetManyByNamedUsers(ctx context.Context, names []string) (map[string]model.User, error) {
	users, err := s.GetManyByUsernames(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make(map[string]model.User, len(names))
	for _, u := range users {
		out[u.Username] = u
	}
	for _, name := range names {
		if _, ok := out[name]; ok {
			continue
		}
		u, err := s.ResolveAlias(ctx, name)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[name] = *u
	}
	return out, nil
}

const formerNameColumns = `name, held_until, held_until > NOW(), redirects, user_id IS NULL`

// ListFormerNames leaves out names that are neither held nor redirecting: they are free, whoever had them.
func (s *UserStore) ListFormerNames(ctx context.Context, userID int64) ([]model.FormerName, error) {
	return s.listFormerNames(ctx, `WHERE user_id = $1 AND (redirects OR held_until > NOW()) ORDER BY created_at DESC, id DESC`, userID)
}

func (s *UserStore) ListOrphanedHolds(ctx context.Context) ([]model.FormerName, error) {
	return s.listFormerNames(ctx, `WHERE user_id IS NULL AND held_until > NOW() ORDER BY lower(name)`)
}

func (s *UserStore) listFormerNames(ctx context.Context, where string, args ...any) ([]model.FormerName, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+formerNameColumns+` FROM user_aliases `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("list former names: %w", err)
	}
	defer rows.Close()
	var out []model.FormerName
	for rows.Next() {
		var n model.FormerName
		if err := rows.Scan(&n.Name, &n.HeldUntil, &n.Held, &n.Redirects, &n.Orphaned); err != nil {
			return nil, fmt.Errorf("list former names: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *UserStore) StopNameRedirect(ctx context.Context, userID int64, name string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE user_aliases SET redirects = FALSE WHERE user_id = $1 AND lower(name) = lower($2)`, userID, name)
	if err != nil {
		return fmt.Errorf("stop name redirect: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("stop name redirect: %w", err)
	} else if n == 0 {
		return ErrNameNotHeld
	}
	return nil
}

// ReleaseName frees a former name. userID 0 releases it whoever holds it. The user it belonged to is returned, 0 when
// their account is gone.
func (s *UserStore) ReleaseName(ctx context.Context, userID int64, name string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("release name: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var holder sql.NullInt64
	err = tx.QueryRowContext(ctx,
		`DELETE FROM user_aliases WHERE lower(name) = lower($1) AND ($2 = 0 OR user_id = $2) RETURNING user_id`, name, userID).Scan(&holder)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNameNotHeld
	}
	if err != nil {
		return 0, fmt.Errorf("release name: %w", err)
	}
	// Aliases to repositories that moved to someone else stay until the name is taken.
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM repo_aliases WHERE lower(owner_name) = lower($1) AND repo_id IN (SELECT id FROM repositories WHERE owner_id = $2)`,
		name, holder); err != nil {
		return 0, fmt.Errorf("release name aliases: %w", err)
	}
	return holder.Int64, tx.Commit()
}

// RenamedNameColumns lists, as table.column, every copy of a username that a rename rewrites.
func RenamedNameColumns() map[string]bool {
	out := map[string]bool{
		"users.username": true, "repositories.owner_name": true, "events.owner_name": true, "notifications.owner_name": true,
		"imports.owner_name": true, "pull_reviews.dismissed_by_name": true,
	}
	for _, c := range append(renamedNameColumns, ghostReassignments...) {
		if c.nameCol != "" {
			out[c.table+"."+c.nameCol] = true
		}
	}
	return out
}
