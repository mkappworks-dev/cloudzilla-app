package pages_test

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/middleware"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

var confirmFieldName = regexp.MustCompile(`name="(password|email_code)"`)

func formsOutside(page string) []string {
	dialog := page[strings.Index(page, `<dialog id="cz-identity-dialog"`):]
	dialog, _, _ = strings.Cut(dialog, "</dialog>")
	var out []string
	for _, form := range formTag.FindAllString(page, -1) {
		if !strings.Contains(dialog, form) {
			out = append(out, form)
		}
	}
	return out
}

func assertConfirmedInDialog(t *testing.T, page string, kept map[string]bool, formMarkers ...string) {
	t.Helper()
	if !strings.Contains(page, `<dialog id="cz-identity-dialog"`) {
		t.Fatal("the page renders no identity dialog")
	}
	for _, form := range formsOutside(page) {
		if !confirmFieldName.MatchString(form) {
			continue
		}
		open, _, _ := strings.Cut(form, ">")
		ok := false
		for marker := range kept {
			ok = ok || strings.Contains(form, marker)
		}
		if !ok {
			t.Errorf("a form outside the dialog still has its own confirmation field: %s", open)
		}
	}
	for _, marker := range formMarkers {
		tags := regexp.MustCompile(`<form(?:[^>"]|"[^"]*")*`+regexp.QuoteMeta(marker)+`(?:[^>"]|"[^"]*")*>`).FindAllString(page, -1)
		if len(tags) == 0 {
			t.Errorf("no form with %s", marker)
		}
		for _, tag := range tags {
			if !strings.Contains(tag, "data-confirm-identity") {
				t.Errorf("form does not confirm in the dialog: %s", tag)
			}
		}
	}
}

func TestRepoSettings_ConfirmsInTheIdentityDialog(t *testing.T) {
	page := render(t, pages.RepoSettings(view.RepoSettingsData{
		Repo:      model.Repository{Name: "r", Private: true},
		Owner:     "alice",
		RepoName:  "r",
		IsOwner:   true,
		CanManage: true,
		Collabs:   []model.Permission{{UserID: 2, Username: "bob", Role: model.RoleWriter}},
		Confirm:   components.ConfirmFactors{Password: true},
	}))
	assertConfirmedInDialog(t, page, nil,
		`hx-post="/api/v1/repos/alice/r/keys"`,
		`hx-post="/api/v1/repos/alice/r/hooks"`,
		`hx-post="/api/v1/repos/alice/r/transfer"`,
		`hx-post="/api/v1/repos/alice/r/delete"`,
		`hx-post="/api/v1/repos/alice/r/collaborators"`,
		`hx-post="/alice/r/settings/visibility"`,
		`hx-post="/alice/r/settings/rename"`,
	)
}

func TestOrgSettings_ConfirmsInTheIdentityDialog(t *testing.T) {
	page := render(t, pages.OrgSettings(view.OrgSettingsData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 7, Username: "alice"}},
		Org:      model.Organization{ID: 1, Name: "acme"},
		Confirm:  components.ConfirmFactors{Password: true},
	}))
	assertConfirmedInDialog(t, page, nil,
		`hx-post="/api/v1/orgs/acme/hooks"`,
		`hx-post="/api/v1/orgs/acme/transfer"`,
		`hx-post="/api/v1/orgs/acme/delete"`,
	)
}

func TestOrgPeople_ConfirmsInTheIdentityDialog(t *testing.T) {
	page := render(t, pages.Org(view.OrgData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 7, Username: "alice"}},
		Org:      model.Organization{ID: 1, Name: "acme"},
		People: []model.OrgMember{
			{ID: 1, OrgID: 1, UserID: 7, Username: "alice", Role: model.OrgRoleOwner},
			{ID: 2, OrgID: 1, UserID: 8, Username: "bob", Role: model.OrgRoleMember},
		},
		MemberCount: 2, ShowAllPeople: true, CanManage: true,
		Confirm: components.ConfirmFactors{Password: true},
	}))
	assertConfirmedInDialog(t, page, nil,
		`hx-post="/api/v1/orgs/acme/members"`,
		`hx-post="/api/v1/orgs/acme/members/bob/role"`,
	)
}

func TestOrgPeople_InviteConfirmsOnlyForOwners(t *testing.T) {
	page := render(t, pages.Org(view.OrgData{
		Org:           model.Organization{ID: 1, Name: "acme"},
		ShowAllPeople: true, CanManage: true,
		Confirm: components.ConfirmFactors{Password: true},
	}))
	tag := regexp.MustCompile(`<form(?:[^>"]|"[^"]*")*hx-post="/api/v1/orgs/acme/members"(?:[^>"]|"[^"]*")*>`).FindString(page)
	if !strings.Contains(tag, `x-bind:data-confirm-identity="role === 'owner' ? 'Add member' : null"`) {
		t.Errorf("the invite form's confirmation does not follow the role: %s", tag)
	}
	if strings.Contains(tag, ` data-confirm-identity=`) {
		t.Errorf("the invite form confirms a plain member: %s", tag)
	}
}

func TestSettings_ConfirmsInTheIdentityDialog(t *testing.T) {
	ready := time.Now()
	expires := ready.Add(24 * time.Hour)
	base := view.SettingsData{
		User:                       model.User{ID: 42, Username: "alice", Email: "alice@example.com"},
		HasPassword:                true,
		GoogleConfigured:           true,
		EmailVerificationAvailable: true,
		AdditionalEmails:           []model.UserEmail{{ID: 5, Email: "alt@example.com"}},
		Export:                     &model.AccountExport{ID: 3, Status: model.ExportReady, ReadyAt: &ready, ExpiresAt: &expires},
		Confirm:                    components.ConfirmFactors{Password: true},
	}
	// The password change keeps its field next to the new password, and 2FA enrollment its authenticator code.
	kept := map[string]bool{`action="/settings/password"`: true}

	disabled := base
	disabled.TOTPPendingSecret = "JBSWY3DPEHPK3PXP"
	enroll := render(t, pages.Settings(disabled))
	assertConfirmedInDialog(t, enroll, kept,
		`hx-post="/settings/profile"`,
		`hx-post="/api/v1/user/keys"`,
		`hx-post="/api/v1/user/gpg_keys"`,
		`hx-post="/api/v1/user/tokens"`,
		`hx-post="/settings/emails"`,
		`hx-post="/api/v1/user/totp/enable"`,
		`action="/settings/export/3/download"`,
		`action="/settings/delete-account"`,
		`action="/settings/connected-accounts/google"`,
	)
	if !strings.Contains(enroll, `id="totp-enable-code"`) {
		t.Error("enrolling 2FA lost the authenticator code field")
	}

	enabled := base
	enabled.TOTPEnabled = true
	enabled.GoogleConnected = true
	enabled.Confirm = components.ConfirmFactors{Password: true, Code: true}
	out := render(t, pages.Settings(enabled))
	assertConfirmedInDialog(t, out, kept,
		`hx-post="/api/v1/user/totp/disable"`,
		`action="/settings/connected-accounts/google/disconnect"`,
		`hx-post="/settings/emails/5/remove"`,
	)
	if strings.Contains(out, `id="totp-disable-code"`) {
		t.Error("disabling 2FA still has its own code field; the dialog asks for it")
	}
}

func TestAdminUser_DeleteConfirmsInTheIdentityDialog(t *testing.T) {
	page := render(t, pages.AdminUser(view.AdminUserData{
		BasePage: view.BasePage{CurrentUser: &middleware.Claims{UserID: 1, Username: "root"}},
		Detail:   service.AdminUserDetail{User: model.User{ID: 2, Username: "bob"}},
		Confirm:  components.ConfirmFactors{Password: true},
	}))
	assertConfirmedInDialog(t, page, nil, `hx-post="/api/v1/admin/users/bob/delete"`)
}

// settings-sections.js hides every element between a section's marker and the next one, so a dialog rendered before
// its marker belongs to the previous section and opens invisible.
func TestRepoSettings_WebhookDialogFollowsItsSectionMarker(t *testing.T) {
	page := render(t, pages.RepoSettings(view.RepoSettingsData{
		Repo: model.Repository{Name: "r"}, Owner: "alice", RepoName: "r", IsOwner: true, CanManage: true,
	}))
	marker := strings.Index(page, `<div id="webhooks"`)
	dialog := strings.Index(page, `<dialog id="webhook-dialog"`)
	if marker < 0 || dialog < marker {
		t.Errorf("webhook dialog at %d, before its section marker at %d", dialog, marker)
	}
}
