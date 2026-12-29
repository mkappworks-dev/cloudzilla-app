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
		`SELECT `+userColumns+`, totp_secret, totp_enabled, array_to_json(totp_backup_codes)::text FROM users `+filter, args...),
		u, &u.TOTPSecret, &u.TOTPEnabled, &backupCodesJSON)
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

func (s *UserStore) SetTOTPEnabled(ctx context.Context, userID int64, enabled bool, secret string) error {
	if enabled {
		res, err := s.db.ExecContext(ctx,
			`UPDATE users SET totp_enabled = TRUE, totp_secret = $1, updated_at = NOW() WHERE id = $2 AND NOT totp_enabled`,
			secret, userID,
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
	_, err := s.db.ExecContext(ctx,
		`UPDATE users SET totp_enabled = FALSE, totp_secret = NULL, totp_backup_codes = NULL, updated_at = NOW() WHERE id = $1`,
		userID,
	)
	return err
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
