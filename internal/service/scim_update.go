package service

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

// ReplaceUser changes only the attributes the body has: Okta's PUT leaves out what it doesn't manage, and reading that as
// "clear it" would drop the externalId.
func (s *SCIMService) ReplaceUser(ctx context.Context, id string, body []byte) (*SCIMUserResource, error) {
	c, err := decodeSCIMUser(body)
	return s.updateUser(ctx, id, c, err)
}

func (s *SCIMService) PatchUser(ctx context.Context, id string, body []byte) (*SCIMUserResource, error) {
	c, err := decodeSCIMUserPatch(body)
	return s.updateUser(ctx, id, c, err)
}

func (s *SCIMService) updateUser(ctx context.Context, id string, c *scimChange, invalid error) (*SCIMUserResource, error) {
	u, err := s.getUser(ctx, id)
	if err != nil {
		return nil, err
	}
	// First, and in a transaction of its own: a leaver loses access even if the rest of the request is refused.
	if c.active != nil && !*c.active {
		if err := s.suspend(ctx, u); err != nil {
			return nil, err
		}
	}
	if invalid != nil {
		return nil, invalid
	}
	next := c.apply(u.SCIMProfile)
	if next.Email != u.Email && !emailRe.MatchString(next.Email) {
		return nil, scimBad("invalidValue", "%q is not an email address.", next.Email)
	}
	if err := s.applyIdentity(ctx, u, next); err != nil {
		return nil, err
	}
	// Only after the identity, so a refused one can't be let back in.
	if c.active != nil && *c.active {
		if err := s.unsuspend(ctx, u); err != nil {
			return nil, err
		}
	}
	if err := s.applyName(ctx, u, next); err != nil {
		return nil, err
	}
	if err := s.applyUsername(ctx, u, next); err != nil {
		return nil, err
	}
	if err := s.applyEmail(ctx, u, next); err != nil {
		return nil, err
	}
	return s.GetUser(ctx, id)
}

func (s *SCIMService) applyIdentity(ctx context.Context, u *model.SCIMUser, next model.SCIMProfile) error {
	if next.UserName == u.UserName && next.ExternalID == u.ExternalID {
		return s.store.ClearUserConflict(ctx, model.SCIMConflictIdentity, u.UserID)
	}
	return s.setIdentity(ctx, u, next, false)
}

// setIdentity refuses a superadmin's new identity unless a superadmin approved it: whoever holds it signs in as them.
func (s *SCIMService) setIdentity(ctx context.Context, u *model.SCIMUser, next model.SCIMProfile, approved bool) error {
	old, err := s.store.SetIdentity(ctx, u.UserID, next, approved)
	switch {
	case errors.Is(err, store.ErrSCIMSuperadmin):
		if err := s.store.RecordConflict(ctx, model.SCIMConflict{
			Kind: model.SCIMConflictIdentity, Reason: model.SCIMReasonSuperadmin, SCIMProfile: next, UserID: &u.UserID,
		}); err != nil {
			return err
		}
		return &SCIMError{Status: http.StatusConflict, Type: "mutability",
			Detail: "A superadmin's userName and externalId change only after an administrator approves it under Single sign-on."}
	case errors.Is(err, store.ErrSCIMUserExists), errors.Is(err, store.ErrSCIMIdentityTaken):
		return scimUniqueness("Another account has that userName or externalId.")
	case errors.Is(err, store.ErrSCIMNoNameID):
		return scimBad("invalidValue", "externalId can't be empty: this instance uses it as the SAML NameID.")
	case err != nil:
		return err
	}
	u.UserName, u.ExternalID = next.UserName, next.ExternalID
	s.record(ctx, model.AuditActionSCIMUserIdentity, u, map[string]any{
		"old_user_name": old.UserName, "user_name": next.UserName, "old_external_id": old.ExternalID, "external_id": next.ExternalID,
	})
	return s.store.ClearUserConflict(ctx, model.SCIMConflictIdentity, u.UserID)
}

func (s *SCIMService) applyName(ctx context.Context, u *model.SCIMUser, next model.SCIMProfile) error {
	if next.Name == u.Name {
		return nil
	}
	changed := next.Name.String() != u.Name.String()
	applied, err := s.store.SetName(ctx, u.UserID, next.Name, changed)
	if err != nil {
		return err
	}
	if applied {
		s.record(ctx, model.AuditActionSCIMUserUpdate, u, map[string]any{"name": next.Name.String()})
	}
	return nil
}

var scimRenameReasons = []struct {
	err    error
	reason string
}{
	{ErrUsernameTaken, model.SCIMReasonUsernameTaken}, {ErrInvalidOwnerName, model.SCIMReasonUsernameInvalid},
	{ErrUserSyncing, model.SCIMReasonRepoSyncing}, {ErrUserImporting, model.SCIMReasonRepoImporting},
	{ErrUserCreating, model.SCIMReasonRepoCreating}, {ErrOwnerMoveInterrupted, model.SCIMReasonMoveInterrupted},
}

// applyUsername never fails the request: the identity is saved, and an error would make the identity provider retry a
// rename that only an admin can settle.
func (s *SCIMService) applyUsername(ctx context.Context, u *model.SCIMUser, next model.SCIMProfile) error {
	wanted := scimUsername(next.UserName)
	if u.GivenUsername == "" || u.Username != u.GivenUsername || wanted == u.Username || u.IsSuperadmin {
		return s.store.ClearUserConflict(ctx, model.SCIMConflictRename, u.UserID)
	}
	old := u.Username
	_, err := s.user.Rename(ctx, u.UserID, wanted, RenameOptions{SkipHoldLimit: true})
	if err != nil {
		reason := model.SCIMReasonRenameUnexpected
		for _, r := range scimRenameReasons {
			if errors.Is(err, r.err) {
				reason = r.reason
				break
			}
		}
		if reason == model.SCIMReasonRenameUnexpected {
			logSCIMFailure("rename", u.UserID, err)
		}
		return s.store.RecordConflict(ctx, model.SCIMConflict{
			Kind: model.SCIMConflictRename, Reason: reason, SCIMProfile: next, UserID: &u.UserID, WantedUsername: wanted,
		})
	}
	u.Username = wanted
	s.record(ctx, model.AuditActionSCIMUserRename, u, map[string]any{"old_username": old, "username": wanted})
	if err := s.store.SetGivenUsername(ctx, u.UserID, wanted); err != nil {
		return err
	}
	return s.store.ClearUserConflict(ctx, model.SCIMConflictRename, u.UserID)
}

func (s *SCIMService) applyEmail(ctx context.Context, u *model.SCIMUser, next model.SCIMProfile) error {
	if next.Email == u.Email {
		return nil
	}
	conflict := func(reason string) error {
		return s.store.RecordConflict(ctx, model.SCIMConflict{
			Kind: model.SCIMConflictEmail, Reason: reason, SCIMProfile: next, UserID: &u.UserID,
		})
	}
	outcome, err := s.store.SetEmail(ctx, u.UserID, next.Email)
	switch {
	case errors.Is(err, store.ErrEmailTaken):
		if err := conflict(model.SCIMReasonEmailTaken); err != nil {
			return err
		}
		return scimUniqueness("Another account has that email address.")
	case err != nil:
		return err
	case outcome == store.SCIMEmailKeptForPassword:
		return conflict(model.SCIMReasonHasPassword)
	case outcome == store.SCIMEmailApplied && !strings.EqualFold(u.AccountEmail, next.Email):
		s.record(ctx, model.AuditActionSCIMUserUpdate, u, map[string]any{"old_email": u.AccountEmail, "email": next.Email})
	}
	return s.store.ClearUserConflict(ctx, model.SCIMConflictEmail, u.UserID)
}
