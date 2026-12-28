package pages_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

var (
	formTag      = regexp.MustCompile(`(?s)<form[^>]*>.*?</form>`)
	passwordName = regexp.MustCompile(`name="password"`)
	hxInclude    = regexp.MustCompile(`hx-include="#([^"]*)"`)
)

// The admin pages ask for the password in the identity dialog, not inline, so
// every form that needs it must opt in and none may carry its own field.
func TestAdminPages_ConfirmInTheIdentityDialog(t *testing.T) {
	confirm := components.ConfirmFactors{Password: true}
	cases := map[string]struct {
		page      templ.Component
		confirmed []string
	}{
		"settings": {
			page: pages.AdminSettings(view.AdminSettingsData{
				Settings: []model.SiteSetting{{Key: "allow_login", Value: "true"}, {Key: "allow_registration", Value: "false"}},
				Confirm:  confirm,
			}),
			confirmed: []string{`hx-post="/api/v1/admin/settings"`, `hx-post="/api/v1/admin/invitations"`, `hx-post="/api/v1/admin/users/verify-email"`},
		},
		"access policies": {
			page: pages.AdminAccessPolicies(view.AdminAccessPoliciesData{
				Allowlist: view.IPAllowlistFragData{
					ClientIP: "203.0.113.7", EnabledCount: 1, ClientAllowed: true,
					Rows: []view.IPAllowlistRow{
						{IPAllowlistRule: model.IPAllowlistRule{ID: 1, CIDR: "203.0.113.0/24", Enabled: true}, CoversClient: true},
						{IPAllowlistRule: model.IPAllowlistRule{ID: 2, CIDR: "2001:db8::/32"}},
					},
				},
				Confirm: confirm,
			}),
			confirmed: []string{
				`hx-post="/api/v1/admin/ip-allowlist"`,
				`hx-post="/api/v1/admin/ip-allowlist/1/disable"`, `hx-post="/api/v1/admin/ip-allowlist/1/delete"`,
				`hx-post="/api/v1/admin/ip-allowlist/2/enable"`, `hx-post="/api/v1/admin/ip-allowlist/2/delete"`,
			},
		},
		"sso": {
			page: pages.SSOSettings(view.SSOSettingsData{
				LDAPConfig: &model.SSOConfig{Provider: "ldap", Config: map[string]string{model.LDAPKeyHost: "h", model.LDAPKeyBindDNTmpl: "uid=%s"}},
				SAMLConfig: &model.SSOConfig{Provider: "saml", Enabled: true},
				Confirm:    confirm,
			}),
			confirmed: []string{
				`id="sso-ldap-form"`, `id="sso-saml-form"`, `id="sso-ldap-test-form"`, `id="sso-saml-test-form"`,
				`hx-post="/api/v1/admin/sso/ldap/enabled"`, `hx-post="/api/v1/admin/sso/saml/enabled"`,
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var sb strings.Builder
			if err := tc.page.Render(context.Background(), &sb); err != nil {
				t.Fatalf("render: %v", err)
			}
			out := sb.String()
			if !strings.Contains(out, `<dialog id="cz-identity-dialog"`) {
				t.Error("no identity dialog")
			}
			// A form may include another confirmed form's settings, never a field outside the dialog's flow.
			if strings.Count(out, "hx-include=") != len(hxInclude.FindAllString(out, -1)) {
				t.Error("an hx-include names something other than a form by id")
			}
			for _, m := range hxInclude.FindAllStringSubmatch(out, -1) {
				target := regexp.MustCompile(`<form(?:[^>"]|"[^"]*")*id="` + regexp.QuoteMeta(m[1]) + `"(?:[^>"]|"[^"]*")*>`).FindString(out)
				if !strings.Contains(target, "data-confirm-identity=") {
					t.Errorf("hx-include=%q pulls in something other than a confirmed form", "#"+m[1])
				}
			}
			dialog := out[strings.Index(out, `<dialog id="cz-identity-dialog"`):]
			dialog, _, _ = strings.Cut(dialog, "</dialog>")
			for _, form := range formTag.FindAllString(out, -1) {
				if passwordName.MatchString(form) && !strings.Contains(dialog, form) {
					t.Errorf("form outside the dialog has its own password field:\n%s", form)
				}
			}
			for _, marker := range tc.confirmed {
				tag := regexp.MustCompile(`<form(?:[^>"]|"[^"]*")*`+regexp.QuoteMeta(marker)+`(?:[^>"]|"[^"]*")*>`).FindAllString(out, -1)
				if len(tag) == 0 {
					t.Errorf("no form with %s", marker)
				}
				for _, f := range tag {
					if !strings.Contains(f, "data-confirm-identity=") {
						t.Errorf("form does not ask for confirmation: %s", f)
					}
				}
			}
		})
	}
}

func TestAdminSettings_FlagsAreSwitches(t *testing.T) {
	var sb strings.Builder
	data := view.AdminSettingsData{
		Settings:             []model.SiteSetting{{Key: "allow_login", Value: "true"}, {Key: "allow_registration", Value: "false"}, {Key: "code_navigation", Value: "true"}},
		CodeNavigationLocked: true,
	}
	if err := pages.AdminSettings(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := sb.String()

	for key, on := range map[string]bool{"allow_login": true, "allow_registration": false, "code_navigation": false} {
		sw := regexp.MustCompile(`<input[^>]*id="setting-` + key + `"[^>]*>`).FindString(out)
		if !strings.Contains(sw, `role="switch"`) {
			t.Errorf("%s is not a switch: %q", key, sw)
			continue
		}
		if got := regexp.MustCompile(`\schecked[\s/>]`).MatchString(sw); got != on {
			t.Errorf("%s checked = %v, want %v", key, got, on)
		}
	}
	if strings.Contains(out, ">Enable<") || strings.Contains(out, ">Disable<") {
		t.Error("Enable/Disable buttons are still rendered")
	}
	assertSwitchesInLabels(t, out)
}

// The switch's input is sr-only, so its visible track takes clicks only
// through an enclosing <label>.
func assertSwitchesInLabels(t *testing.T, out string) {
	t.Helper()
	switches := regexp.MustCompile(`role="switch"`).FindAllStringIndex(out, -1)
	if len(switches) == 0 {
		t.Fatal("no switches rendered")
	}
	for _, sw := range switches {
		before := out[:sw[0]]
		if strings.LastIndex(before, "<label") <= strings.LastIndex(before, "</label>") {
			t.Errorf("switch outside a <label>: …%s", out[max(0, sw[0]-160):sw[1]])
		}
	}
}
