package model

// AdminUserRow is an account as the admin user pages show it.
type AdminUserRow struct {
	User        User
	HasPassword bool
	// SSOProvider is "ldap" or "saml" for an account linked to one, else "".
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

// AdminUserFilter narrows /admin/users. Empty fields match everything.
type AdminUserFilter struct {
	// Query matches part of a username or email, ignoring case.
	Query     string
	Role      string
	Status    string
	TwoFactor string
	// Sort is one of AdminUserSort's keys; "" orders by created.
	Sort string
	Desc bool
}

// AdminUserSort lists the columns /admin/users sorts by.
var AdminUserSort = SortSpec{{Key: "created", DescFirst: true}, {Key: "username"}, {Key: "email"}}

// RevokedCredentials counts what an admin's "revoke tokens and keys" deleted.
type RevokedCredentials struct {
	AccessTokens        int64
	SSHKeys             int64
	GPGKeys             int64
	SSHSigningKeys      int64
	OAuthAuthorizations int64
}
