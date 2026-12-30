package model

import (
	"database/sql"
	"errors"
	"time"
)

// Lives here so the middleware can match it.
var ErrAccountSuspended = errors.New("this account is suspended")

type User struct {
	ID                 int64          `db:"id"               json:"id"`
	Username           string         `db:"username"         json:"username"`
	Email              string         `db:"email"            json:"email"`
	PasswordHash       string         `db:"password_hash"    json:"-"`
	Name               string         `db:"name"             json:"name"`
	Bio                string         `db:"bio"              json:"bio"`
	Company            string         `db:"company"          json:"company"`
	Location           string         `db:"location"         json:"location"`
	AvatarURL          string         `db:"avatar_url"       json:"avatar_url"`
	AvatarKey          string         `db:"avatar_key"       json:"-"`
	OAuthProvider      string         `db:"oauth_provider"   json:"-"`
	OAuthID            string         `db:"oauth_id"         json:"-"`
	IsSuperadmin       bool           `db:"is_superadmin"    json:"-"`
	IsInvited          bool           `db:"is_invited"       json:"-"`
	TOTPSecret         sql.NullString `db:"totp_secret"      json:"-"`
	TOTPEnabled        bool           `db:"totp_enabled"     json:"-"`
	TOTPLastStep       int64          `db:"totp_last_step"   json:"-"`
	TOTPBackupCodes    []string       `db:"-"                json:"-"`
	CreatedAt          time.Time      `db:"created_at"          json:"created_at"`
	UpdatedAt          time.Time      `db:"updated_at"          json:"updated_at"`
	EmailNotifications bool           `db:"email_notifications" json:"-"`
	EmailDigest        string         `db:"email_digest"        json:"-"`
	NotifyPRReview     bool           `db:"notify_pr_review"    json:"-"`
	NotifyMention      bool           `db:"notify_mention"      json:"-"`
	NotifyRunFailures  bool           `db:"notify_run_failures" json:"-"`
	KeepEmailPrivate   bool           `db:"keep_email_private"  json:"-"`
	EmailVerifiedAt    *time.Time     `db:"email_verified_at"   json:"-"`
	SessionVersion     int            `db:"session_version"     json:"-"`
	CodeThemeLight     string         `db:"code_theme_light"    json:"-"`
	CodeThemeDark      string         `db:"code_theme_dark"     json:"-"`
	SuspendedAt        *time.Time     `db:"suspended_at"        json:"-"`
	KeyboardShortcuts  bool           `db:"keyboard_shortcuts"  json:"-"`
}

type LayoutPrefs struct {
	CodeLight, CodeDark string
	AvatarKey           string
	KeyboardShortcuts   bool
}

func (u *User) EmailVerified() bool {
	return u.EmailVerifiedAt != nil
}

func (u *User) Suspended() bool {
	return u.SuspendedAt != nil
}

type SessionState struct {
	Version      int
	Username     string
	IsSuperadmin bool
}

const (
	EmailDigestImmediate = "immediate"
	EmailDigestDaily     = "daily"
	EmailDigestWeekly    = "weekly"
	EmailDigestNever     = "never"
)

// Must stay in step with the users.email_digest CHECK constraint.
var EmailDigestModes = []string{EmailDigestImmediate, EmailDigestDaily, EmailDigestWeekly, EmailDigestNever}

type NotificationPrefs struct {
	EmailNotifications bool
	EmailDigest        string
	NotifyPRReview     bool
	NotifyMention      bool
	NotifyRunFailures  bool
}
