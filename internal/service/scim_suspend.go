package service

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func (s *SCIMService) suspend(ctx context.Context, u *model.SCIMUser) error {
	orgs, err := s.users.SoleOwnedOrgNames(ctx, u.UserID)
	if err != nil {
		return err
	}
	changed, err := s.store.Suspend(ctx, u.UserID)
	if errors.Is(err, store.ErrLastSuperadmin) {
		s.record(ctx, model.AuditActionSCIMUserSuspendRefused, u, map[string]any{"reason": "last_superadmin"})
		return &SCIMError{Status: http.StatusConflict, Detail: "This is the last active superadmin, so the account wasn't suspended."}
	}
	if err != nil {
		return err
	}
	u.Active = false
	if changed {
		meta := map[string]any{}
		if len(orgs) > 0 {
			meta["sole_owner_of"] = orgs
		}
		s.record(ctx, model.AuditActionSCIMUserSuspend, u, meta)
	}
	return nil
}

// unsuspend leaves a suspension an admin made in place, and still answers active: true, or the identity provider would
// send it again on every sync.
func (s *SCIMService) unsuspend(ctx context.Context, u *model.SCIMUser) error {
	changed, err := s.store.Unsuspend(ctx, u.UserID)
	if err != nil {
		return err
	}
	u.Active = true
	if changed {
		s.record(ctx, model.AuditActionSCIMUserUnsuspend, u, nil)
	}
	return nil
}

// DeleteUser suspends and unlinks the account; only a superadmin deletes one.
func (s *SCIMService) DeleteUser(ctx context.Context, id string) error {
	u, err := s.getUser(ctx, id)
	if err != nil {
		return err
	}
	if err := s.suspend(ctx, u); err != nil {
		return err
	}
	_, left, err := s.unlink(ctx, u.UserID, true)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errSCIMNoUser
		}
		return err
	}
	s.groups.record(ctx, left)
	s.record(ctx, model.AuditActionSCIMUserDelete, u, map[string]any{"user_name": u.UserName, "external_id": u.ExternalID})
	return nil
}

// unlink stores a random password, because an account with none can't be given a reset link.
func (s *SCIMService) unlink(ctx context.Context, userID int64, leaveGroups bool) (string, []model.MembershipChange, error) {
	secret, err := randomHex(32)
	if err != nil {
		return "", nil, err
	}
	hash, err := hashPassword(secret)
	if err != nil {
		return "", nil, err
	}
	return s.store.Unlink(ctx, userID, hash, leaveGroups)
}
