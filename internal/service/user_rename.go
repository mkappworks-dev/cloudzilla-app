package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const MaxHeldNames = 3

var (
	ErrUsernameUnchanged    = errors.New("the account already has that username")
	ErrUserSyncing          = store.ErrUserSyncing
	ErrUserImporting        = store.ErrUserImporting
	ErrUserCreating         = store.ErrUserCreating
	ErrUserRenamed          = store.ErrUserRenamed
	ErrOwnerMoveInterrupted = store.ErrOwnerMoveInterrupted
	ErrTooManyHeldNames     = store.ErrTooManyHeld
	ErrNameNotHeld          = store.ErrNameNotHeld
)

func (s *UserService) WithAccounts(cfg config.AccountsConfig, reposRoot string) *UserService {
	s.accounts, s.reposRoot = cfg, reposRoot
	return s
}

func (s *UserService) UsernameHold() time.Duration { return s.accounts.UsernameHold }

type RenameOptions struct {
	// For renames the account's owner didn't choose, such as an admin's.
	SkipHoldLimit bool
}

// Rename neither confirms nor audits: that is the caller's part.
func (s *UserService) Rename(ctx context.Context, userID int64, newName string, opts RenameOptions) (*model.User, error) {
	u, err := s.store.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}
	if err := ValidateOwnerName(newName); err != nil {
		return nil, err
	}
	if newName == u.Username {
		return nil, ErrUsernameUnchanged
	}
	if !strings.EqualFold(newName, u.Username) {
		if taken, err := s.store.OwnerNameTakenFor(ctx, userID, newName); err != nil {
			return nil, err
		} else if taken {
			return nil, ErrUsernameTaken
		}
	}
	dirs, err := ownerDirs(s.reposRoot, u.Username, newName)
	if err != nil {
		return nil, ErrUsernameTaken
	}
	r := store.UserRename{UserID: userID, Old: u.Username, New: newName, Hold: s.accounts.UsernameHold, MaxHeld: MaxHeldNames}
	if opts.SkipHoldLimit {
		r.MaxHeld = 0
	}
	if err := s.store.Rename(ctx, r, dirs); err != nil {
		if errors.Is(err, store.ErrUserNotRenamed) {
			return nil, fmt.Errorf("rename user: %w", sql.ErrNoRows)
		}
		return nil, err
	}
	notifySecurityChange(s.notices, s.store, userID, "username_renamed", usernameChangedNotice(u.Username))
	return s.store.GetByID(ctx, userID)
}

func usernameChangedNotice(oldName string) func(string) (string, string) {
	return func(username string) (subject, body string) {
		return "Your Cloudzilla username was changed",
			fmt.Sprintf("<p>The Cloudzilla account <strong>@%s</strong> is now <strong>@%s</strong>. Old links and git remotes redirect to the new name.</p>"+
				"<p>If you didn't expect this, tell your administrator.</p>", html.EscapeString(oldName), html.EscapeString(username))
	}
}

func (s *UserService) ResolveAlias(ctx context.Context, name string) (*model.User, error) {
	return s.store.ResolveAlias(ctx, name)
}

func (s *UserService) GetManyByNamedUsers(ctx context.Context, names []string) (map[string]model.User, error) {
	return s.store.GetManyByNamedUsers(ctx, names)
}

func (s *UserService) FormerNames(ctx context.Context, userID int64) ([]model.FormerName, error) {
	return s.store.ListFormerNames(ctx, userID)
}

func (s *UserService) StopNameRedirect(ctx context.Context, userID int64, name string) error {
	return s.store.StopNameRedirect(ctx, userID, name)
}

func (s *UserService) ReleaseName(ctx context.Context, userID int64, name string) error {
	return s.store.ReleaseOwnName(ctx, userID, name)
}
