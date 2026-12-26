package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrSCIMConflictChanged    = store.ErrSCIMConflictChanged
	ErrSCIMNoAccount          = store.ErrSCIMNoAccount
	ErrSCIMLDAPAccount        = store.ErrSCIMLDAPAccount
	ErrSCIMAlreadyProvisioned = store.ErrSCIMAlreadyProvisioned
	ErrSCIMSuperadminAlone    = store.ErrSCIMSuperadminAlone
	ErrSCIMUserExists         = store.ErrSCIMUserExists
	ErrNotSAMLLinked          = errors.New("the account isn't linked to SAML")
)

type SCIMLink = store.SCIMLink

func (s *SCIMService) ListConflicts(ctx context.Context) ([]model.SCIMConflict, error) {
	return s.store.ListConflicts(ctx)
}

func (s *SCIMService) Link(ctx context.Context, links []SCIMLink) ([]store.SCIMLinked, error) {
	if len(links) == 0 {
		return nil, ErrSCIMConflictChanged
	}
	linked, err := s.store.Link(ctx, links)
	if err != nil {
		return nil, err
	}
	for _, l := range linked {
		notifySecurityChange(s.notices, s.users, *l.Conflict.UserID, "scim_link", ssoLinkedNotice(l.Conflict.IsSuperadmin))
	}
	return linked, nil
}

func ssoLinkedNotice(superadmin bool) func(string) (string, string) {
	return func(username string) (string, string) {
		how := "Sign in through single sign-on from now on. Your password and Google sign-in no longer work, and every session was signed out."
		if superadmin {
			how = "You can sign in through single sign-on as well as with your password. Every session was signed out."
		}
		return "Your Cloudzilla account was linked to single sign-on",
			fmt.Sprintf("<p>An administrator linked the Cloudzilla account <strong>@%s</strong> to your organization's single sign-on. %s</p>"+
				"<p>If you didn't expect this, tell your administrator.</p>", html.EscapeString(username), how)
	}
}

// Approve returns the account with the identity it had before.
func (s *SCIMService) Approve(ctx context.Context, conflictID int64, seen string) (*model.SCIMUser, *model.SCIMConflict, error) {
	return s.store.ApproveIdentity(ctx, conflictID, seen)
}

// RenameConflict gives the account a username in place of the one SCIM was refused, which newName may be again. SCIM goes
// on following the identity provider only when it is.
func (s *SCIMService) RenameConflict(ctx context.Context, conflictID int64, seen, newName string) (*model.User, *model.SCIMConflict, error) {
	c, err := s.store.GetConflict(ctx, conflictID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrSCIMConflictChanged
	}
	if err != nil {
		return nil, nil, err
	}
	if c.Kind != model.SCIMConflictRename || c.UserID == nil || c.Seen() != seen {
		return nil, nil, ErrSCIMConflictChanged
	}
	u, err := s.user.Rename(ctx, *c.UserID, newName, RenameOptions{SkipHoldLimit: true})
	if err != nil {
		return nil, nil, err
	}
	if newName == c.WantedUsername {
		if err := s.store.SetGivenUsername(ctx, u.ID, newName); err != nil {
			return u, c, err
		}
	}
	return u, c, s.store.DeleteConflict(ctx, c.ID)
}
