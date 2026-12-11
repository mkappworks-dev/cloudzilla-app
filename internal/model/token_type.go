package model

// A JWT's "typ" claim, so a token signed with auth.jwt_secret for one purpose is refused where another belongs.
const (
	TokenTypeSession    = "session"
	TokenTypePending2FA = "2fa_pending"
)
