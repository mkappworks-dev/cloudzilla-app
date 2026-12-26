package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var (
	ErrImportLimit        = errors.New("too many unfinished imports")
	ErrImportLeaseLost    = errors.New("import lease lost")
	ErrImportNotRetryable = errors.New("import can't be retried")
)

type ImportStore struct{ db *sql.DB }

func NewImportStore(db *sql.DB) *ImportStore { return &ImportStore{db: db} }

const importCols = `i.id, i.user_id, i.repo_id, i.source_url, i.auth_username, i.has_token, i.token_enc, i.owner_id, i.org_id,
	COALESCE(r.owner_name, i.owner_name), COALESCE(r.name, i.name), i.description, COALESCE(r.private, i.private), i.mirror, i.mirror_interval_secs,
	i.provider, i.with_issues, i.with_pulls, i.with_wiki, i.with_releases, i.with_discussions, i.with_packages, i.source_private, i.public_confirmed, i.number_floor,
	i.token_account, i.totals, i.status, i.stage, i.cursor, i.records, i.progress, i.error, i.warning, i.resume_at, i.deadline, i.created_at, i.started_at, i.finished_at`

const importUnfinished = `status IN ('queued', 'running', 'waiting')`

func scanImport(row rowScanner) (*model.Import, error) {
	var j model.Import
	var secs int64
	var repoID sql.NullInt64
	var resume, deadline, finished sql.NullTime
	var totals []byte
	if err := row.Scan(&j.ID, zeroIfNull{&j.UserID}, &repoID, &j.SourceURL, &j.AuthUsername, &j.HasToken, &j.TokenEnc,
		&j.TargetOwnerID, &j.TargetOrgID, &j.Owner, &j.Name, &j.Description, &j.Private, &j.Mirror, &secs,
		&j.Provider, &j.Issues, &j.Pulls, &j.Wiki, &j.Releases, &j.Discussions, &j.Packages, &j.SourcePrivate, &j.PublicConfirmed, &j.NumberFloor,
		&j.TokenAccount, &totals, &j.Status, &j.Stage, &j.Cursor, &j.Records, &j.Progress, &j.Error, &j.Warning, &resume, &deadline,
		&j.CreatedAt, &j.StartedAt, &finished); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(totals, &j.Totals); err != nil {
		return nil, fmt.Errorf("import totals: %w", err)
	}
	if repoID.Valid {
		j.RepoID = &repoID.Int64
	}
	j.MirrorInterval = time.Duration(secs) * time.Second
	j.ResumeAt, j.Deadline, j.FinishedAt = timePtr(resume), timePtr(deadline), timePtr(finished)
	return &j, nil
}

func (s *ImportStore) Create(ctx context.Context, j *model.Import, holder string, lease time.Duration, perUser int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("import create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockImportSlot(ctx, tx, j.UserID, perUser); err != nil {
		return err
	}
	if j.TargetOwnerID != 0 {
		if err := requireNamedOwner(ctx, tx, j.TargetOwnerID, j.Owner); err != nil {
			return err
		}
	}
	err = tx.QueryRowContext(ctx,
		`INSERT INTO imports (id, user_id, source_url, auth_username, has_token, token_enc, owner_id, org_id, owner_name, name,
		        description, private, mirror, mirror_interval_secs, provider, with_issues, with_pulls, with_wiki, with_releases,
		        with_discussions, with_packages, public_confirmed, lease_holder, lease_until)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23,
		         NOW() + make_interval(secs => $24))
		 RETURNING status, stage, created_at, started_at`,
		j.ID, j.UserID, j.SourceURL, j.AuthUsername, j.HasToken, j.TokenEnc, j.TargetOwnerID, j.TargetOrgID, j.Owner, j.Name,
		j.Description, j.Private, j.Mirror, int64(j.MirrorInterval/time.Second), j.Provider, j.Issues, j.Pulls, j.Wiki, j.Releases,
		j.Discussions, j.Packages, j.PublicConfirmed, holder, lease.Seconds(),
	).Scan(&j.Status, &j.Stage, &j.CreatedAt, &j.StartedAt)
	if err != nil {
		return fmt.Errorf("import create: %w", err)
	}
	return tx.Commit()
}

func lockImportSlot(ctx context.Context, tx *sql.Tx, userID int64, perUser int) error {
	var active int
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('import_start'), hashtext($1::bigint::text))`, userID); err != nil {
		return fmt.Errorf("import lock: %w", err)
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM imports WHERE user_id = $1 AND `+importUnfinished, userID).Scan(&active); err != nil {
		return fmt.Errorf("import count: %w", err)
	}
	if active >= perUser {
		return ErrImportLimit
	}
	return nil
}

func (s *ImportStore) Get(ctx context.Context, id string) (*model.Import, error) {
	j, err := scanImport(s.db.QueryRowContext(ctx,
		`SELECT `+importCols+` FROM imports i LEFT JOIN repositories r ON r.id = i.repo_id WHERE i.id = $1`, id))
	if err != nil {
		return nil, fmt.Errorf("import get: %w", err)
	}
	return j, nil
}

func (s *ImportStore) ForRepo(ctx context.Context, repoID int64) (*model.Import, error) {
	j, err := scanImport(s.db.QueryRowContext(ctx,
		`SELECT `+importCols+` FROM imports i LEFT JOIN repositories r ON r.id = i.repo_id
		 WHERE i.repo_id = $1 ORDER BY i.created_at DESC LIMIT 1`, repoID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("import for repo: %w", err)
	}
	return j, nil
}

func (s *ImportStore) Recent(ctx context.Context, userID int64, ended time.Duration) ([]model.Import, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+importCols+` FROM (
		     SELECT DISTINCT ON (lower(owner_name || '/' || name)) * FROM imports WHERE user_id = $1
		     ORDER BY lower(owner_name || '/' || name), created_at DESC) i
		 LEFT JOIN repositories r ON r.id = i.repo_id
		 WHERE i.`+importUnfinished+` OR i.status = 'paused' OR i.seen_at IS NULL AND i.finished_at > NOW() - make_interval(secs => $2)
		       AND (i.status = 'failed' OR i.repo_id IS NOT NULL AND (i.warning <> '' OR i.with_issues OR i.with_pulls OR i.with_wiki OR i.with_releases OR i.with_discussions OR i.with_packages))
		 ORDER BY i.finished_at DESC NULLS FIRST, i.created_at DESC LIMIT 20`, userID, ended.Seconds())
	if err != nil {
		return nil, fmt.Errorf("import recent: %w", err)
	}
	defer rows.Close()
	var out []model.Import
	for rows.Next() {
		j, err := scanImport(rows)
		if err != nil {
			return nil, fmt.Errorf("import recent: %w", err)
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

func (s *ImportStore) ClaimAbandoned(ctx context.Context, holder string, lease time.Duration, limit int) ([]model.Import, error) {
	rows, err := s.db.QueryContext(ctx,
		`WITH claimed AS (
		     UPDATE imports SET lease_holder = $1, lease_until = NOW() + make_interval(secs => $2), updated_at = NOW()
		     WHERE id IN (SELECT id FROM imports WHERE `+importUnfinished+` AND (lease_until IS NULL OR lease_until < NOW())
		                  ORDER BY created_at LIMIT $3 FOR UPDATE SKIP LOCKED)
		     RETURNING *)
		 SELECT `+importCols+` FROM claimed i LEFT JOIN repositories r ON r.id = i.repo_id ORDER BY i.created_at`,
		holder, lease.Seconds(), limit)
	if err != nil {
		return nil, fmt.Errorf("import claim: %w", err)
	}
	defer rows.Close()
	var out []model.Import
	for rows.Next() {
		j, err := scanImport(rows)
		if err != nil {
			return nil, fmt.Errorf("import claim: %w", err)
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

func (s *ImportStore) Renew(ctx context.Context, id, holder, progress string, lease time.Duration) (stop bool, err error) {
	err = s.db.QueryRowContext(ctx,
		`UPDATE imports SET lease_until = NOW() + make_interval(secs => $3), progress = $4, updated_at = NOW()
		 WHERE id = $1 AND lease_holder = $2
		 RETURNING cancel_requested OR user_id IS NULL
		        OR EXISTS (SELECT 1 FROM repositories r WHERE r.id = repo_id AND r.deleted_at IS NOT NULL)`,
		id, holder, lease.Seconds(), progress).Scan(&stop)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrImportLeaseLost
	}
	if err != nil {
		return false, fmt.Errorf("import renew: %w", err)
	}
	return stop, nil
}

func (s *ImportStore) held(ctx context.Context, id, holder, set string, args ...any) error {
	return heldImport(ctx, s.db, id, holder, set, args...)
}

func heldImport(ctx context.Context, db execer, id, holder, set string, args ...any) error {
	res, err := db.ExecContext(ctx, `UPDATE imports SET updated_at = NOW(), `+set+` WHERE id = $1 AND lease_holder = $2`,
		append([]any{id, holder}, args...)...)
	if err != nil {
		return fmt.Errorf("import update: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("import update: %w", err)
	} else if n == 0 {
		return ErrImportLeaseLost
	}
	return nil
}

func (s *ImportStore) SetRunning(ctx context.Context, id, holder string) error {
	return s.held(ctx, id, holder, `status = 'running', resume_at = NULL`)
}

func (s *ImportStore) SetWaiting(ctx context.Context, id, holder string, until time.Time) error {
	return s.held(ctx, id, holder, `status = 'waiting', resume_at = $3`, until)
}

func (s *ImportStore) CreateRepo(ctx context.Context, id, holder string, r *model.Repository) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("import create repo: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := insertRepo(ctx, tx, r, 0); err != nil {
		return err
	}
	if err := heldImport(ctx, tx, id, holder, `repo_id = $3, stage = $4, cursor = ''`, r.ID, model.ImportStagePublish); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *ImportStore) SetRepo(ctx context.Context, id, holder string, repoID *int64, stage model.ImportStage) error {
	return s.held(ctx, id, holder, `repo_id = $3, stage = $4, cursor = ''`, repoID, stage)
}

func (s *ImportStore) SetStage(ctx context.Context, id, holder string, stage model.ImportStage, cursor string, records int) error {
	return s.held(ctx, id, holder, `stage = $3, cursor = $4, records = $5`, stage, cursor, records)
}

func (s *ImportStore) SetDeadline(ctx context.Context, id, holder string, deadline time.Time) error {
	return s.held(ctx, id, holder, `deadline = $3`, deadline)
}

func (s *ImportStore) SetSource(ctx context.Context, id, holder string, private bool, floor int, tokenAccount string, totals map[model.ImportKind]int) error {
	raw, err := json.Marshal(totals)
	if err != nil {
		return fmt.Errorf("import totals: %w", err)
	}
	return s.held(ctx, id, holder, `source_private = $3, number_floor = $4, token_account = $5, totals = $6`, private, floor, tokenAccount, raw)
}

func (s *ImportStore) Settle(ctx context.Context, id, holder string, status model.ImportStatus, message, warning string) error {
	return s.held(ctx, id, holder,
		`status = $3, error = $4, warning = $5, token_enc = NULL, has_token = FALSE, lease_holder = '', lease_until = NULL,
		 resume_at = NULL, progress = '', cancel_requested = FALSE, finished_at = NOW()`, status, message, warning)
}

func (s *ImportStore) Retry(ctx context.Context, j model.Import, holder string, lease time.Duration, perUser int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("import retry: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := lockImportSlot(ctx, tx, j.UserID, perUser); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE imports i SET user_id = $2, has_token = $3, token_enc = $4, public_confirmed = $5, lease_holder = $6,
		        lease_until = NOW() + make_interval(secs => $7), status = 'queued', cursor = '', records = 0, error = '', warning = '', token_account = '',
		        stage = CASE WHEN repo_id IS NULL THEN 'clone' WHEN stage = 'publish' THEN stage ELSE 'retry' END,
		        resume_at = NULL, deadline = NULL, started_at = NOW(), finished_at = NULL, seen_at = NULL, cancel_requested = FALSE, updated_at = NOW()
		 WHERE id = $1 AND `+importRetryable, j.ID, j.UserID, j.HasToken, j.TokenEnc, j.PublicConfirmed, holder, lease.Seconds())
	if err != nil {
		return fmt.Errorf("import retry: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("import retry: %w", err)
	} else if n == 0 {
		return ErrImportNotRetryable
	}
	return tx.Commit()
}

const importRetryable = `(i.status IN ('paused', 'cancelled') OR (i.status = 'done' AND (i.error <> '' OR EXISTS (
	SELECT 1 FROM import_items p WHERE p.repo_id = i.repo_id AND p.state = 'problem'))))`

func (s *ImportStore) Retryable(ctx context.Context, id string) (bool, error) {
	var ok bool
	err := s.db.QueryRowContext(ctx, `SELECT `+importRetryable+` FROM imports i WHERE i.id = $1`, id).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("import retryable: %w", err)
	}
	return ok, nil
}

func (s *ImportStore) MarkSeen(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE imports SET seen_at = NOW() WHERE id = $1 AND seen_at IS NULL`, id); err != nil {
		return fmt.Errorf("import seen: %w", err)
	}
	return nil
}

func (s *ImportStore) Release(ctx context.Context, id, holder string) error {
	return s.held(ctx, id, holder, `lease_holder = '', lease_until = NULL`)
}

func (s *ImportStore) Cancel(ctx context.Context, id string) (ended bool, err error) {
	err = s.db.QueryRowContext(ctx,
		`UPDATE imports SET updated_at = NOW(),
		        cancel_requested = (`+importUnfinished+` AND lease_until >= NOW()),
		        status = CASE WHEN `+importUnfinished+` AND lease_until >= NOW() THEN status ELSE 'cancelled' END,
		        token_enc = CASE WHEN `+importUnfinished+` AND lease_until >= NOW() THEN token_enc END,
		        lease_holder = CASE WHEN `+importUnfinished+` AND lease_until >= NOW() THEN lease_holder ELSE '' END,
		        error = '',
		        finished_at = CASE WHEN `+importUnfinished+` AND lease_until >= NOW() THEN finished_at ELSE NOW() END
		 WHERE id = $1 AND (`+importUnfinished+` OR status = 'paused') RETURNING status = 'cancelled'`, id).Scan(&ended)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("import cancel: %w", err)
	}
	return ended, nil
}

func (s *ImportStore) Sweep(ctx context.Context, pausedFor, keepFor time.Duration, keep int) error {
	if _, err := s.db.ExecContext(ctx,
		`UPDATE imports SET status = CASE WHEN repo_id IS NULL THEN 'cancelled' ELSE 'done' END, finished_at = NOW(), updated_at = NOW()
		 WHERE status = 'paused' AND finished_at < NOW() - make_interval(secs => $1)`, pausedFor.Seconds()); err != nil {
		return fmt.Errorf("import sweep paused: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`DELETE FROM imports WHERE `+importWithoutRepo+` AND finished_at < NOW() - make_interval(secs => $1)`, keepFor.Seconds()); err != nil {
		return fmt.Errorf("import sweep: %w", err)
	}
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM imports WHERE id IN (
		     SELECT id FROM (SELECT id, ROW_NUMBER() OVER (PARTITION BY user_id ORDER BY finished_at DESC) AS n
		                     FROM imports WHERE repo_id IS NULL AND NOT `+importUnfinished+`) old WHERE n > $1)`, keep)
	if err != nil {
		return fmt.Errorf("import sweep: %w", err)
	}
	return nil
}

const importWithoutRepo = `repo_id IS NULL AND status IN ('done', 'failed', 'cancelled')`
