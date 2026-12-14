package handler

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestReauthFailedCode_NamesWhatTheFormAsked(t *testing.T) {
	cases := []struct {
		name string
		f    components.ConfirmFactors
		want string
	}{
		{"password only", components.ConfirmFactors{Password: true}, "reauth_failed_password"},
		{"directory password", components.ConfirmFactors{Directory: true}, "reauth_failed_password"},
		{"password and two-factor", components.ConfirmFactors{Password: true, Code: true}, "reauth_failed"},
		{"emailed code", components.ConfirmFactors{Email: true}, "reauth_failed_code"},
		{"two-factor only", components.ConfirmFactors{Code: true}, "reauth_failed_code"},
		{"nothing known", components.ConfirmFactors{}, "reauth_failed"},
	}
	for _, c := range cases {
		if got := reauthFailedCode(c.f); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if got := pages.SettingsErrorMessage("reauth_failed_password"); got != "Your password was incorrect. Nothing was changed." {
		t.Errorf("password message: %q", got)
	}
}
