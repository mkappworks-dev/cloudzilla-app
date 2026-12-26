package model

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

const (
	SSOProviderSAML   = "saml"
	SSOProviderSCIM   = "scim"
	SSOProviderGroups = "groups"
)

const (
	SCIMTokenPrefix = "czs_"
	// Two, so one can replace the other without a gap.
	SCIMMaxTokens = 2
)

// The SCIM field that holds the SAML NameID.
const (
	SCIMKeyNameIDField   = "nameid_field"
	SCIMNameIDUserName   = "userName"
	SCIMNameIDExternalID = "externalId"
)

func SCIMNameIDField(config map[string]string) string {
	if config[SCIMKeyNameIDField] == SCIMNameIDExternalID {
		return SCIMNameIDExternalID
	}
	return SCIMNameIDUserName
}

type SCIMToken struct {
	ID          int64
	Name        string
	CreatedByID *int64
	CreatedBy   string
	CreatedAt   time.Time
	ExpiresAt   *time.Time
	LastUsedAt  *time.Time
}

func (t SCIMToken) Expired(now time.Time) bool { return t.ExpiresAt != nil && !t.ExpiresAt.After(now) }

type SCIMName struct {
	Display   string `json:"display,omitempty"`
	Formatted string `json:"formatted,omitempty"`
	Given     string `json:"given,omitempty"`
	Family    string `json:"family,omitempty"`
}

func (n SCIMName) String() string {
	for _, s := range []string{n.Display, n.Formatted, n.Given + " " + n.Family} {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

// SCIMProfile is a person as the identity provider describes them.
type SCIMProfile struct {
	UserName   string
	ExternalID string
	Email      string
	Name       SCIMName
	Active     bool
}

func (p SCIMProfile) NameID(field string) string {
	if field == SCIMNameIDExternalID {
		return p.ExternalID
	}
	return p.UserName
}

type SCIMUser struct {
	ID string
	SCIMProfile
	GivenUsername string
	CreatedAt     time.Time
	UpdatedAt     time.Time

	// The account as it is now.
	UserID       int64
	Username     string
	AccountEmail string
	IsSuperadmin bool
	HasPassword  bool
}

// SCIMIdentitiesSeen identifies the sign-in identities an admin was shown, as SCIMConflict.Seen does for a conflict.
func SCIMIdentitiesSeen(users []SCIMUser) string {
	ids := make([][]string, len(users))
	for i, u := range users {
		ids[i] = []string{u.ID, u.UserName, u.ExternalID}
	}
	b, _ := json.Marshal(ids)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

const (
	SCIMConflictCreate   = "create"
	SCIMConflictIdentity = "identity"
	SCIMConflictRename   = "rename"
	SCIMConflictEmail    = "email"
)

// Why SCIM was refused; the settings page has the words for each.
const (
	SCIMReasonEmailTaken       = "email_taken"
	SCIMReasonUsernameTaken    = "username_taken"
	SCIMReasonUsernameInvalid  = "username_invalid"
	SCIMReasonSuperadmin       = "superadmin"
	SCIMReasonHasPassword      = "has_password"
	SCIMReasonRepoSyncing      = "repo_syncing"
	SCIMReasonRepoImporting    = "repo_importing"
	SCIMReasonRepoCreating     = "repo_creating"
	SCIMReasonMoveInterrupted  = "move_interrupted"
	SCIMReasonRenameUnexpected = "rename_failed"
)

type SCIMConflict struct {
	ID     int64
	Kind   string
	Reason string
	SCIMProfile
	WantedUsername string
	CreatedAt      time.Time
	LastSeenAt     time.Time

	UserID           *int64
	Username         string
	AccountEmail     string
	HasEmail         bool // the account has the address the identity provider sent
	EmailVerified    bool // and proved it
	IsSuperadmin     bool
	SSOProvider      string
	SSOID            string
	AccountCreatedAt *time.Time
	LastSignIn       *time.Time
}

// Seen identifies what the row and its account said when an admin looked at them, so that a decision can't land on
// changed ones.
func (c SCIMConflict) Seen() string {
	name, _ := json.Marshal(c.Name)
	uid := ""
	if c.UserID != nil {
		uid = strconv.FormatInt(*c.UserID, 10)
	}
	b, _ := json.Marshal([]string{c.Kind, c.UserName, c.ExternalID, c.Email, string(name), strconv.FormatBool(c.Active), c.WantedUsername, uid,
		strconv.FormatBool(c.IsSuperadmin), c.SSOProvider, c.SSOID, c.AccountEmail, strconv.FormatBool(c.EmailVerified)})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type scimTokenKey struct{}

func WithSCIMToken(ctx context.Context, t *SCIMToken) context.Context {
	return context.WithValue(ctx, scimTokenKey{}, t)
}

func SCIMTokenFrom(ctx context.Context) *SCIMToken {
	t, _ := ctx.Value(scimTokenKey{}).(*SCIMToken)
	return t
}

// SCIMTerm is one equality of a filter; Field is a name the store maps to a column.
type SCIMTerm struct{ Field, Value string }

const (
	SCIMFieldID          = "id"
	SCIMFieldUserName    = "userName"
	SCIMFieldExternalID  = "externalId"
	SCIMFieldDisplayName = "displayName"
	SCIMFieldMember      = "member"
)

type SCIMQuery struct {
	Terms []SCIMTerm
	// Offset is from 0; a Limit of 0 counts only.
	Offset, Limit int
}
