package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrIPAllowlistDuplicate = errors.New("ip allowlist: rule already exists")

// IPAllowlistCheck vets the enabled CIDRs a change would leave, inside the
// change's transaction; an error rolls the change back.
type IPAllowlistCheck func(enabled []string) error

// IPAllowlistStore provides database operations for the Instance's IP allowlist.
type IPAllowlistStore struct {
	db *sql.DB
}

func NewIPAllowlistStore(db *sql.DB) *IPAllowlistStore {
	return &IPAllowlistStore{db: db}
}

const ipAllowlistColumns = `id, cidr, label, enabled, created_at`

func scanIPAllowlistRule(sc interface{ Scan(...any) error }, r *model.IPAllowlistRule) error {
	return sc.Scan(&r.ID, &r.CIDR, &r.Label, &r.Enabled, &r.CreatedAt)
}

func (s *IPAllowlistStore) List(ctx context.Context) ([]model.IPAllowlistRule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+ipAllowlistColumns+` FROM ip_allowlists ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("ip allowlist list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var rules []model.IPAllowlistRule
	for rows.Next() {
		var r model.IPAllowlistRule
		if err := scanIPAllowlistRule(rows, &r); err != nil {
			return nil, fmt.Errorf("ip allowlist scan: %w", err)
		}
		rules = append(rules, r)
	}
	return rules, rows.Err()
}

func (s *IPAllowlistStore) EnabledCIDRs(ctx context.Context) ([]string, error) {
	return enabledCIDRs(ctx, s.db)
}

func enabledCIDRs(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}) ([]string, error) {
	rows, err := q.QueryContext(ctx, `SELECT cidr FROM ip_allowlists WHERE enabled ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("ip allowlist enabled: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var cidrs []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, fmt.Errorf("ip allowlist scan: %w", err)
		}
		cidrs = append(cidrs, c)
	}
	return cidrs, rows.Err()
}

// mutate runs change and then check in one transaction. The table lock makes
// concurrent changes take turns, so two of them can't each pass the check on a
// state the other is about to change.
func (s *IPAllowlistStore) mutate(ctx context.Context, check IPAllowlistCheck, change func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("ip allowlist begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `LOCK TABLE ip_allowlists IN EXCLUSIVE MODE`); err != nil {
		return fmt.Errorf("ip allowlist lock: %w", err)
	}
	if err := change(tx); err != nil {
		return err
	}
	if check != nil {
		cidrs, err := enabledCIDRs(ctx, tx)
		if err != nil {
			return err
		}
		if err := check(cidrs); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("ip allowlist commit: %w", err)
	}
	return nil
}

// Create inserts r, filling its ID and CreatedAt.
func (s *IPAllowlistStore) Create(ctx context.Context, r *model.IPAllowlistRule, check IPAllowlistCheck) error {
	return s.mutate(ctx, check, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx,
			`INSERT INTO ip_allowlists (cidr, label, enabled) VALUES ($1, $2, $3) RETURNING id, created_at`,
			r.CIDR, r.Label, r.Enabled,
		).Scan(&r.ID, &r.CreatedAt)
		if isUniqueViolation(err) {
			return ErrIPAllowlistDuplicate
		}
		if err != nil {
			return fmt.Errorf("ip allowlist create: %w", err)
		}
		return nil
	})
}

// SetEnabled returns sql.ErrNoRows when no rule has id.
func (s *IPAllowlistStore) SetEnabled(ctx context.Context, id int64, enabled bool, check IPAllowlistCheck) (*model.IPAllowlistRule, error) {
	var r model.IPAllowlistRule
	err := s.mutate(ctx, check, func(tx *sql.Tx) error {
		return scanIPAllowlistRule(tx.QueryRowContext(ctx,
			`UPDATE ip_allowlists SET enabled = $2 WHERE id = $1 RETURNING `+ipAllowlistColumns, id, enabled), &r)
	})
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// Delete returns sql.ErrNoRows when no rule has id.
func (s *IPAllowlistStore) Delete(ctx context.Context, id int64, check IPAllowlistCheck) (*model.IPAllowlistRule, error) {
	var r model.IPAllowlistRule
	err := s.mutate(ctx, check, func(tx *sql.Tx) error {
		return scanIPAllowlistRule(tx.QueryRowContext(ctx,
			`DELETE FROM ip_allowlists WHERE id = $1 RETURNING `+ipAllowlistColumns, id), &r)
	})
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// DisableAll disables every enabled rule and returns them.
func (s *IPAllowlistStore) DisableAll(ctx context.Context) ([]model.IPAllowlistRule, error) {
	var rules []model.IPAllowlistRule
	err := s.mutate(ctx, nil, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx,
			`UPDATE ip_allowlists SET enabled = FALSE WHERE enabled RETURNING `+ipAllowlistColumns)
		if err != nil {
			return fmt.Errorf("ip allowlist disable all: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var r model.IPAllowlistRule
			if err := scanIPAllowlistRule(rows, &r); err != nil {
				return fmt.Errorf("ip allowlist scan: %w", err)
			}
			rules = append(rules, r)
		}
		return rows.Err()
	})
	return rules, err
}
