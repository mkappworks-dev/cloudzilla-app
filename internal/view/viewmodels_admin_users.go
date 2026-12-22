package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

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
	OrgNames           []string
	Confirm            components.ConfirmFactors
}

type AdminInviteFormData struct {
	Email    string
	Error    string
	Org      string
	OrgRole  model.OrgRole
	OrgError string
	// OrgNames fills the Organization picker; Org is kept as a choice even when it is not among them.
	OrgNames []string
}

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

type AdminUserData struct {
	BasePage
	Detail service.AdminUserDetail
	// Self is set when the admin is looking at their own account, which offers no actions.
	Self    bool
	Confirm components.ConfirmFactors
	// EmailEnabled is set when SMTP is configured, so actions that notify the account can say so.
	EmailEnabled bool
}

type AdminResetLinkFragData struct {
	Username  string
	Link      string
	ExpiresAt time.Time
	// Notified is set when SMTP is on, so a notice was sent to the user.
	Notified bool
}
