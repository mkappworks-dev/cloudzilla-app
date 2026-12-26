package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrSecretRuleNotFound = errors.New("secret scanning rule not found")
	ErrSecretRuleName     = errors.New("another rule has this name")
)

const secretRuleTryTTL = 30 * 24 * time.Hour

// A repoID of 0 is the instance.
type SecretRuleStore struct{ db *sql.DB }

func NewSecretRuleStore(db *sql.DB) *SecretRuleStore { return &SecretRuleStore{db: db} }

// SecretRuleTx reads and writes in one transaction that no other settings change runs alongside.
type SecretRuleTx struct{ tx *sql.Tx }

type SecretRecheckScope int

const (
	SecretRecheckNone SecretRecheckScope = iota
	SecretRecheckAlerts
	// Also scans history: the change can find something that was not a finding before, or it depends on the path. An alert
	// does not list every path its value is at, so a re-check alone could close one that is still found elsewhere.
	SecretRecheckHistory
)

// Change queues what fn asks for in fn's own transaction, so a crash cannot save a change without its re-check.
func (s *SecretRuleStore) Change(ctx context.Context, repoID int64, fn func(*SecretRuleTx) (SecretRecheckScope, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('secret_scan_rules'))`); err != nil {
		return fmt.Errorf("secret rules lock: %w", err)
	}
	scope, err := fn(&SecretRuleTx{tx})
	if err != nil {
		return err
	}
	if scope != SecretRecheckNone {
		_, err := tx.ExecContext(ctx,
			`UPDATE repo_secret_scans SET recheck_requested = recheck_requested + 1,
			     lease_until = CASE WHEN $2 AND state = 'failed' THEN NULL ELSE lease_until END,
			     state = CASE WHEN $2 THEN 'pending' ELSE state END
			 WHERE $1 = 0 OR repo_id = $1`, repoID, scope == SecretRecheckHistory)
		if err != nil {
			return fmt.Errorf("secret rules queue re-check: %w", err)
		}
	}
	return tx.Commit()
}

type secretRuleReader interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Modes, Rules and Paths include the instance's rows, which come first.
func (s *SecretRuleStore) Modes(ctx context.Context, repoID int64) ([]model.SecretRuleMode, error) {
	return secretRuleModes(ctx, s.db, repoID)
}

func (s *SecretRuleStore) Rules(ctx context.Context, repoID int64, withDeleted bool) ([]model.SecretScanRule, error) {
	return secretRules(ctx, s.db, repoID, withDeleted)
}

func (s *SecretRuleStore) Paths(ctx context.Context, repoID int64) ([]model.SecretScanPath, error) {
	return secretPaths(ctx, s.db, repoID)
}

func (s *SecretRuleStore) UsesInstancePaths(ctx context.Context, repoID int64) (bool, error) {
	return usesInstancePaths(ctx, s.db, repoID)
}

func (t *SecretRuleTx) Modes(ctx context.Context, repoID int64) ([]model.SecretRuleMode, error) {
	return secretRuleModes(ctx, t.tx, repoID)
}

func (t *SecretRuleTx) Rules(ctx context.Context, repoID int64) ([]model.SecretScanRule, error) {
	return secretRules(ctx, t.tx, repoID, false)
}

func (t *SecretRuleTx) Paths(ctx context.Context, repoID int64) ([]model.SecretScanPath, error) {
	return secretPaths(ctx, t.tx, repoID)
}

func (t *SecretRuleTx) UsesInstancePaths(ctx context.Context, repoID int64) (bool, error) {
	return usesInstancePaths(ctx, t.tx, repoID)
}

func secretRuleModes(ctx context.Context, q secretRuleReader, repoID int64) ([]model.SecretRuleMode, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT COALESCE(repo_id, 0), rule_key, mode, enforced FROM secret_scan_rule_modes
		 WHERE COALESCE(repo_id, 0) IN (0, $1) ORDER BY COALESCE(repo_id, 0), id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("secret rule modes: %w", err)
	}
	defer rows.Close()
	var out []model.SecretRuleMode
	for rows.Next() {
		var m model.SecretRuleMode
		if err := rows.Scan(&m.RepoID, &m.RuleKey, &m.Mode, &m.Enforced); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func secretRules(ctx context.Context, q secretRuleReader, repoID int64, withDeleted bool) ([]model.SecretScanRule, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, COALESCE(repo_id, 0), name, description, expression, tried_digest, created_at FROM secret_scan_rules
		 WHERE COALESCE(repo_id, 0) IN (0, $1) AND ($2 OR deleted_at IS NULL) ORDER BY COALESCE(repo_id, 0), LOWER(name), id`,
		repoID, withDeleted)
	if err != nil {
		return nil, fmt.Errorf("secret rules: %w", err)
	}
	defer rows.Close()
	var out []model.SecretScanRule
	for rows.Next() {
		var r model.SecretScanRule
		if err := rows.Scan(&r.ID, &r.RepoID, &r.Name, &r.Description, &r.Expression, &r.TriedDigest, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func secretPaths(ctx context.Context, q secretRuleReader, repoID int64) ([]model.SecretScanPath, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT COALESCE(repo_id, 0), glob, mode FROM secret_scan_paths
		 WHERE COALESCE(repo_id, 0) IN (0, $1) ORDER BY COALESCE(repo_id, 0), id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("secret paths: %w", err)
	}
	defer rows.Close()
	var out []model.SecretScanPath
	for rows.Next() {
		var p model.SecretScanPath
		if err := rows.Scan(&p.RepoID, &p.Glob, &p.Mode); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func usesInstancePaths(ctx context.Context, q secretRuleReader, repoID int64) (bool, error) {
	uses := true
	err := q.QueryRowContext(ctx, `SELECT instance_paths FROM repo_secret_scans WHERE repo_id = $1`, repoID).Scan(&uses)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("secret paths opt-out: %w", err)
	}
	return uses, nil
}

func (t *SecretRuleTx) SetMode(ctx context.Context, m model.SecretRuleMode) error {
	_, err := t.tx.ExecContext(ctx,
		`INSERT INTO secret_scan_rule_modes (repo_id, rule_key, mode, enforced) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (COALESCE(repo_id, 0), rule_key) DO UPDATE SET mode = EXCLUDED.mode, enforced = EXCLUDED.enforced`,
		nullActor(m.RepoID), m.RuleKey, m.Mode, m.Enforced)
	if err != nil {
		return fmt.Errorf("secret rule set mode: %w", err)
	}
	return nil
}

func (t *SecretRuleTx) ClearMode(ctx context.Context, repoID int64, ruleKey string) error {
	_, err := t.tx.ExecContext(ctx,
		`DELETE FROM secret_scan_rule_modes WHERE COALESCE(repo_id, 0) = $1 AND rule_key = $2`, repoID, ruleKey)
	if err != nil {
		return fmt.Errorf("secret rule clear mode: %w", err)
	}
	return nil
}

// UnblockEverywhere drops the rule's block modes, the repositories' own included.
func (t *SecretRuleTx) UnblockEverywhere(ctx context.Context, ruleKey string) error {
	_, err := t.tx.ExecContext(ctx, `DELETE FROM secret_scan_rule_modes WHERE rule_key = $1 AND mode = 'block'`, ruleKey)
	if err != nil {
		return fmt.Errorf("secret rule unblock: %w", err)
	}
	return nil
}

func (t *SecretRuleTx) ReplacePaths(ctx context.Context, repoID int64, paths []model.SecretScanPath) error {
	if _, err := t.tx.ExecContext(ctx, `DELETE FROM secret_scan_paths WHERE COALESCE(repo_id, 0) = $1`, repoID); err != nil {
		return fmt.Errorf("secret paths clear: %w", err)
	}
	if len(paths) == 0 {
		return nil
	}
	args := []any{nullActor(repoID)}
	values := make([]string, len(paths))
	for i, p := range paths {
		args = append(args, p.Glob, p.Mode)
		values[i] = fmt.Sprintf("($1, $%d, $%d)", 2*i+2, 2*i+3)
	}
	_, err := t.tx.ExecContext(ctx, `INSERT INTO secret_scan_paths (repo_id, glob, mode) VALUES `+strings.Join(values, ","), args...)
	if err != nil {
		return fmt.Errorf("secret paths insert: %w", err)
	}
	return nil
}

func (t *SecretRuleTx) SetUsesInstancePaths(ctx context.Context, repoID int64, uses bool) error {
	_, err := t.tx.ExecContext(ctx, `UPDATE repo_secret_scans SET instance_paths = $2 WHERE repo_id = $1`, repoID, uses)
	if err != nil {
		return fmt.Errorf("secret paths opt-out: %w", err)
	}
	return nil
}

func (t *SecretRuleTx) CreateRule(ctx context.Context, r model.SecretScanRule, actorID int64) (int64, error) {
	var id int64
	err := t.tx.QueryRowContext(ctx,
		`INSERT INTO secret_scan_rules (repo_id, name, description, expression, tried_digest, created_by)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		nullActor(r.RepoID), r.Name, r.Description, r.Expression, r.TriedDigest, nullActor(actorID)).Scan(&id)
	if isUniqueViolation(err) {
		return 0, ErrSecretRuleName
	}
	if err != nil {
		return 0, fmt.Errorf("secret rule create: %w", err)
	}
	return id, nil
}

func (t *SecretRuleTx) UpdateRule(ctx context.Context, r model.SecretScanRule) error {
	return t.changeRule(ctx,
		`UPDATE secret_scan_rules SET name = $3, description = $4, expression = $5, tried_digest = $6
		 WHERE id = $1 AND COALESCE(repo_id, 0) = $2 AND deleted_at IS NULL`,
		r.ID, r.RepoID, r.Name, r.Description, r.Expression, r.TriedDigest)
}

// DeleteRule keeps the row: the rule's alerts still need its name and its expression.
func (t *SecretRuleTx) DeleteRule(ctx context.Context, repoID, id int64) error {
	return t.changeRule(ctx,
		`UPDATE secret_scan_rules SET deleted_at = NOW() WHERE id = $1 AND COALESCE(repo_id, 0) = $2 AND deleted_at IS NULL`, id, repoID)
}

func (t *SecretRuleTx) changeRule(ctx context.Context, query string, args ...any) error {
	res, err := t.tx.ExecContext(ctx, query, args...)
	if isUniqueViolation(err) {
		return ErrSecretRuleName
	}
	if err != nil {
		return fmt.Errorf("secret rule change: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrSecretRuleNotFound
	}
	return nil
}

// WithAlerts returns only the ID and name of each rule.
func (s *SecretRuleStore) WithAlerts(ctx context.Context, repoID int64) ([]model.SecretScanRule, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.id, r.name FROM secret_scan_rules r
		 WHERE 'custom:' || r.id IN (SELECT a.secret_type FROM secret_scan_alerts a WHERE a.repo_id = $1)
		 ORDER BY LOWER(r.name), r.id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("secret rules with alerts: %w", err)
	}
	defer rows.Close()
	var out []model.SecretScanRule
	for rows.Next() {
		var r model.SecretScanRule
		if err := rows.Scan(&r.ID, &r.Name); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *SecretRuleStore) RecordTry(ctx context.Context, repoID int64, digest string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM secret_scan_rule_tries WHERE tried_at < NOW() - make_interval(secs => $1)`,
		secretRuleTryTTL.Seconds()); err != nil {
		return fmt.Errorf("secret rule tries sweep: %w", err)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO secret_scan_rule_tries (repo_id, digest) VALUES ($1, $2)
		 ON CONFLICT (COALESCE(repo_id, 0), digest) DO UPDATE SET tried_at = NOW()`, nullActor(repoID), digest)
	if err != nil {
		return fmt.Errorf("secret rule try: %w", err)
	}
	return nil
}

func (t *SecretRuleTx) Tried(ctx context.Context, repoID int64, digest string) (bool, error) {
	var tried bool
	err := t.tx.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM secret_scan_rule_tries WHERE COALESCE(repo_id, 0) = $1 AND digest = $2)`, repoID, digest).Scan(&tried)
	return tried, err
}
