package model

type AdminUserRow struct {
	User        User
	HasPassword bool
	SSOProvider string
}

const (
	AdminUserRoleSuperadmin = "superadmin"
	AdminUserRoleUser       = "user"

	AdminUserStatusActive    = "active"
	AdminUserStatusSuspended = "suspended"

	AdminUserTwoFactorOn  = "on"
	AdminUserTwoFactorOff = "off"
)

type AdminUserFilter struct {
	Query     string
	Role      string
	Status    string
	TwoFactor string
	Sort      string
	Desc      bool
}

var AdminUserSort = SortSpec{{Key: "created", DescFirst: true}, {Key: "username"}, {Key: "email"}}

type RevokedCredentials struct {
	AccessTokens        int64
	SSHKeys             int64
	GPGKeys             int64
	SSHSigningKeys      int64
	OAuthAuthorizations int64
	Passkeys            int64
}
