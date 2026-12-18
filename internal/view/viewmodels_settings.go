package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

// SettingsData holds template data for the user account settings page.
type SettingsData struct {
	BasePage
	User                model.User
	SSHKeys             []model.SSHKey
	SigningKeys         SigningKeysFragData
	Tokens              []model.AccessToken
	SavedReplies        []model.SavedReply
	OAuthApps           []model.OAuthApp
	OAuthAuthorizations []model.OAuthAuthorization
	TOTPEnabled         bool
	TOTPPendingSecret   string
	TOTPQRCode          string
	BackupCodes         []string
	NewToken            string
	NoreplyEmail        string
	// QuotaSummary is "" when the instance sets no quota for the user.
	QuotaSummary string
	// PackageUsage is "" when it can't be read.
	PackageUsage string
	ProfileSaved bool
	ProfileError string
	// EmailVerificationAvailable is false when no SMTP server is configured.
	EmailVerificationAvailable bool
	// VerificationLinkSent is whether a live link for the current address is out.
	VerificationLinkSent bool
	AdditionalEmails     []model.UserEmail
	// Export is the user's latest export request, nil when they never made one.
	Export *model.AccountExport
	// ExportEmails is whether the user is mailed when an export is ready.
	ExportEmails     bool
	SessionsRevoked  bool
	PasswordChanged  bool
	PasswordError    string
	Confirm          components.ConfirmFactors
	GoogleConfigured bool
	GoogleConnected  bool
	HasPassword      bool
	// Codes from the Google connect flow, shown beside the control rather than atop the page.
	ConnectedAccountsError  string
	ConnectedAccountsNotice string
}

// OAuthAppsFragData holds template data for the OAuth apps list HTMX fragment.
type OAuthAppsFragData struct {
	Apps []model.OAuthApp
	// Set only when rendering the create response: the store keeps a bcrypt hash, so this is the one chance to show it.
	NewClientSecret string
	NewClientID     string
}

// OAuthAuthorizationsFragData holds template data for the authorized OAuth apps HTMX fragment.
type OAuthAuthorizationsFragData struct {
	Authorizations []model.OAuthAuthorization
}

// NotificationsData holds template data for the notifications page.
type NotificationsData struct {
	BasePage
	Groups []model.NotificationGroup

	Filter     string // "inbox", "unread", "read" or "saved"
	Reason     string // a store.NotifReason* value, or empty for any
	Repo       string // "owner/name", or empty for any
	Text       string // search text
	FilterBar  components.ListFilterData
	Page       int
	TotalPages int
	PerPage    int
	Total      int // matching Filter

	InboxCount  int
	UnreadCount int
	ReadCount   int
	SavedCount  int
	All         service.NotifTabCounts // without the reason, repository and text
}

// AdminSettingsData holds template data for the admin settings page.
type AdminSettingsData struct {
	BasePage
	Settings    []model.SiteSetting
	Invitations []model.Invitation
	Terms       string
	// RecoveryContact is the email address or URL the password recovery page offers.
	RecoveryContact string
	// RecoveryGap is set while email is off and no recovery contact exists.
	RecoveryGap bool
	Confirm     components.ConfirmFactors
	SigningKey  AdminSigningKeyFragData
}

// AdminSigningKeyFragData holds template data for the admin "Commit signing" section.
type AdminSigningKeyFragData struct {
	// Sealable is false when security.secret_key is unset.
	Sealable bool
	// Unreadable means the active key was sealed under another security.secret_key.
	Unreadable  bool
	HasKey      bool
	Fingerprint string
	PublicKey   string
	CreatedAt   time.Time
}

// TermsData holds template data for the public terms page.
type TermsData struct {
	BasePage
	HTML string
}

// AdminSettingsFragData holds template data for the admin settings HTMX fragment.
type AdminSettingsFragData struct {
	Settings []model.SiteSetting
}

// AdminInvitationsFragData holds template data for the admin invitations HTMX fragment.
type AdminInvitationsFragData struct {
	Invitations []model.Invitation
}

// SSHKeysFragData is used by the SSH keys fragment.
// SSHKeysFragData holds template data for the SSH keys HTMX fragment.
type SSHKeysFragData struct {
	SSHKeys []model.SSHKey
}

// Tokens list fragment
// TokensListFragData holds template data for the PAT list HTMX fragment.
type TokensListFragData struct {
	Tokens []model.AccessToken
}

// AuditLogData holds data for the admin audit log page.
// AuditLogData holds template data for the audit log page.
type AuditLogData struct {
	BasePage
	Entries    []model.AuditEntry
	Filter     model.AuditFilter
	TotalCount int
	Page       int
	PerPage    int
}

// SSOSettingsData is the view model for GET/POST /admin/sso.
// SSOSettingsData holds template data for the SSO configuration page.
type SSOSettingsData struct {
	BasePage
	LDAPConfig *model.SSOConfig
	SAMLConfig *model.SSOConfig
	// CanEncrypt is false when security.secret_key is unset, so SAML encryption can't be turned on.
	CanEncrypt bool
	// SAMLCallbackURL is this instance's own ACS endpoint, the value the IdP is configured with.
	SAMLCallbackURL string
	Error           string
	Success         string
	Confirm         components.ConfirmFactors
}

// OAuthAuthorizeData holds template data for the OAuth authorization consent page.
type OAuthAuthorizeData struct {
	BasePage
	App         model.OAuthApp
	Scopes      []string
	RedirectURI string
	State       string
	Confirm     components.ConfirmFactors
	Error       string
}

type AdminModeData struct {
	BasePage
	Confirm components.ConfirmFactors
	Next    string
	// TTL is how long admin mode lasts, so the page can say so before it starts.
	TTL time.Duration
}

// SigningKeysFragData holds template data for the signing keys list, the page section and its HTMX fragment.
type SigningKeysFragData struct {
	GPGKeys []model.GPGKey
	SSHKeys []model.SSHSigningKey
	// VerifiedEmails holds the owner's verified addresses, lower-cased.
	VerifiedEmails map[string]bool
	// AuthFingerprints holds the fingerprints of the owner's SSH authentication keys.
	AuthFingerprints map[string]bool
}
