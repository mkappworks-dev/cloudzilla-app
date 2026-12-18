package service

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var ErrInvitationUnusable = store.ErrInvitationUnusable

var (
	ErrInvitationOrgNotFound = errors.New("no organization has that name")
	ErrInvalidOrgRole        = errors.New("role must be owner or member")
)

// InvitationService manages invite tokens for user registration.
type InvitationService struct {
	store *store.InvitationStore
	orgs  *store.OrgStore
}

func (s *InvitationService) WithOrgs(orgs *store.OrgStore) *InvitationService {
	s.orgs = orgs
	return s
}

// NewInvitationService creates an InvitationService backed by the given store.
func NewInvitationService(s *store.InvitationStore) *InvitationService {
	return &InvitationService{store: s}
}

// Create returns ErrInvalidEmail for a malformed address and ErrEmailTaken for
// one an account already has.
func (s *InvitationService) Create(ctx context.Context, invitedByID int64, email string) (*model.Invitation, error) {
	return s.CreateWithOrg(ctx, invitedByID, email, "", "")
}

// CreateWithOrg also makes the new account a member of orgName with role (member when empty) on sign-up; an empty
// orgName names none and ignores role. It returns ErrInvitationOrgNotFound and ErrInvalidOrgRole besides Create's.
// No owner check: only a confirmed superadmin creates invitations, and they can already add owners.
func (s *InvitationService) CreateWithOrg(ctx context.Context, invitedByID int64, email, orgName string, role model.OrgRole) (*model.Invitation, error) {
	email = strings.TrimSpace(email)
	if !emailRe.MatchString(email) {
		return nil, ErrInvalidEmail
	}
	var org *model.Organization
	if orgName = strings.TrimSpace(orgName); orgName != "" {
		if role == "" {
			role = model.OrgRoleMember
		}
		if !role.Valid() {
			return nil, ErrInvalidOrgRole
		}
		if s.orgs == nil {
			return nil, errors.New("invitation service has no org store")
		}
		var err error
		if org, err = s.orgs.GetByName(ctx, orgName); errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInvitationOrgNotFound
		} else if err != nil {
			return nil, err
		}
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, fmt.Errorf("generate token: %w", err)
	}
	inv := &model.Invitation{
		Token:       hex.EncodeToString(b),
		Email:       email,
		InvitedByID: invitedByID,
		ExpiresAt:   time.Now().UTC().Add(7 * 24 * time.Hour),
		CreatedAt:   time.Now().UTC(),
	}
	if org != nil {
		inv.OrgID, inv.OrgRole, inv.OrgName = &org.ID, role, org.Name
	}
	if err := s.store.Create(ctx, inv); err != nil {
		return nil, err
	}
	return inv, nil
}

// GetUsable returns ErrInvitationUnusable alike for unknown, accepted, expired,
// and already-registered invitations so the page can't tell them apart.
func (s *InvitationService) GetUsable(ctx context.Context, token string) (*model.Invitation, error) {
	return s.store.GetUsableByToken(ctx, token)
}

func (s *InvitationService) List(ctx context.Context) ([]model.Invitation, error) {
	return s.store.ListAll(ctx)
}

func (s *InvitationService) CountPending(ctx context.Context) (int, error) {
	return s.store.CountPending(ctx)
}

func (s *InvitationService) Delete(ctx context.Context, id int64) error {
	return s.store.Delete(ctx, id)
}
