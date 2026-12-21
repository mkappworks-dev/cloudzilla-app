package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// AdminUsersData is the view model for GET /admin/users.
type AdminUsersData struct {
	BasePage
	// RecoveryGap is set while email is off and no recovery contact exists.
	RecoveryGap bool
	Users       []model.AdminUserRow
	Filter      model.AdminUserFilter
	TotalCount  int
	Page        int
	PerPage     int
	// PendingInvitations counts the invitations whose link still works.
	PendingInvitations int
	OrgNames           []string // for the Invite dialog's Organization picker
	Confirm            components.ConfirmFactors
}

// AdminInviteFormData is the Users page's Invite dialog form, re-rendered with Error when refused.
type AdminInviteFormData struct {
	Email    string
	Error    string
	Org      string
	OrgRole  model.OrgRole
	OrgError string
	// OrgNames fills the Organization picker; Org is kept as a choice even when it is not among them.
	OrgNames []string
}

// AdminNewUserFormData is the Users page's New user dialog form, re-rendered with a field's error when refused.
type AdminNewUserFormData struct {
	Username      string
	Email         string
	Name          string
	UsernameError string
	EmailError    string
	// Error is a refusal that belongs to no one field.
	Error string
}

type AdminUserCreatedData struct {
	Username string
	Link     string
}

type AdminInviteCreatedData struct {
	Link               string
	Email              string
	OrgName            string // "" when the link joins no organization
	OrgRole            model.OrgRole
	PendingInvitations int
}

// AdminUserData is the view model for GET /admin/users/{username}.
type AdminUserData struct {
	BasePage
	Detail service.AdminUserDetail
	// Self is set when the admin is looking at their own account, which offers no actions.
	Self    bool
	Confirm components.ConfirmFactors
	// EmailEnabled is set when SMTP is configured, so actions that notify the account can say so.
	EmailEnabled bool
}

// AdminResetLinkFragData is the response to POST
// /api/admin/users/{username}/password-reset-link.
type AdminResetLinkFragData struct {
	Username  string
	Link      string
	ExpiresAt time.Time
	// Notified is set when SMTP is on, so a notice was sent to the user.
	Notified bool
}
