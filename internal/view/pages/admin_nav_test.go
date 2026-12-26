package pages_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestAdminPages_LinkEachOther(t *testing.T) {
	adminPages := map[string]templ.Component{
		"/admin/settings":        pages.AdminSettings(view.AdminSettingsData{}),
		"/admin/audit-log":       pages.AuditLog(view.AuditLogData{Page: 1, PerPage: 50}),
		"/admin/sso":             pages.SSOSettings(view.SSOSettingsData{}),
		"/admin/access-policies": pages.AdminAccessPolicies(view.AdminAccessPoliciesData{}),
		"/admin/mirrors":         pages.AdminMirrors(view.AdminMirrorsData{}),
		"/admin/secret-scanning": pages.AdminSecretScanning(view.AdminSecretScanningData{}),
		"/admin/repositories":    pages.AdminRepos(view.AdminReposData{Page: 1, PerPage: 50}),
		"/admin/organizations":   pages.AdminOrgs(view.AdminOrgsData{Page: 1, PerPage: 50}),
	}
	for path, page := range adminPages {
		t.Run(path, func(t *testing.T) {
			var sb strings.Builder
			if err := page.Render(context.Background(), &sb); err != nil {
				t.Fatalf("render: %v", err)
			}
			out := sb.String()
			for other := range adminPages {
				if !strings.Contains(out, `href="`+other+`"`) {
					t.Errorf("no link to %s", other)
				}
			}
			if !strings.Contains(out, `href="`+path+`" aria-current="page"`) {
				t.Errorf("tab for %s is not marked current", path)
			}
		})
	}
}

func TestAdminTabs_AdminModeTabShowsItsState(t *testing.T) {
	render := func(base view.BasePage) string {
		var sb strings.Builder
		if err := pages.AdminSettings(view.AdminSettingsData{BasePage: base}).Render(context.Background(), &sb); err != nil {
			t.Fatalf("render: %v", err)
		}
		return sb.String()
	}
	off := render(view.BasePage{})
	if !strings.Contains(off, `href="/admin/mode"`) || !strings.Contains(off, ">off</span>") {
		t.Errorf("the tab strip ends with an Admin mode tab that says it is off: %s", off)
	}
	on := render(view.BasePage{AdminMode: &view.AdminModeInfo{ExpiresAt: time.Now().Add(40 * time.Minute)}})
	if !strings.Contains(on, "ends <time") || !strings.Contains(on, "in 40 minutes") {
		t.Errorf("the Admin mode tab shows when admin mode ends: %s", on)
	}
}

func TestAdminSettings_InvitationsAreLinksNotEmail(t *testing.T) {
	var sb strings.Builder
	if err := pages.AdminSettings(view.AdminSettingsData{}).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := sb.String()
	for _, want := range []string{"Create invitation link", "Cloudzilla does not email it", `id="invitations"`, `href="#invitations"`, `aria-label="Settings sections"`, "Changes apply immediately"} {
		if !strings.Contains(out, want) {
			t.Errorf("settings page missing %q", want)
		}
	}
	if strings.Contains(out, "Send invite") {
		t.Errorf("the button promises email the instance does not send")
	}
}

func TestAdminUser_DeleteWaitsForTheTypedName(t *testing.T) {
	var sb strings.Builder
	data := view.AdminUserData{}
	data.Detail.User.Username = "grace"
	if err := pages.AdminUser(data).Render(context.Background(), &sb); err != nil {
		t.Fatalf("render: %v", err)
	}
	out := sb.String()
	if !strings.Contains(out, `:disabled="typed.trim() !== want"`) {
		t.Errorf("Delete account should stay disabled until the name matches")
	}
	if !strings.Contains(out, `>Reason (optional, recorded in the audit log)</label>`) || strings.Contains(out, `placeholder="Reason`) {
		t.Errorf("the suspension reason needs a visible label, not only a placeholder")
	}
}
