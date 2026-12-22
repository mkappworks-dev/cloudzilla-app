package model

import (
	"strings"
	"time"
)

type SSOConfig struct {
	ID        int64             `db:"id"         json:"id"`
	Provider  string            `db:"provider"   json:"provider"`
	Config    map[string]string `db:"-"          json:"config"`
	Enabled   bool              `db:"enabled"    json:"enabled"`
	CreatedAt time.Time         `db:"created_at" json:"created_at"`
	UpdatedAt time.Time         `db:"updated_at" json:"updated_at"`
}

const (
	LDAPKeyHost       = "host"
	LDAPKeyPort       = "port"
	LDAPKeyBaseDN     = "base_dn"
	LDAPKeyBindDNTmpl = "bind_dn_tmpl" // e.g. "uid=%s,ou=people,dc=example,dc=com"
	LDAPKeyUseTLS     = "use_tls"      // "true" / "false"
	// One "role: group DN" per line; while it is set the Directory decides LDAP accounts' instance role.
	LDAPKeyGroupMap = "group_map"
	// Minutes between background role syncs; empty or 0 is off.
	LDAPKeySyncInterval = "sync_interval_minutes"
	LDAPKeySyncBindDN   = "sync_bind_dn"
	// The sync account's password sealed by secretbox, base64.
	LDAPKeySyncPassword = "sync_password"
)

const (
	LDAPRoleSuperadmin = "superadmin"
	LDAPRoleUser       = "user"
)

// In minutes.
const LDAPMinSyncInterval = 5

const (
	SAMLKeyEntityID    = "entity_id"
	SAMLKeyMetadataURL = "metadata_url" // where the settings form once saved the IdP SSO URL; only shown as a fallback
	SAMLKeySSOURL      = "sso_url"
	SAMLKeyACSURL      = "acs_url"
	SAMLKeyCert        = "idp_cert" // IdP signing certificate, as PEM or bare base64 DER
	// "true" accepts responses no request asked for.
	SAMLKeyAllowIdPInitiated = "allow_idp_initiated"
	SAMLKeyNameIDFormat      = "nameid_format" // one of the SAMLNameID* values; empty is unspecified
	SAMLKeyEncryption        = "encryption"    // one of the SAMLEncryption* values; empty is off
	// The generated encryption keypair: the certificate as base64 DER, the PKCS #8 private key sealed by secretbox,
	// base64.
	SAMLKeyEncCert = "sp_enc_cert"
	SAMLKeyEncKey  = "sp_enc_key"
)

const (
	SAMLNameIDUnspecified = "unspecified"
	SAMLNameIDEmail       = "emailAddress"
	SAMLNameIDPersistent  = "persistent"
)

const (
	SAMLEncryptionOff      = "off"
	SAMLEncryptionOptional = "optional"
	SAMLEncryptionRequired = "required"
)

func SAMLEncryptionMode(config map[string]string) string {
	if m := config[SAMLKeyEncryption]; m != "" {
		return m
	}
	return SAMLEncryptionOff
}

func SAMLNameIDFormat(config map[string]string) string {
	if f := config[SAMLKeyNameIDFormat]; f != "" {
		return f
	}
	return SAMLNameIDUnspecified
}

// The settings each provider's sign-in fails without, in the order the settings page shows their fields.
var ssoRequiredKeys = map[string][]string{
	"ldap": {LDAPKeyHost, LDAPKeyBindDNTmpl},
	"saml": {SAMLKeyEntityID, SAMLKeySSOURL, SAMLKeyACSURL, SAMLKeyCert},
}

func SSOMissingSettings(provider string, config map[string]string) []string {
	var missing []string
	for _, k := range ssoRequiredKeys[provider] {
		if strings.TrimSpace(config[k]) == "" {
			missing = append(missing, k)
		}
	}
	return missing
}

func SSOSettingsReady(provider string, config map[string]string) bool {
	_, known := ssoRequiredKeys[provider]
	return known && len(SSOMissingSettings(provider, config)) == 0
}

func (c *SSOConfig) Ready() bool {
	return c != nil && SSOSettingsReady(c.Provider, c.Config)
}

type SSOAccount struct {
	UserID       int64
	Username     string
	SSOID        string
	IsSuperadmin bool
	Suspended    bool
}

type SSOCheck struct {
	OK   bool
	Text string
}
