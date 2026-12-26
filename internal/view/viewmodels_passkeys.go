package view

import (
	"slices"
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

// SignsIn reports whether the account can sign in with one of its passkeys.
func (d PasskeysData) SignsIn() bool {
	return d.SignInProvider == "" && slices.ContainsFunc(d.Rows, func(r PasskeyRow) bool { return r.Usable })
}

func SSOProviderName(provider string) string {
	return strings.ToUpper(provider)
}
