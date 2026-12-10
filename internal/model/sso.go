package model

import (
	"strings"
	"time"
)

// SSOConfig represents a single provider's configuration row in sso_configs.
type SSOConfig struct {
	ID        int64             `db:"id"         json:"id"`
	Provider  string            `db:"provider"   json:"provider"`
	Config    map[string]string `db:"-"          json:"config"`
	Enabled   bool              `db:"enabled"    json:"enabled"`
	CreatedAt time.Time         `db:"created_at" json:"created_at"`
	UpdatedAt time.Time         `db:"updated_at" json:"updated_at"`
}

// LDAP config map keys.
const (
	LDAPKeyHost       = "host"
	LDAPKeyPort       = "port"         // default "389"
	LDAPKeyBaseDN     = "base_dn"      // e.g. "dc=example,dc=com"
	LDAPKeyBindDNTmpl = "bind_dn_tmpl" // e.g. "uid=%s,ou=people,dc=example,dc=com"
	LDAPKeyUseTLS     = "use_tls"      // "true" / "false"
)

// SAML config map keys.
const (
	SAMLKeyEntityID    = "entity_id"
	SAMLKeyMetadataURL = "metadata_url" // where the settings form once saved the IdP SSO URL; only shown as a fallback
	SAMLKeySSOURL      = "sso_url"      // IdP Single Sign-On endpoint (redirect target for AuthnRequest)
	SAMLKeyACSURL      = "acs_url"      // Assertion Consumer Service URL (our endpoint)
	SAMLKeyCert        = "idp_cert"     // PEM-encoded IdP signing certificate (base64, no headers)
	// SAMLKeyAllowIdPInitiated is "true" to accept responses no request asked for.
	SAMLKeyAllowIdPInitiated = "allow_idp_initiated"
	SAMLKeyNameIDFormat      = "nameid_format" // one of the SAMLNameID* values; empty is unspecified
	SAMLKeyEncryption        = "encryption"    // one of the SAMLEncryption* values; empty is off
	// SAMLKeyEncCert and SAMLKeyEncKey hold the generated encryption keypair: the
	// certificate as base64 DER, the PKCS #8 private key sealed by secretbox, base64.
	SAMLKeyEncCert = "sp_enc_cert"
	SAMLKeyEncKey  = "sp_enc_key"
)

// NameID formats a SAML provider can ask the IdP for.
const (
	SAMLNameIDUnspecified = "unspecified"
	SAMLNameIDEmail       = "emailAddress"
	SAMLNameIDPersistent  = "persistent"
)

// What a SAML provider does with encrypted assertions.
const (
	SAMLEncryptionOff      = "off"
	SAMLEncryptionOptional = "optional"
	SAMLEncryptionRequired = "required"
)

// SAMLEncryptionMode returns config's encryption setting, off when unset.
func SAMLEncryptionMode(config map[string]string) string {
	if m := config[SAMLKeyEncryption]; m != "" {
		return m
	}
	return SAMLEncryptionOff
}

// SAMLNameIDFormat returns config's NameID format, unspecified when unset.
func SAMLNameIDFormat(config map[string]string) string {
	if f := config[SAMLKeyNameIDFormat]; f != "" {
		return f
	}
	return SAMLNameIDUnspecified
}

// ssoRequiredKeys are the settings each provider's sign-in fails without, in
// the order the settings page shows their fields.
var ssoRequiredKeys = map[string][]string{
	"ldap": {LDAPKeyHost, LDAPKeyBindDNTmpl},
	"saml": {SAMLKeyEntityID, SAMLKeySSOURL, SAMLKeyACSURL, SAMLKeyCert},
}

// SSOMissingSettings lists the settings signing in with provider needs that
// config leaves blank.
func SSOMissingSettings(provider string, config map[string]string) []string {
	var missing []string
	for _, k := range ssoRequiredKeys[provider] {
		if strings.TrimSpace(config[k]) == "" {
			missing = append(missing, k)
		}
	}
	return missing
}

// SSOSettingsReady reports whether config has every setting signing in with
// provider needs, which it must before the provider can be on.
func SSOSettingsReady(provider string, config map[string]string) bool {
	_, known := ssoRequiredKeys[provider]
	return known && len(SSOMissingSettings(provider, config)) == 0
}

// Ready reports whether c's saved settings let its provider be turned on.
func (c *SSOConfig) Ready() bool {
	return c != nil && SSOSettingsReady(c.Provider, c.Config)
}
