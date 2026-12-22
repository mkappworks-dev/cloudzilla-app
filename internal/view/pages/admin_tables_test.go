package pages_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/components"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/fragments"
	"github.com/mkappworks-dev/cloudzilla-app/internal/view/pages"
)

func TestAdminUsers_SortHeadersAndPaging(t *testing.T) {
	var sb strings.Builder
	data := view.AdminUsersData{
		Users:      []model.AdminUserRow{{User: model.User{Username: "ada", Email: "ada@example.test", CreatedAt: time.Now()}}},
		Filter:     model.AdminUserFilter{Query: "a", Sort: "username"},
		TotalCount: 120, Page: 2, PerPage: 50,
	}
	if err := pages.AdminUsers(data).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	for _, want := range []string{
		`href="/admin/users/ada"`,
		`aria-sort="ascending"`,
		// Clicking the sorted column flips it and returns to page 1; other columns start in their own direction.
		`href="/admin/users?dir=desc&amp;page=1&amp;q=a&amp;sort=username"`,
		`href="/admin/users?dir=desc&amp;page=1&amp;q=a&amp;sort=created"`,
		`href="/admin/users?dir=asc&amp;page=1&amp;q=a&amp;sort=email"`,
		// Paging keeps the sort.
		`href="/admin/users?dir=asc&amp;page=1&amp;q=a&amp;sort=username"`,
		`href="/admin/users?dir=asc&amp;page=3&amp;q=a&amp;sort=username"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	if strings.Count(out, "aria-sort=") != 1 {
		t.Errorf("want exactly one aria-sort, got %d", strings.Count(out, "aria-sort="))
	}
}

func TestAdminUsers_SortAndPagingKeepEveryFilter(t *testing.T) {
	var sb strings.Builder
	data := view.AdminUsersData{
		Users: []model.AdminUserRow{{User: model.User{Username: "ada", Email: "ada@example.test", CreatedAt: time.Now()}}},
		Filter: model.AdminUserFilter{
			Query: "novak", Role: model.AdminUserRoleUser, Status: model.AdminUserStatusActive,
			TwoFactor: model.AdminUserTwoFactorOff, Sort: "email",
		},
		TotalCount: 120, Page: 2, PerPage: 50,
	}
	if err := pages.AdminUsers(data).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	const keep = `q=novak&amp;role=user&amp;sort=email&amp;status=active&amp;twofactor=off`
	for _, want := range []string{
		`href="/admin/users?dir=desc&amp;page=1&amp;` + keep + `"`,
		`href="/admin/users?dir=asc&amp;page=1&amp;` + keep + `"`,
		`href="/admin/users?dir=asc&amp;page=3&amp;` + keep + `"`,
		`Username or email contains`,
		`<option value="off" selected>Off</option>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("page lacks %s", want)
		}
	}
	for _, sorted := range []string{"username", "created"} {
		if !strings.Contains(out, `sort=`+sorted+`&amp;status=active&amp;twofactor=off"`) {
			t.Errorf("%s header drops the filter", sorted)
		}
	}
}

func TestAuditLog_ShowsDetailsAndKeepsSortAcrossPages(t *testing.T) {
	var sb strings.Builder
	data := view.AuditLogData{
		Entries: []model.AuditEntry{
			{Action: "admin.user.suspend", CreatedAt: time.Now(), Metadata: map[string]any{"reason": "spam <b>", "tokens": float64(3)}},
			{Action: "login", CreatedAt: time.Now()},
		},
		Filter:     model.AuditFilter{Action: "login", Sort: "actor", Desc: true},
		TotalCount: 120, Page: 2, PerPage: 50,
	}
	if err := pages.AuditLog(data).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	for _, want := range []string{
		`>reason</dt>`, `spam &lt;b&gt;`, `>tokens</dt>`, `>3</dd>`,
		`aria-sort="descending"`,
		`href="/admin/audit-log?action=login&amp;actor=&amp;dir=asc&amp;page=1&amp;sort=actor&amp;target_type="`,
		`href="/admin/audit-log?action=login&amp;actor=&amp;dir=desc&amp;page=3&amp;sort=actor&amp;target_type="`,
		`href="/admin/audit-log?action=login&amp;actor=&amp;dir=desc&amp;page=1&amp;sort=actor&amp;target_type="`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("page lacks %s", want)
		}
	}
}

// templ blanks an on* attribute with a string value, so the dialogs' buttons close through data-dialog-close.
func TestAdminUsers_DialogButtonsRenderAndClose(t *testing.T) {
	var sb strings.Builder
	ctx := context.Background()
	for _, c := range []templ.Component{
		pages.AdminUsers(view.AdminUsersData{PerPage: 50}),
		fragments.AdminInviteForm(view.AdminInviteFormData{Email: "a@example.test", Error: "taken"}),
		fragments.AdminInviteCreated(view.AdminInviteCreatedData{Link: "http://x/invite/t", Email: "bo@example.test", PendingInvitations: 2}),
		fragments.AdminNewUserForm(view.AdminNewUserFormData{UsernameError: "taken"}),
		fragments.AdminUserCreated(view.AdminUserCreatedData{Username: "alice", Link: "http://x/auth/password/reset/t"}),
	} {
		if err := c.Render(ctx, &sb); err != nil {
			t.Fatal(err)
		}
	}
	out := sb.String()
	if strings.Contains(out, "failed sanitization") {
		t.Error("a dialog attribute failed templ's sanitization")
	}
	for _, want := range []string{`data-dialog-close`, `data-admin-dialog="invite-dialog"`, `data-admin-dialog="newuser-dialog"`, `2 pending invitations`, `@alice created`, `bo@example.test`, `No organization`, `<select`, `id="invite-org"`} {
		if !strings.Contains(out, want) {
			t.Errorf("dialogs lack %s", want)
		}
	}
}

// Below sm only the first column shows, so it must carry what a reader needs from each row.
func TestAdminTables_PhoneRowsCarryTheKeyColumns(t *testing.T) {
	var sb strings.Builder
	users := view.AdminUsersData{
		Users:      []model.AdminUserRow{{User: model.User{Username: "ada", Email: "ada@example.test", IsSuperadmin: true, TOTPEnabled: true, CreatedAt: time.Now()}}},
		TotalCount: 1, Page: 1, PerPage: 50,
	}
	if err := pages.AdminUsers(users).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	stacked := out[strings.Index(out, `<td class="px-4 py-3 lg:whitespace-nowrap">`):]
	stacked = stacked[:strings.Index(stacked, "</td>")]
	for _, want := range []string{"ada@example.test", "Superadmin", "Active", "2FA On", "Sign-in: None · Created", "<time "} {
		if !strings.Contains(stacked, want) {
			t.Errorf("stacked users row lacks %s", want)
		}
	}
	if n := strings.Count(out, `<td class="max-lg:hidden`); n != 6 {
		t.Errorf("want 6 cells hidden below lg in the users row, got %d", n)
	}

	sb.Reset()
	audit := view.AuditLogData{
		Entries: []model.AuditEntry{{
			Action: "admin.user.suspend", ActorName: "root", ActorUsername: "root",
			TargetType: "user", TargetName: "ada", IPAddress: "203.0.113.9", CreatedAt: time.Now(),
		}},
		TotalCount: 1, Page: 1, PerPage: 50,
	}
	if err := pages.AuditLog(audit).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out = sb.String()
	phone := out[strings.Index(out, `<td class="sm:hidden`):]
	phone = phone[:strings.Index(phone, "</td>")]
	for _, want := range []string{"admin.user.suspend", "ada", `href="/root"`, "<time ", "203.0.113.9"} {
		if !strings.Contains(phone, want) {
			t.Errorf("phone audit row lacks %s", want)
		}
	}
	if !strings.Contains(phone[:strings.Index(phone, `href="/root"`)], "admin.user.suspend") {
		t.Error("phone audit row should lead with the action, before the actor")
	}
	strip := out[strings.Index(out, `<th scope="col" class="px-4 py-3 font-medium sm:hidden">`):]
	strip = strip[:strings.Index(strip, "</th>")]
	for _, want := range []string{"sort=time", "sort=actor", "sort=action", "sort=target", `aria-label="Time, sorted descending"`} {
		if !strings.Contains(strip, want) {
			t.Errorf("phone audit heading lacks %s", want)
		}
	}
}

// Below lg the audit table folds the actor and IP address into the time cell and the target under the action, so
// nothing scrolls off at 820.
func TestAuditLog_TabletRowsFoldActorAndIP(t *testing.T) {
	var sb strings.Builder
	audit := view.AuditLogData{
		Entries:    []model.AuditEntry{{Action: "admin.user.suspend", ActorName: "root", ActorUsername: "root", IPAddress: "203.0.113.9", CreatedAt: time.Now()}},
		TotalCount: 1, Page: 1, PerPage: 50,
	}
	if err := pages.AuditLog(audit).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	timeCell := out[strings.Index(out, `<td class="max-sm:hidden px-4 py-3 text-muted-foreground whitespace-nowrap">`):]
	timeCell = timeCell[:strings.Index(timeCell, "</td>")]
	for _, want := range []string{`<div class="lg:hidden mt-1 font-medium text-foreground">`, `href="/root"`, "203.0.113.9"} {
		if !strings.Contains(timeCell, want) {
			t.Errorf("time cell lacks %s below lg", want)
		}
	}
	if n := strings.Count(out, `<td class="max-lg:hidden`); n != 3 {
		t.Errorf("want the actor, target and IP cells hidden below lg, got %d", n)
	}
}

func TestAdminInviteForm_OrganizationIsAPicker(t *testing.T) {
	var sb strings.Builder
	data := view.AdminInviteFormData{Org: "gone", OrgError: "No organization has that name.", OrgNames: []string{"acme", "globex"}}
	if err := fragments.AdminInviteForm(data).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	for _, want := range []string{`<option value="acme">acme</option>`, `<option value="globex">globex</option>`, `<option value="gone" selected>gone</option>`, `aria-invalid="true"`} {
		if !strings.Contains(out, want) {
			t.Errorf("invite form lacks %s", want)
		}
	}
}

func TestAdminInviteForm_RoleOnlyWithAnOrganization(t *testing.T) {
	render := func(org string) string {
		var sb strings.Builder
		if err := fragments.AdminInviteForm(view.AdminInviteFormData{Org: org, OrgNames: []string{"acme"}}).Render(context.Background(), &sb); err != nil {
			t.Fatal(err)
		}
		return sb.String()
	}
	if n := strings.Count(render(""), `hidden x-bind:hidden="!org"`); n != 2 {
		t.Errorf("with no organization, want the role and its help hidden, got %d hidden", n)
	}
	if n := strings.Count(render("acme"), `hidden x-bind:hidden="!org"`); n != 0 {
		t.Errorf("with an organization, want the role shown, got %d hidden", n)
	}
}

func TestAdminNewUserForm_ShowsUsernameRules(t *testing.T) {
	var sb strings.Builder
	if err := fragments.AdminNewUserForm(view.AdminNewUserFormData{}).Render(context.Background(), &sb); err != nil {
		t.Fatal(err)
	}
	out := sb.String()
	for _, want := range []string{components.UsernameRules, `aria-describedby="newuser-username-hint"`} {
		if !strings.Contains(out, want) {
			t.Errorf("create form lacks %s", want)
		}
	}
}
