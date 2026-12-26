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
	ErrPasskeyNotFound = errors.New("passkey not found")
	ErrPasskeyExists   = errors.New("this passkey is already registered")
	// The ceremony was finished already, expired, or ended by DeleteAll or RevokeCredentials.
	ErrPasskeyChallengeGone = errors.New("the passkey challenge is gone")
	ErrPasskeyLimit         = fmt.Errorf("an account can have at most %d passkeys", model.MaxPasskeysPerUser)
)

type PasskeyStore struct{ db *sql.DB }

func NewPasskeyStore(db *sql.DB) *PasskeyStore { return &PasskeyStore{db: db} }

const passkeyColumns = `p.id, p.user_id, p.credential_id, p.public_key, p.sign_count, p.aaguid, p.transports,
	p.backup_eligible, p.backup_state, p.rp_id, p.name, p.created_at, p.last_used_at`

func scanPasskey(row interface{ Scan(...any) error }, p *model.Passkey, extra ...any) error {
	var transports string
	dest := append([]any{&p.ID, &p.UserID, &p.CredentialID, &p.PublicKey, &p.SignCount, &p.AAGUID, &transports,
		&p.BackupEligible, &p.BackupState, &p.RPID, &p.Name, &p.CreatedAt, &p.LastUsedAt}, extra...)
	if err := row.Scan(dest...); err != nil {
		return err
	}
	if transports != "" {
		p.Transports = strings.Split(transports, ",")
	}
	return nil
}

// EnsureHandle returns the user's WebAuthn handle, storing fresh as the handle if there is none yet.
func (s *PasskeyStore) EnsureHandle(ctx context.Context, userID int64, fresh []byte) ([]byte, error) {
	var handle []byte
	err := s.db.QueryRowContext(ctx,
		`UPDATE users SET passkey_handle = COALESCE(passkey_handle, $2) WHERE id = $1 RETURNING passkey_handle`,
		userID, fresh).Scan(&handle)
	if err != nil {
		return nil, fmt.Errorf("passkey handle: %w", err)
	}
	return handle, nil
}

// Create uses up the ceremony's challenge under the user lock that DeleteAll and RevokeCredentials take too, so a
// passkey either is there for them to delete or isn't stored at all.
func (s *PasskeyStore) Create(ctx context.Context, p *model.Passkey, challengeHash string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("passkey create: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Locks the user, so two at once can't both be the last one allowed.
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE id = $1 FOR UPDATE`, p.UserID).Scan(&n); err != nil {
		return fmt.Errorf("passkey create: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM passkey_challenges WHERE challenge_hash = $1 AND expires_at > NOW()`, challengeHash)
	if err != nil {
		return fmt.Errorf("passkey create: %w", err)
	}
	if taken, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("passkey create: %w", err)
	} else if taken == 0 {
		return ErrPasskeyChallengeGone
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM passkeys WHERE user_id = $1`, p.UserID).Scan(&n); err != nil {
		return fmt.Errorf("passkey create: %w", err)
	}
	if n >= model.MaxPasskeysPerUser {
		return ErrPasskeyLimit
	}
	err = tx.QueryRowContext(ctx,
		`INSERT INTO passkeys (user_id, credential_id, public_key, sign_count, aaguid, transports, backup_eligible, backup_state, rp_id, name)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id, created_at`,
		p.UserID, p.CredentialID, p.PublicKey, int64(p.SignCount), p.AAGUID, strings.Join(p.Transports, ","),
		p.BackupEligible, p.BackupState, p.RPID, p.Name,
	).Scan(&p.ID, &p.CreatedAt)
	if isUniqueViolation(err) {
		return ErrPasskeyExists
	}
	if err != nil {
		return fmt.Errorf("passkey create: %w", err)
	}
	return tx.Commit()
}

func (s *PasskeyStore) ListByUser(ctx context.Context, userID int64) ([]model.Passkey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+passkeyColumns+` FROM passkeys p WHERE p.user_id = $1 ORDER BY p.created_at DESC, p.id DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("passkeys list by user: %w", err)
	}
	defer rows.Close()
	var out []model.Passkey
	for rows.Next() {
		var p model.Passkey
		if err := scanPasskey(rows, &p); err != nil {
			return nil, fmt.Errorf("passkeys list by user: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PasskeyStore) ByCredential(ctx context.Context, credentialID []byte) (*model.Passkey, []byte, error) {
	var p model.Passkey
	var handle []byte
	err := scanPasskey(s.db.QueryRowContext(ctx,
		`SELECT `+passkeyColumns+`, u.passkey_handle FROM passkeys p JOIN users u ON u.id = p.user_id WHERE p.credential_id = $1`, credentialID),
		&p, &handle)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrPasskeyNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("passkey by credential: %w", err)
	}
	return &p, handle, nil
}

// RecordUse reports false when the counter did not advance. The condition is in the UPDATE so that two answers with one
// counter value can't both pass.
func (s *PasskeyStore) RecordUse(ctx context.Context, id int64, signCount uint32, backupState bool) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE passkeys SET sign_count = $2, backup_state = $3, last_used_at = NOW()
		 WHERE id = $1 AND (sign_count < $2 OR (sign_count = 0 AND $2 = 0))`, id, int64(signCount), backupState)
	if err != nil {
		return false, fmt.Errorf("passkey record use: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return n == 1, err
	}
	var there bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM passkeys WHERE id = $1)`, id).Scan(&there); err != nil {
		return false, fmt.Errorf("passkey record use: %w", err)
	}
	if !there {
		return false, ErrPasskeyNotFound
	}
	return false, nil
}

func (s *PasskeyStore) Rename(ctx context.Context, userID, id int64, name string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE passkeys SET name = $3 WHERE id = $1 AND user_id = $2`, id, userID, name)
	if err != nil {
		return fmt.Errorf("passkey rename: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("passkey rename: %w", err)
	} else if n == 0 {
		return ErrPasskeyNotFound
	}
	return nil
}

func (s *PasskeyStore) Delete(ctx context.Context, userID, id int64) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `DELETE FROM passkeys WHERE id = $1 AND user_id = $2 RETURNING name`, id, userID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrPasskeyNotFound
	}
	if err != nil {
		return "", fmt.Errorf("passkey delete: %w", err)
	}
	return name, nil
}

// DeleteAll also ends ceremonies under way, so a passkey half added before this doesn't appear after it.
func (s *PasskeyStore) DeleteAll(ctx context.Context, userID int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("passkeys delete all: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT 1 FROM users WHERE id = $1 FOR UPDATE`, userID); err != nil {
		return 0, fmt.Errorf("passkeys delete all: %w", err)
	}
	var n int64
	err = tx.QueryRowContext(ctx,
		`WITH challenges AS (DELETE FROM passkey_challenges WHERE user_id = $1),
		      gone AS (DELETE FROM passkeys WHERE user_id = $1 RETURNING id)
		 SELECT COUNT(*) FROM gone`, userID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("passkeys delete all: %w", err)
	}
	return n, tx.Commit()
}

func (s *PasskeyStore) Count(ctx context.Context, userID int64) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM passkeys WHERE user_id = $1`, userID).Scan(&n); err != nil {
		return 0, fmt.Errorf("passkeys count: %w", err)
	}
	return n, nil
}

// CountElsewhere counts the passkeys made for other hostnames than rpID, and names those hostnames.
func (s *PasskeyStore) CountElsewhere(ctx context.Context, rpID string) (int, []string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT rp_id, COUNT(*) FROM passkeys WHERE rp_id <> $1 GROUP BY rp_id ORDER BY COUNT(*) DESC, rp_id`, rpID)
	if err != nil {
		return 0, nil, fmt.Errorf("passkeys count elsewhere: %w", err)
	}
	defer rows.Close()
	var total int
	var hosts []string
	for rows.Next() {
		var host string
		var n int
		if err := rows.Scan(&host, &n); err != nil {
			return 0, nil, fmt.Errorf("passkeys count elsewhere: %w", err)
		}
		total, hosts = total+n, append(hosts, host)
	}
	return total, hosts, rows.Err()
}

// PutChallenge clears expired challenges first, so abandoned ones need no sweeper.
func (s *PasskeyStore) PutChallenge(ctx context.Context, c model.PasskeyChallenge, ttl time.Duration) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM passkey_challenges WHERE expires_at <= NOW()`); err != nil {
		return fmt.Errorf("passkey challenge purge: %w", err)
	}
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO passkey_challenges (challenge_hash, purpose, user_id, browser_hash, session, expires_at)
		 VALUES ($1, $2, $3, $4, $5, NOW() + make_interval(secs => $6))`,
		c.Hash, string(c.Purpose), sql.NullInt64{Int64: c.UserID, Valid: c.UserID != 0}, c.BrowserHash, string(c.Session), ttl.Seconds())
	if err != nil {
		return fmt.Errorf("passkey challenge put: %w", err)
	}
	return nil
}

// TakeChallenge uses the challenge up whatever the caller then finds wrong with the answer.
func (s *PasskeyStore) TakeChallenge(ctx context.Context, hash string) (*model.PasskeyChallenge, error) {
	return s.challenge(ctx, hash, `DELETE FROM passkey_challenges WHERE challenge_hash = $1 RETURNING `)
}

// PeekChallenge leaves the challenge for Create to use up.
func (s *PasskeyStore) PeekChallenge(ctx context.Context, hash string) (*model.PasskeyChallenge, error) {
	return s.challenge(ctx, hash, `SELECT `, ` FROM passkey_challenges WHERE challenge_hash = $1`)
}

func (s *PasskeyStore) challenge(ctx context.Context, hash, before string, after ...string) (*model.PasskeyChallenge, error) {
	c := model.PasskeyChallenge{Hash: hash}
	var userID sql.NullInt64
	var session string
	var live bool
	err := s.db.QueryRowContext(ctx,
		before+`purpose, user_id, browser_hash, session::text, expires_at > NOW()`+strings.Join(after, ""),
		hash).Scan(&c.Purpose, &userID, &c.BrowserHash, &session, &live)
	if err == nil && !live {
		err = sql.ErrNoRows
	}
	if err != nil {
		return nil, fmt.Errorf("passkey challenge take: %w", err)
	}
	c.UserID, c.Session = userID.Int64, []byte(session)
	return &c, nil
}
