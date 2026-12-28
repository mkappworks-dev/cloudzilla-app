package view

import (
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
)

type SettingsData struct {
	BasePage
	Profile                    ProfileHeader
	User                       model.User
	SSHKeys                    []model.SSHKey
	SigningKeys                SigningKeysFragData
	Imported                   []model.ImportedContribution
	FormerNames                []model.FormerName
	UsernameHold               time.Duration
	HasPackages                bool
	Tokens                     []model.AccessToken
	SavedReplies               []model.SavedReply
	OAuthApps                  []model.OAuthApp
	OAuthAuthorizations        []model.OAuthAuthorization
	TOTPEnabled                bool
	TOTPPendingSecret          string
	TOTPQRCode                 string
	BackupCodes                []string
	Passkeys                   PasskeysData
	NewToken                   string
	NoreplyEmail               string
	QuotaSummary               string
	PackageUsage               string
	ProfileSaved               bool
	ProfileError               string
	EmailVerificationAvailable bool
	VerificationLinkSent       bool
	AdditionalEmails           []model.UserEmail
	Export                     *model.AccountExport
	ExportEmails               bool
	SessionsRevoked            bool
	PasswordChanged            bool
	PasswordError              string
	Confirm                    components.ConfirmFactors
	GoogleConfigured           bool
	GoogleConnected            bool
	HasPassword                bool
	ConnectedAccountsError     string
	ConnectedAccountsNotice    string
}

type OAuthAppsFragData struct {
	Apps []model.OAuthApp
	// Set only when rendering the create response: the store keeps a bcrypt hash, so this is the one chance to show it.
	NewClientSecret string
	NewClientID     string
}

type OAuthAuthorizationsFragData struct {
	Authorizations []model.OAuthAuthorization
}

type NotificationsData struct {
	BasePage
	Groups []model.NotificationGroup

	Filter     string
	Reason     string
	Repo       string
	Text       string
	FilterBar  components.ListFilterData
	Page       int
	TotalPages int
	PerPage    int
	Total      int

	InboxCount  int
	UnreadCount int
	ReadCount   int
	SavedCount  int
	All         service.NotifTabCounts // without the reason, repository and text
}

type AdminSettingsData struct {
	BasePage
	Settings []model.SiteSetting
	// The server's configuration turned code navigation off, so its switch can't turn it on.
	CodeNavigationLocked bool
	Invitations          []model.Invitation
	Terms                string
	RecoveryContact      string
	RecoveryGap          bool
	Confirm              components.ConfirmFactors
	SigningKey           AdminSigningKeyFragData
	// BadBaseURL is server.base_url when passkeys are off because of it, and empty otherwise.
	BadBaseURL string
	// PasskeysElsewhere counts passkeys made for other hostnames than PasskeyHost.
	PasskeysElsewhere int
	PasskeyOldHosts   []string
	PasskeyHost       string
}

type AdminSigningKeyFragData struct {
	Sealable bool
	// Unreadable means the active key was sealed under another security.secret_key.
	Unreadable  bool
	HasKey      bool
	Fingerprint string
	PublicKey   string
	CreatedAt   time.Time
}

type TermsData struct {
	BasePage
	HTML string
}

type AdminSettingsFragData struct {
	Settings             []model.SiteSetting
	CodeNavigationLocked bool
}

type AdminInvitationsFragData struct {
	Invitations []model.Invitation
}

type SSHKeysFragData struct {
	SSHKeys []model.SSHKey
}

type TokensListFragData struct {
	Tokens []model.AccessToken
}

type AuditLogData struct {
	BasePage
	Entries    []model.AuditEntry
	Filter     model.AuditFilter
	TotalCount int
	Page       int
	PerPage    int
}

type SSOSettingsData struct {
	BasePage
	LDAPConfig      *model.SSOConfig
	SAMLConfig      *model.SSOConfig
	CanEncrypt      bool
	SAMLCallbackURL string
	SCIM            service.SCIMSettings
	SCIMBaseURL     string
	Groups          service.GroupMappingPage
	Error           string
	Success         string
	Confirm         components.ConfirmFactors
}

type SCIMTokensFragData struct {
	Tokens  []model.SCIMToken
	Created string
}

func (SCIMTokensFragData) Expired(t model.SCIMToken) bool { return t.Expired(time.Now()) }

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
	TTL     time.Duration
}

type SigningKeysFragData struct {
	GPGKeys []model.GPGKey
	SSHKeys []model.SSHSigningKey
	// VerifiedEmails is keyed by lower-cased address.
	VerifiedEmails   map[string]bool
	AuthFingerprints map[string]bool
}
