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
	ErrSecretAlertNotFound = errors.New("secret scan alert not found")
	ErrSecretAlertState    = errors.New("secret scan alert is not in a state that allows this")
)

type SecretAlertStore struct{ db *sql.DB }

func NewSecretAlertStore(db *sql.DB) *SecretAlertStore { return &SecretAlertStore{db: db} }

// sightAll is the PullSight.arg that hides nothing, for a query with no viewer.
const sightAll = `NULL`

// inSight holds when no Invite list hides a row from the PullSight.arg in placeholder n.
func inSight(list, n string) string {
	return `(` + n + `::bigint[] IS NULL OR ` + list + ` IS NULL OR ` + list + ` = ANY(` + n + `::bigint[]))`
}

func secretReachedRef(n string) string {
	return `EXISTS (SELECT 1 FROM secret_scan_locations l WHERE l.alert_id = a.id AND l.reached_ref AND ` + inSight("l.list_id", n) + `)`
}

func secretInSight(n string) string {
	return `(` + n + `::bigint[] IS NULL OR EXISTS (SELECT 1 FROM secret_scan_locations l WHERE l.alert_id = a.id AND ` + inSight("l.list_id", n) + `))`
}

// listOfRef selects the Invite list of a full ref name, and of a private branch's name after the branch is deleted.
func listOfRef(repo, ref string) string {
	return `CASE WHEN ` + ref + ` LIKE 'refs/heads/%' THEN
		(SELECT b.list_id FROM private_branches b WHERE b.repo_id = ` + repo + ` AND b.name = SUBSTRING(` + ref + ` FROM 12) ORDER BY b.deleted_at DESC NULLS FIRST LIMIT 1)
	WHEN ` + ref + ` LIKE 'refs/pull/%' THEN
		(SELECT COALESCE(p.head_list_id, p.base_list_id) FROM pull_requests p WHERE p.repo_id = ` + repo + ` AND 'refs/pull/' || p.number || '/head' = ` + ref + `) END`
}

func secretAlertColumns(n string) string {
	return `a.id, a.repo_id, a.number, a.secret_type, a.secret_hash, a.secret_hint, a.state,
	COALESCE(a.resolution, ''), a.resolved_by, a.resolved_at, a.auto_revoked, a.incomplete, a.created_at,
	NOT ` + secretReachedRef(n) + `,
	COALESCE((SELECT r.name FROM secret_scan_rules r 
	          WHERE r.id = CASE WHEN a.secret_type LIKE 'custom:%' THEN SUBSTRING(a.secret_type FROM 8)::bigint END), '')`
}

func scanSecretAlert(row interface{ Scan(...any) error }) (*model.SecretScanAlert, error) {
	var a model.SecretScanAlert
	err := row.Scan(&a.ID, &a.RepoID, &a.Number, &a.SecretType, &a.SecretHash, &a.SecretHint, &a.State,
		&a.Resolution, &a.ResolvedBy, &a.ResolvedAt, &a.AutoRevoked, &a.Incomplete, &a.CreatedAt, &a.Blocked, &a.RuleName)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func nullActor(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id != 0} }

// Serialises numbering and the create-or-append decision per repository, so concurrent sightings of one hash
// make one alert and concurrent inserts get distinct numbers.
func lockSecretAlerts(ctx context.Context, tx *sql.Tx, repoID int64) error {
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('secret_scan_alerts'), ($1 % 2147483647)::int)`, repoID); err != nil {
		return fmt.Errorf("secret alert lock: %w", err)
	}
	return nil
}

// The bool is whether the alert is new or was reopened, as one a rule change closed is.
func (s *SecretAlertStore) Record(ctx context.Context, repoID int64, secretType, hash, hint, eventKind string, sg model.SecretSighting) (*model.SecretScanAlert, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	if err := lockSecretAlerts(ctx, tx, repoID); err != nil {
		return nil, false, err
	}

	var alertID int64
	var reopen, created bool
	err = tx.QueryRowContext(ctx,
		`SELECT id, resolution IS NOT DISTINCT FROM 'rule_changed' FROM secret_scan_alerts WHERE repo_id = $1 AND secret_hash = $2`,
		repoID, hash).Scan(&alertID, &reopen)
	if errors.Is(err, sql.ErrNoRows) {
		err = tx.QueryRowContext(ctx,
			`INSERT INTO secret_scan_alerts (repo_id, number, secret_type, secret_hash, secret_hint, incomplete)
			 VALUES ($1, (SELECT COALESCE(MAX(number), 0) + 1 FROM secret_scan_alerts WHERE repo_id = $1), $2, $3, $4, $5)
			 RETURNING id`,
			repoID, secretType, hash, hint, sg.Incomplete).Scan(&alertID)
		created = true
	}
	if err != nil {
		return nil, false, fmt.Errorf("secret alert upsert: %w", err)
	}
	if reopen {
		// The type follows the rule that matches now: the one that filed the alert may be off or deleted.
		if _, err := tx.ExecContext(ctx,
			`UPDATE secret_scan_alerts SET state = 'open', resolution = NULL, resolved_by = NULL, resolved_at = NULL, secret_type = $2
			 WHERE id = $1`, alertID, secretType); err != nil {
			return nil, false, fmt.Errorf("secret alert reopen: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO secret_scan_events (alert_id, kind) VALUES ($1, $2)`,
			alertID, model.SecretEventRuleReopened); err != nil {
			return nil, false, fmt.Errorf("secret event insert: %w", err)
		}
		created = true
	}

	reached := eventKind != model.SecretEventBlocked
	var list *int64
	if err := tx.QueryRowContext(ctx, `SELECT `+listOfRef("$1::bigint", "$2::text"), repoID, sg.Ref).Scan(&list); err != nil {
		return nil, false, fmt.Errorf("secret location list: %w", err)
	}
	// A later sighting that did reach a ref promotes a location a blocked push left behind. One on a visible ref shows it
	// to every writer, and nothing hides it again but making the branch private.
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO secret_scan_locations AS l (alert_id, commit_sha, file_path, line_number, reached_ref, list_id)
		 VALUES ($1, $2, $3, $4, $5, $6)
		 ON CONFLICT (alert_id, commit_sha, file_path, line_number)
		 DO UPDATE SET reached_ref = l.reached_ref OR EXCLUDED.reached_ref,
		     list_id = CASE WHEN EXCLUDED.reached_ref AND (EXCLUDED.list_id IS NULL OR NOT l.reached_ref) THEN EXCLUDED.list_id ELSE l.list_id END`,
		alertID, sg.CommitSHA, sg.FilePath, sg.Line, reached, list); err != nil {
		return nil, false, fmt.Errorf("secret location insert: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO secret_scan_events (alert_id, kind, actor_id, ref, commit_sha, detail, list_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		alertID, eventKind, nullActor(sg.ActorID), sg.Ref, sg.CommitSHA, sg.Detail, list); err != nil {
		return nil, false, fmt.Errorf("secret event insert: %w", err)
	}
	alert, err := scanSecretAlert(tx.QueryRowContext(ctx, `SELECT `+secretAlertColumns(sightAll)+` FROM secret_scan_alerts a WHERE a.id = $1`, alertID))
	if err != nil {
		return nil, false, fmt.Errorf("secret alert reload: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return alert, created, nil
}

// Adds no event, for a push not yet applied.
func (s *SecretAlertStore) AppendLocation(ctx context.Context, repoID int64, hash string, sg model.SecretSighting) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO secret_scan_locations (alert_id, commit_sha, file_path, line_number, reached_ref, list_id)
		 SELECT id, $3, $4, $5, FALSE, `+listOfRef("$1", "$6::text")+` FROM secret_scan_alerts WHERE repo_id = $1 AND secret_hash = $2
		 ON CONFLICT (alert_id, commit_sha, file_path, line_number) DO NOTHING`,
		repoID, hash, sg.CommitSHA, sg.FilePath, sg.Line, sg.Ref)
	return err
}

func (s *SecretAlertStore) Close(ctx context.Context, alertID, actorID int64, resolution, eventKind string, autoRevoked bool) error {
	return s.transition(ctx, alertID, model.SecretAlertOpen, eventKind, actorID, resolution,
		`UPDATE secret_scan_alerts SET state = 'closed', resolution = $2, resolved_by = $3, resolved_at = NOW(), auto_revoked = $4
		 WHERE id = $1 AND state = 'open'`, resolution, nullActor(actorID), autoRevoked)
}

func (s *SecretAlertStore) Reopen(ctx context.Context, alertID, actorID int64) error {
	return s.transition(ctx, alertID, model.SecretAlertClosed, model.SecretEventReopened, actorID, "",
		`UPDATE secret_scan_alerts SET state = 'open', resolution = NULL, resolved_by = NULL, resolved_at = NULL, auto_revoked = FALSE
		 WHERE id = $1 AND state = 'closed' AND resolution <> 'rule_changed'`)
}

// CloseByRuleChange reports false when the alert is closed already, or was seen somewhere new since the caller counted
// its locations.
func (s *SecretAlertStore) CloseByRuleChange(ctx context.Context, repoID, alertID int64, locations int) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if err := lockSecretAlerts(ctx, tx, repoID); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE secret_scan_alerts a SET state = 'closed', resolution = 'rule_changed', resolved_by = NULL, resolved_at = NOW()
		 WHERE a.id = $1 AND a.state = 'open' AND (SELECT COUNT(*) FROM secret_scan_locations l WHERE l.alert_id = a.id) = $2`,
		alertID, locations)
	if err != nil {
		return false, fmt.Errorf("secret alert close by rule change: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO secret_scan_events (alert_id, kind) VALUES ($1, $2)`,
		alertID, model.SecretEventRuleClosed); err != nil {
		return false, fmt.Errorf("secret event insert: %w", err)
	}
	return true, tx.Commit()
}

func (s *SecretAlertStore) Open(ctx context.Context, repoID int64) ([]model.SecretScanAlert, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+secretAlertColumns(sightAll)+` FROM secret_scan_alerts a WHERE a.repo_id = $1 AND a.state = 'open' ORDER BY a.id`, repoID)
	if err != nil {
		return nil, fmt.Errorf("secret alert open list: %w", err)
	}
	defer rows.Close()
	var out []model.SecretScanAlert
	for rows.Next() {
		a, err := scanSecretAlert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *SecretAlertStore) transition(ctx context.Context, alertID int64, from, eventKind string, actorID int64, detail, query string, args ...any) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, query, append([]any{alertID}, args...)...)
	if err != nil {
		return fmt.Errorf("secret alert %s: %w", eventKind, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var state string
		err := tx.QueryRowContext(ctx, `SELECT state FROM secret_scan_alerts WHERE id = $1`, alertID).Scan(&state)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSecretAlertNotFound
		}
		if err != nil {
			return err
		}
		return ErrSecretAlertState
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO secret_scan_events (alert_id, kind, actor_id, detail) VALUES ($1, $2, $3, $4)`,
		alertID, eventKind, nullActor(actorID), detail); err != nil {
		return fmt.Errorf("secret event insert: %w", err)
	}
	return tx.Commit()
}

func (s *SecretAlertStore) Get(ctx context.Context, repoID int64, number int, sight PullSight) (*model.SecretScanAlert, error) {
	return s.one(ctx, "$3", `a.repo_id = $1 AND a.number = $2 AND `+secretInSight("$3"), repoID, number, sight.arg())
}

func (s *SecretAlertStore) GetByID(ctx context.Context, alertID int64) (*model.SecretScanAlert, error) {
	return s.one(ctx, sightAll, `a.id = $1`, alertID)
}

func (s *SecretAlertStore) one(ctx context.Context, sight, where string, args ...any) (*model.SecretScanAlert, error) {
	a, err := scanSecretAlert(s.db.QueryRowContext(ctx, `SELECT `+secretAlertColumns(sight)+` FROM secret_scan_alerts a WHERE `+where, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSecretAlertNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("secret alert get: %w", err)
	}
	return a, nil
}

// IsClosed is whether someone settled the value, so that it no longer blocks. A rule change settles nothing.
func (s *SecretAlertStore) IsClosed(ctx context.Context, repoID int64, hash string) (bool, error) {
	var closed bool
	err := s.db.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM secret_scan_alerts WHERE repo_id = $1 AND secret_hash = $2 AND state = 'closed' AND resolution <> 'rule_changed')`,
		repoID, hash).Scan(&closed)
	return closed, err
}

// State "open" is the open alerts a ref reaches (what OpenCount counts) and "blocked" the open ones none reaches.
func (s *SecretAlertStore) List(ctx context.Context, repoID int64, sight PullSight, state, secretType string, page, perPage int) ([]model.SecretScanAlert, int, error) {
	where := `a.repo_id = $1 AND ($2 = '' OR a.state = $2) AND ($3 = '' OR a.secret_type = $3) AND ` + secretInSight("$4")
	switch state {
	case model.SecretAlertOpen:
		where += ` AND ` + secretReachedRef("$4")
	case model.SecretAlertBlocked:
		state = model.SecretAlertOpen
		where += ` AND NOT ` + secretReachedRef("$4")
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM secret_scan_alerts a WHERE `+where, repoID, state, secretType, sight.arg()).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("secret alert count: %w", err)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+secretAlertColumns("$4")+` FROM secret_scan_alerts a WHERE `+where+` ORDER BY a.number DESC LIMIT $5 OFFSET $6`,
		repoID, state, secretType, sight.arg(), perPage, max(page-1, 0)*perPage)
	if err != nil {
		return nil, 0, fmt.Errorf("secret alert list: %w", err)
	}
	defer rows.Close()
	var out []model.SecretScanAlert
	for rows.Next() {
		a, err := scanSecretAlert(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *a)
	}
	return out, total, rows.Err()
}

func (s *SecretAlertStore) OpenCount(ctx context.Context, repoID int64, sight PullSight) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM secret_scan_alerts a WHERE a.repo_id = $1 AND a.state = 'open' AND `+secretReachedRef("$2"), repoID, sight.arg()).Scan(&n)
	return n, err
}

func (s *SecretAlertStore) OpenCountByType(ctx context.Context, repoID int64, sight PullSight) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT a.secret_type, COUNT(*) FROM secret_scan_alerts a WHERE a.repo_id = $1 AND a.state = 'open' AND `+secretReachedRef("$2")+`
		 GROUP BY a.secret_type`, repoID, sight.arg())
	if err != nil {
		return nil, fmt.Errorf("secret alert count by type: %w", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var typ string
		var n int
		if err := rows.Scan(&typ, &n); err != nil {
			return nil, err
		}
		out[typ] = n
	}
	return out, rows.Err()
}

func (s *SecretAlertStore) BlockedOpen(ctx context.Context, repoID int64, hashes []string) ([]model.SecretScanAlert, error) {
	if len(hashes) == 0 {
		return nil, nil
	}
	args := []any{repoID}
	holders := make([]string, len(hashes))
	for i, h := range hashes {
		args = append(args, h)
		holders[i] = fmt.Sprintf("$%d", i+2)
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+secretAlertColumns(sightAll)+` FROM secret_scan_alerts a WHERE a.repo_id = $1 AND a.state = 'open'
		 AND a.secret_hash IN (`+strings.Join(holders, ",")+`)
		 AND NOT EXISTS (SELECT 1 FROM secret_scan_locations l WHERE l.alert_id = a.id AND l.reached_ref)`, args...)
	if err != nil {
		return nil, fmt.Errorf("secret alert blocked lookup: %w", err)
	}
	defer rows.Close()
	var out []model.SecretScanAlert
	for rows.Next() {
		a, err := scanSecretAlert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (s *SecretAlertStore) MarkReached(ctx context.Context, repoID int64, commitSHAs []string) error {
	if len(commitSHAs) == 0 {
		return nil
	}
	args := []any{repoID}
	holders := make([]string, len(commitSHAs))
	for i, sha := range commitSHAs {
		args = append(args, sha)
		holders[i] = fmt.Sprintf("$%d", i+2)
	}
	_, err := s.db.ExecContext(ctx,
		`UPDATE secret_scan_locations SET reached_ref = TRUE
		 WHERE NOT reached_ref AND commit_sha IN (`+strings.Join(holders, ",")+`)
		 AND alert_id IN (SELECT id FROM secret_scan_alerts WHERE repo_id = $1)`, args...)
	return err
}

// SweepBlocked leaves the alerts someone closed: they are what stops the same value being blocked again.
func (s *SecretAlertStore) SweepBlocked(ctx context.Context, olderThan time.Time) (int, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM secret_scan_alerts a WHERE (a.state = 'open' OR a.resolution = 'rule_changed') AND a.created_at < $1
		 AND NOT EXISTS (SELECT 1 FROM secret_scan_locations l WHERE l.alert_id = a.id AND l.reached_ref)`, olderThan)
	if err != nil {
		return 0, fmt.Errorf("secret alert sweep: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

func (s *SecretAlertStore) Locations(ctx context.Context, alertID int64, sight PullSight) ([]model.SecretScanLocation, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, alert_id, commit_sha, file_path, line_number, reached_ref FROM secret_scan_locations WHERE alert_id = $1 AND `+inSight("list_id", "$2")+` ORDER BY id`, alertID, sight.arg())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.SecretScanLocation
	for rows.Next() {
		var l model.SecretScanLocation
		if err := rows.Scan(&l.ID, &l.AlertID, &l.CommitSHA, &l.FilePath, &l.LineNumber, &l.ReachedRef); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// Events leaves out the name of a private branch that sight doesn't hold, also once a merge has shown the commit.
func (s *SecretAlertStore) Events(ctx context.Context, alertID int64, sight PullSight) ([]model.SecretScanEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT e.id, e.alert_id, e.kind, e.actor_id, CASE WHEN `+inSight("named.list_id", "$2")+` THEN e.ref ELSE '' END, e.commit_sha, e.detail, e.created_at
		 FROM secret_scan_events e JOIN secret_scan_alerts a ON a.id = e.alert_id
		 CROSS JOIN LATERAL (SELECT `+listOfRef("a.repo_id", "e.ref")+` AS list_id) named
		 WHERE e.alert_id = $1 AND `+inSight("e.list_id", "$2")+` ORDER BY e.id`, alertID, sight.arg())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.SecretScanEvent
	for rows.Next() {
		var e model.SecretScanEvent
		if err := rows.Scan(&e.ID, &e.AlertID, &e.Kind, &e.ActorID, &e.Ref, &e.CommitSHA, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
