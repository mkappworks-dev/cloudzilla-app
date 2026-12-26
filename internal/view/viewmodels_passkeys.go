package view

import (
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type PasskeyRow struct {
	model.Passkey
	Usable bool
}

type PasskeysData struct {
	Rows []PasskeyRow
	Off  bool
	// The one address passkeys work at; empty while Off.
	Origin string
	// "ldap" or "saml" when the account has to sign in there and not with a passkey.
	SignInProvider string
}

func (d PasskeysData) Full() bool { return len(d.Rows) >= model.MaxPasskeysPerUser }

// PasskeyHost is how pages show the origin.
func PasskeyHost(origin string) string {
	_, host, _ := strings.Cut(origin, "://")
	return host
}

func SSOProviderName(provider string) string {
	return strings.ToUpper(provider)
}
