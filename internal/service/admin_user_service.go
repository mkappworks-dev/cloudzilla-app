package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

var (
	ErrAdminSelf             = errors.New("use your own account settings for this")
	ErrUserSuspended         = store.ErrUserSuspended
	ErrDeleteConfirmMismatch = errors.New("the confirmation doesn't match the username")
)

// Callers have already checked that the actor is a superadmin and confirmed the action with their password.
type AdminUserService struct {
	users    *store.UserStore
	passkeys *store.PasskeyStore
	user     *UserService
	audit    *AuditService
	notices  *EmailService
	resets   *PasswordResetService
	scim     *SCIMService
}

func NewAdminUserService(users *store.UserStore, passkeys *store.PasskeyStore, user *UserService, audit *AuditService) *AdminUserService {
	return &AdminUserService{users: users, passkeys: passkeys, user: user, audit: audit}
}

// Without it, 2FA resets and credential revocations mail no notice.
func (s *AdminUserService) WithSecurityNotices(e *EmailService) *AdminUserService {
	s.notices = e
	return s
}

func (s *AdminUserService) WithPasswordResets(r *PasswordResetService) *AdminUserService {
	s.resets = r
	return s
}

func (s *AdminUserService) WithSCIM(scim *SCIMService) *AdminUserService {
	s.scim = scim
	return s
}

type AdminUserDetail struct {
	model.AdminUserRow
	SCIM *model.SCIMUser
	// SuspendedBySCIM is false for a suspension an admin made.
	SuspendedBySCIM bool
	SoleOwnedOrgs   []string
	FormerNames     []model.FormerName
	Passkeys        int
	LastSignIn      *time.Time
}

func (s *AdminUserService) List(ctx context.Context, f model.AdminUserFilter, page, perPage int) ([]model.AdminUserRow, int, error) {
	return s.users.ListForAdmin(ctx, f, page, perPage)
}

func (s *AdminUserService) Get(ctx context.Context, username string) (*AdminUserDetail, error) {
	row, err := s.users.GetForAdmin(ctx, username)
	if err != nil {
		return nil, err
	}
	d := &AdminUserDetail{AdminUserRow: *row}
	if d.SoleOwnedOrgs, err = s.users.SoleOwnedOrgNames(ctx, row.User.ID); err != nil {
		return nil, err
	}
	if d.FormerNames, err = s.users.ListFormerNames(ctx, row.User.ID); err != nil {
		return nil, err
	}
	if d.Passkeys, err = s.passkeys.Count(ctx, row.User.ID); err != nil {
		return nil, err
	}
	if s.scim != nil {
		if d.SCIM, err = s.scim.ByAccount(ctx, row.User.ID); err != nil {
			return nil, err
		}
	}
	if row.User.Suspended() {
		if d.SuspendedBySCIM, err = s.users.SuspendedBySCIM(ctx, row.User.ID); err != nil {
			return nil, err
		}
	}
	id := row.User.ID
	entries, _, err := s.audit.List(ctx, model.AuditFilter{ActorID: &id, Action: model.AuditActionLogin}, 1, 1)
	if err != nil {
		return nil, fmt.Errorf("admin user last sign-in: %w", err)
	}
	if len(entries) > 0 {
		d.LastSignIn = &entries[0].CreatedAt
	}
	return d, nil
}

func (s *AdminUserService) target(ctx context.Context, actorID int64, username string) (*model.User, error) {
	u, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		return nil, err
	}
	if u.ID == actorID {
		return nil, ErrAdminSelf
	}
	return u, nil
}

func (s *AdminUserService) Suspend(ctx context.Context, actorID int64, username string) (*model.User, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, err
	}
	if _, err := s.users.Suspend(ctx, u.ID); err != nil {
		return nil, err
	}
	return u, nil
}

func (s *AdminUserService) Unsuspend(ctx context.Context, actorID int64, username string) (*model.User, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, err
	}
	if _, err := s.users.Unsuspend(ctx, u.ID); err != nil {
		return nil, err
	}
	return u, nil
}

// Unlink ends SAML sign-in, and SCIM's hold on a provisioned account, and returns the NameID the account had. The
// person can still get back in with a reset link, from an admin or by email, or with a passkey.
func (s *AdminUserService) Unlink(ctx context.Context, actorID int64, username string) (*model.User, string, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, "", err
	}
	nameID, _, err := s.scim.unlink(ctx, u.ID, false)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotSAMLLinked
	}
	if err != nil {
		return nil, "", err
	}
	notifySecurityChange(s.notices, s.users, u.ID, "sso_unlink", ssoUnlinkedNotice)
	return u, nameID, nil
}

func ssoUnlinkedNotice(username string) (subject, body string) {
	return "Your Cloudzilla account was unlinked from single sign-on",
		fmt.Sprintf("<p>An administrator unlinked the Cloudzilla account <strong>@%s</strong> from your organization's single sign-on, and every session was signed out.</p>"+
			"<p>To sign in again, choose “Forgot password” on the sign-in page, or ask your administrator for a reset link. A passkey you added still works.</p>", html.EscapeString(username))
}

func (s *AdminUserService) Promote(ctx context.Context, actorID int64, username string) (*model.User, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, err
	}
	if err := s.users.Promote(ctx, u.ID); err != nil {
		return nil, err
	}
	return u, nil
}

func (s *AdminUserService) Demote(ctx context.Context, actorID int64, username string) (*model.User, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, err
	}
	if err := s.users.Demote(ctx, u.ID); err != nil {
		return nil, err
	}
	return u, nil
}

func (s *AdminUserService) ResetTOTP(ctx context.Context, actorID int64, username string) (*model.User, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, err
	}
	if err := s.resetTOTP(ctx, u); err != nil {
		return nil, err
	}
	notifySecurityChange(s.notices, s.users, u.ID, "admin_totp_reset", adminTOTPResetNotice)
	return u, nil
}

// ResetTOTPOffline is ResetTOTP for cz-admin, which has no acting admin; the caller mails SendTOTPResetNotice.
func (s *AdminUserService) ResetTOTPOffline(ctx context.Context, username string) (*model.User, bool, error) {
	u, err := s.users.GetByUsernameWithTOTP(ctx, username)
	if err != nil {
		return nil, false, err
	}
	if !u.TOTPEnabled {
		return u, false, nil
	}
	if err := s.resetTOTP(ctx, u); err != nil {
		return nil, false, err
	}
	return u, true, nil
}

// SendTOTPResetNotice mails ResetTOTP's notice and waits for the send.
func (s *AdminUserService) SendTOTPResetNotice(ctx context.Context, userID int64) error {
	return sendSecurityNotice(ctx, s.notices, s.users, userID, adminTOTPResetNotice)
}

func (s *AdminUserService) resetTOTP(ctx context.Context, u *model.User) error {
	if err := s.users.SetTOTPEnabled(ctx, u.ID, false, ""); err != nil {
		return fmt.Errorf("admin reset totp: %w", err)
	}
	return nil
}

func (s *AdminUserService) RemovePasskeys(ctx context.Context, actorID int64, username string) (*model.User, int64, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, 0, err
	}
	n, err := s.passkeys.DeleteAll(ctx, u.ID)
	if err != nil {
		return nil, 0, err
	}
	if n == 0 {
		return nil, 0, ErrPasskeyNotFound
	}
	notifySecurityChange(s.notices, s.users, u.ID, "admin_passkeys_remove", adminPasskeysRemovedNotice)
	return u, n, nil
}

// RemovePasskeysOffline is RemovePasskeys for cz-admin, which has no acting admin; the caller mails
// SendPasskeysRemovedNotice. It returns how many were removed, which may be none.
func (s *AdminUserService) RemovePasskeysOffline(ctx context.Context, username string) (*model.User, int64, error) {
	u, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		return nil, 0, err
	}
	n, err := s.passkeys.DeleteAll(ctx, u.ID)
	return u, n, err
}

func (s *AdminUserService) CountPasskeys(ctx context.Context, userID int64) (int, error) {
	return s.passkeys.Count(ctx, userID)
}

// SendPasskeysRemovedNotice mails RemovePasskeys's notice and waits for the send.
func (s *AdminUserService) SendPasskeysRemovedNotice(ctx context.Context, userID int64) error {
	return sendSecurityNotice(ctx, s.notices, s.users, userID, adminPasskeysRemovedNotice)
}

func (s *AdminUserService) RevokeCredentials(ctx context.Context, actorID int64, username string) (*model.User, model.RevokedCredentials, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, model.RevokedCredentials{}, err
	}
	revoked, err := s.users.RevokeCredentials(ctx, u.ID)
	if err != nil {
		return nil, model.RevokedCredentials{}, err
	}
	notifySecurityChange(s.notices, s.users, u.ID, "admin_credentials_revoke", adminCredentialsRevokedNotice)
	return u, revoked, nil
}

// The caller sends NotifyPasswordResetLink once the link is recorded.
func (s *AdminUserService) IssuePasswordResetLink(ctx context.Context, actorID int64, username string) (*model.User, string, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, "", err
	}
	link, err := s.resets.IssueLink(ctx, u.ID, model.PasswordResetByAdmin)
	if err != nil {
		return nil, "", err
	}
	return u, link, nil
}

// A failure to issue the link returns the account too, so the caller can say it exists.
func (s *AdminUserService) CreateUser(ctx context.Context, username, email, name string) (*model.User, string, error) {
	u, err := s.user.CreateByAdmin(ctx, username, email, name)
	if err != nil {
		return nil, "", err
	}
	link, err := s.resets.IssueLink(ctx, u.ID, model.PasswordResetByAdmin)
	if err != nil {
		return u, "", fmt.Errorf("create user: issue link: %w", err)
	}
	return u, link, nil
}

// NotifyPasswordResetLink tells the user a link was issued, without the link.
func (s *AdminUserService) NotifyPasswordResetLink(userID int64) {
	notifySecurityChange(s.notices, s.users, userID, "admin_password_reset_link", adminPasswordResetLinkNotice)
}

func (s *AdminUserService) Delete(ctx context.Context, actorID int64, username, confirm string) (*model.User, error) {
	if strings.TrimSpace(confirm) != username {
		return nil, ErrDeleteConfirmMismatch
	}
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, err
	}
	if err := s.user.DeleteUser(ctx, u.ID); err != nil {
		return nil, err
	}
	return u, nil
}

func (s *AdminUserService) Rename(ctx context.Context, actorID int64, username, newName string) (*model.User, error) {
	u, err := s.target(ctx, actorID, username)
	if err != nil {
		return nil, err
	}
	return s.user.Rename(ctx, u.ID, newName, RenameOptions{SkipHoldLimit: true})
}

func (s *AdminUserService) OrphanedNames(ctx context.Context) ([]model.FormerName, error) {
	return s.users.ListOrphanedHolds(ctx)
}

// ReleaseName returns the id of the account the name belonged to, 0 when that account is gone.
func (s *AdminUserService) ReleaseName(ctx context.Context, name string) (int64, error) {
	return s.users.ReleaseAnyName(ctx, name)
}

func adminTOTPResetNotice(username string) (subject, body string) {
	return "An administrator turned off two-factor authentication for your Cloudzilla account",
		fmt.Sprintf("<p>An administrator turned off two-factor authentication for <strong>@%s</strong>. Signing in now needs only your password or sign-in provider.</p>"+
			"<p>Turn it back on under Account settings → Security. If you didn't ask for this, tell your administrator.</p>", html.EscapeString(username))
}

func adminPasskeysRemovedNotice(username string) (subject, body string) {
	return "An administrator removed the passkeys of your Cloudzilla account",
		fmt.Sprintf("<p>An administrator removed every passkey of <strong>@%s</strong>. Your password, sign-in provider and two-factor authentication stay as they are.</p>"+
			"<p>Add new passkeys under Account settings → Security. If you didn't ask for this, tell your administrator.</p>", html.EscapeString(username))
}

func adminCredentialsRevokedNotice(username string) (subject, body string) {
	return "An administrator revoked your Cloudzilla tokens and keys",
		fmt.Sprintf("<p>An administrator deleted the personal access tokens, SSH keys, signing keys, passkeys and app authorizations of <strong>@%s</strong>, and signed it out everywhere.</p>"+
			"<p>Sign in again and create new ones as needed.</p>", html.EscapeString(username))
}

func adminPasswordResetLinkNotice(username string) (subject, body string) {
	return "An administrator issued a password reset link for your Cloudzilla account",
		fmt.Sprintf("<p>An administrator issued a link that sets a new password for <strong>@%s</strong>. They will pass it on to you. It works once, within 24 hours, and your password stays the same until it is used.</p>"+
			"<p>If you didn't ask for this, tell your administrator.</p>", html.EscapeString(username))
}
