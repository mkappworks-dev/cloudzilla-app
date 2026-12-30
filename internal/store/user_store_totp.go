package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrTOTPEnabled = errors.New("two-factor authentication is already on")

func (s *UserStore) GetByIDWithTOTP(ctx context.Context, id int64) (*model.User, error) {
	u, err := s.queryUserWithTOTP(ctx, `WHERE id = $1`, id)
	if err != nil {
		return nil, fmt.Errorf("user get by id with totp: %w", err)
	}
	return u, nil
}

func (s *UserStore) GetByEmailWithTOTP(ctx context.Context, email string) (*model.User, error) {
	u, err := s.queryUserWithTOTP(ctx, `WHERE lower(email) = lower($1) AND `+notBuiltIn, email)
	if err != nil {
		return nil, fmt.Errorf("user get by email with totp: %w", err)
	}
	return u, nil
}

func (s *UserStore) GetByUsernameWithTOTP(ctx context.Context, username string) (*model.User, error) {
	u, err := s.queryUserWithTOTP(ctx, `WHERE username = $1 AND `+notBuiltIn, username)
	if err != nil {
		return nil, fmt.Errorf("user get by username with totp: %w", err)
	}
	return u, nil
}

func (s *UserStore) queryUserWithTOTP(ctx context.Context, filter string, args ...any) (*model.User, error) {
	u := &model.User{}
	var backupCodesJSON sql.NullString
	// Not totp_backup_codes::text: Postgres quotes array elements only when they need it.
	err := scanUser(s.db.QueryRowContext(ctx,
		`SELECT `+userColumns+`, totp_secret, totp_enabled, COALESCE(totp_last_step, 0), array_to_json(totp_backup_codes)::text FROM users `+filter, args...),
		u, &u.TOTPSecret, &u.TOTPEnabled, &u.TOTPLastStep, &backupCodesJSON)
	if err != nil {
		return nil, err
	}
	if backupCodesJSON.Valid {
		if err := json.Unmarshal([]byte(backupCodesJSON.String), &u.TOTPBackupCodes); err != nil {
			return nil, fmt.Errorf("decode backup codes: %w", err)
		}
	}
	return u, nil
}

func (s *UserStore) SetTOTPSecret(ctx context.Context, userID int64, secret string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET totp_secret = $1, updated_at = NOW() WHERE id = $2 AND NOT totp_enabled`,
		secret, userID,
	)
	if err != nil {
		return fmt.Errorf("user set totp secret: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("user set totp secret: %w", err)
	} else if n == 0 {
		return ErrTOTPEnabled
	}
	return nil
}

func (s *UserStore) EnableTOTP(ctx context.Context, userID int64, secret string, step int64, codeHashes []string) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET totp_enabled = TRUE, totp_secret = $2, totp_last_step = $3, totp_backup_codes = $4, updated_at = NOW()
		 WHERE id = $1 AND NOT totp_enabled`,
		userID, secret, step, codeHashes,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrTOTPEnabled
	}
	return nil
}

func (s *UserStore) DisableTOTP(ctx context.Context, userID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET totp_enabled = FALSE, totp_secret = NULL, totp_last_step = NULL, totp_backup_codes = NULL, updated_at = NOW()
		 WHERE id = $1`,
		userID,
	)
	return err
}

// One statement on purpose: a step counts as accepted only when this call stored it. The secret is matched because a
// new one starts its steps afresh.
func (s *UserStore) SpendTOTPStep(ctx context.Context, userID int64, secret string, step int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET totp_last_step = $3
		 WHERE id = $1 AND totp_enabled AND totp_secret = $2 AND (totp_last_step IS NULL OR totp_last_step < $3)`,
		userID, secret, step)
	if err != nil {
		return false, fmt.Errorf("user spend totp step: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("user spend totp step rows: %w", err)
	}
	return n == 1, nil
}

func (s *UserStore) SetBackupCodes(ctx context.Context, userID int64, codeHashes []string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET totp_backup_codes = $1, updated_at = NOW() WHERE id = $2`,
		codeHashes, userID,
	)
	if err != nil {
		return fmt.Errorf("user set backup codes: %w", err)
	}
	return nil
}

// One statement on purpose: a code counts as used only when this call removed its hash.
func (s *UserStore) SpendBackupCode(ctx context.Context, userID int64, codeHash string) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE users SET totp_backup_codes = array_remove(totp_backup_codes, $2::text), updated_at = NOW()
		 WHERE id = $1 AND $2::text = ANY(totp_backup_codes)`,
		userID, codeHash)
	if err != nil {
		return false, fmt.Errorf("user spend backup code: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("user spend backup code rows: %w", err)
	}
	return n == 1, nil
}
