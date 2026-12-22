package model

type AdminUserRow struct {
	User        User
	HasPassword bool
	// "ldap" or "saml" for an account linked to one, else "".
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

// Empty fields match everything.
type AdminUserFilter struct {
	// Matches part of a username or email, ignoring case.
	Query     string
	Role      string
	Status    string
	TwoFactor string
	// One of AdminUserSort's keys; "" orders by created.
	Sort string
	Desc bool
}

var AdminUserSort = SortSpec{{Key: "created", DescFirst: true}, {Key: "username"}, {Key: "email"}}

type RevokedCredentials struct {
	AccessTokens        int64
	SSHKeys             int64
	GPGKeys             int64
	SSHSigningKeys      int64
	OAuthAuthorizations int64
}
