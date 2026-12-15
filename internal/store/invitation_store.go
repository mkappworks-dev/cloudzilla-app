package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

var ErrInvitationUnusable = errors.New("invitation is not usable")

// An invite whose email already has an account is unusable: its page would
// show that account's email to whoever holds the link.
const usableInvitationCond = `accepted_at IS NULL AND expires_at > NOW()
	AND NOT EXISTS (SELECT 1 FROM users WHERE lower(users.email) = lower(invitations.email))`

// InvitationStore provides database operations for user invite tokens.
type InvitationStore struct {
	db *sql.DB
}

// NewInvitationStore creates an InvitationStore backed by the given database.
func NewInvitationStore(db *sql.DB) *InvitationStore {
	return &InvitationStore{db: db}
}

// Create refuses with ErrEmailTaken an email an account already has, in any case:
// GetUsableByToken would treat that invitation as dead from the start.
func (s *InvitationStore) Create(ctx context.Context, inv *model.Invitation) error {
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO invitations (token, email, invited_by_id, expires_at, created_at)
		 SELECT $1, $2, $3, $4, $5
		 WHERE NOT EXISTS (SELECT 1 FROM users WHERE lower(users.email) = lower($2))
		 RETURNING id`,
		inv.Token, inv.Email, inv.InvitedByID, inv.ExpiresAt, inv.CreatedAt,
	).Scan(&inv.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrEmailTaken
	}
	if err != nil {
		return fmt.Errorf("invitation create: %w", err)
	}
	return nil
}

func (s *InvitationStore) GetUsableByToken(ctx context.Context, token string) (*model.Invitation, error) {
	inv := &model.Invitation{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, token, email, invited_by_id, expires_at, created_at
		 FROM invitations WHERE token = $1 AND `+usableInvitationCond,
		token,
	).Scan(&inv.ID, &inv.Token, &inv.Email, &inv.InvitedByID, &inv.ExpiresAt, &inv.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvitationUnusable
	}
	if err != nil {
		return nil, fmt.Errorf("invitation get usable by token: %w", err)
	}
	return inv, nil
}

// CountPending counts the invitations whose link still works.
func (s *InvitationStore) CountPending(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM invitations WHERE `+usableInvitationCond).Scan(&n); err != nil {
		return 0, fmt.Errorf("invitation count pending: %w", err)
	}
	return n, nil
}

func (s *InvitationStore) ListAll(ctx context.Context) ([]model.Invitation, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, token, email, invited_by_id, expires_at, accepted_at, created_at
		 FROM invitations ORDER BY created_at DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("invitation list: %w", err)
	}
	defer rows.Close()
	var invs []model.Invitation
	for rows.Next() {
		var inv model.Invitation
		var acceptedAt sql.NullTime
		if err := rows.Scan(&inv.ID, &inv.Token, &inv.Email, &inv.InvitedByID, &inv.ExpiresAt, &acceptedAt, &inv.CreatedAt); err != nil {
			return nil, err
		}
		if acceptedAt.Valid {
			t := acceptedAt.Time
			inv.AcceptedAt = &t
		}
		invs = append(invs, inv)
	}
	return invs, rows.Err()
}

func (s *InvitationStore) Delete(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM invitations WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("invitation delete: %w", err)
	}
	return nil
}
