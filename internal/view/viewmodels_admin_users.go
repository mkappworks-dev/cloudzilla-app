package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type AdminUsersData struct {
	BasePage
	RecoveryGap        bool
	Users              []model.AdminUserRow
	Filter             model.AdminUserFilter
	TotalCount         int
	Page               int
	PerPage            int
	PendingInvitations int
	OrgNames           []string
	OrphanedNames      []model.FormerName
	Confirm            components.ConfirmFactors
}

type AdminInviteFormData struct {
	Email    string
	Error    string
	Org      string
	OrgRole  model.OrgRole
	OrgError string
	OrgNames []string
}

type AdminNewUserFormData struct {
	Username      string
	Email         string
	Name          string
	UsernameError string
	EmailError    string
	Error         string
}

type AdminUserCreatedData struct {
	Username string
	Link     string
}

type AdminInviteCreatedData struct {
	Link               string
	Email              string
	OrgName            string
	OrgRole            model.OrgRole
	PendingInvitations int
}

type AdminUserData struct {
	BasePage
	Detail       service.AdminUserDetail
	Self         bool
	Confirm      components.ConfirmFactors
	EmailEnabled bool
	UsernameHold time.Duration
	HasPackages  bool
}

type AdminResetLinkFragData struct {
	Username  string
	Link      string
	ExpiresAt time.Time
	Notified  bool
}
