package model

type PasswordResetState string

const (
	// Also covers used and replaced links, and links a password change, sign-out-everywhere or email change has
	// revoked.
	PasswordResetInvalid PasswordResetState = "invalid"
	PasswordResetExpired PasswordResetState = "expired"
	PasswordResetPending PasswordResetState = "pending"
	PasswordResetDone    PasswordResetState = "done"
)

const (
	PasswordResetByEmail = "email"
	PasswordResetByAdmin = "admin"
	PasswordResetByCLI   = "cli"
)

// Everything but State is set only while the link is pending.
type PasswordResetLink struct {
	State       PasswordResetState
	UserID      int64
	Username    string
	Email       string
	IssuedBy    string
	TOTPEnabled bool
}
