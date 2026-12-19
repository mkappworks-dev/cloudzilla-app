package handler_test

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

var (
	inviteLink   = regexp.MustCompile(`http://localhost:8080/invite/[0-9a-f]{64}`)
	pendingCount = regexp.MustCompile(`(\d+) pending invitations?`)
)

func pendingShown(t *testing.T, body string) int {
	t.Helper()
	m := pendingCount.FindStringSubmatch(body)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

func TestAdminInvite_FromUsersPage(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAPIRouter(t, db)
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	testutil.SetPassword(t, db, adminID, "admin-password")
	takenID := testutil.SeedUser(t, db, "taken_"+sfx)
	secondary := "secondary_" + sfx + "@test.invalid"
	testutil.Exec(t, db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, $2, NOW())`, takenID, secondary)
	token := makeIssueJWT(t, adminID, "testadmin_"+sfx)
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM invitations WHERE invited_by_id = $1`, adminID) })
	rows := func() int {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM invitations WHERE invited_by_id = $1`, adminID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	invite := func(email, password string) string {
		t.Helper()
		rr := adminRequest(t, h, http.MethodPost, "/api/admin/invitations", token,
			url.Values{"email": {email}, "from": {"users"}, "password": {password}}, "HX-Request", "true")
		if rr.Code != http.StatusOK {
			t.Fatalf("invite %s: %d %s", email, rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}

	page := adminRequest(t, h, http.MethodGet, "/admin/users", token, nil)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), ">Create invite link<") ||
		!strings.Contains(page.Body.String(), `href="/admin/settings#invitations"`) {
		t.Fatalf("users page: %d, lacks the Create invite link button or the invitations link", page.Code)
	}
	before := pendingShown(t, page.Body.String())

	if rr := adminRequest(t, h, http.MethodPost, "/api/admin/invitations", token,
		url.Values{"email": {"nopass_" + sfx + "@test.invalid"}, "from": {"users"}}, "HX-Request", "true"); rr.Code < 400 && rr.Header().Get("HX-Retarget") == "" {
		t.Errorf("no confirmation: %d, want a refusal", rr.Code)
	}
	if rows() != 0 {
		t.Fatal("an unconfirmed request created an invitation")
	}

	body := invite("new_"+sfx+"@test.invalid", "admin-password")
	if !inviteLink.MatchString(body) || !strings.Contains(body, "Invitation link created") || !strings.Contains(body, ">Copy<") {
		t.Fatalf("created: body lacks the link: %s", body)
	}
	if !strings.Contains(body, `id="admin-users-pending"`) || !strings.Contains(body, `hx-swap-oob`) || pendingShown(t, body) < before+1 {
		t.Errorf("created: pending count %d -> %d, want it to rise in place", before, pendingShown(t, body))
	}
	if rows() != 1 {
		t.Fatalf("created %d rows, want 1", rows())
	}
	if after := pendingShown(t, adminRequest(t, h, http.MethodGet, "/admin/users", token, nil).Body.String()); after < before+1 {
		t.Errorf("users page pending count %d -> %d, want it to rise", before, after)
	}

	body = invite(strings.ToUpper("testuser_taken_"+sfx+"@test.invalid"), "admin-password")
	if !strings.Contains(body, "already has an account") || !strings.Contains(body, `aria-invalid="true"`) || inviteLink.MatchString(body) {
		t.Errorf("taken address: want the form back with an inline error: %s", body)
	}
	if rows() != 1 {
		t.Errorf("a taken address created an invitation (%d rows)", rows())
	}

	body = invite(strings.ToUpper(secondary), "admin-password")
	if !strings.Contains(body, "already has an account") || inviteLink.MatchString(body) {
		t.Errorf("an account's secondary address: want the form back with an inline error: %s", body)
	}
	if rows() != 1 {
		t.Errorf("a secondary address created an invitation (%d rows)", rows())
	}

	// The Settings card answers a refusal as JSON, which the layout shows as a toast.
	rr := adminRequest(t, h, http.MethodPost, "/api/admin/invitations", token,
		url.Values{"email": {"testuser_taken_" + sfx + "@test.invalid"}, "password": {"admin-password"}}, "HX-Request", "true")
	if rr.Code != http.StatusConflict || !strings.Contains(rr.Body.String(), "already has an account") || rows() != 1 {
		t.Errorf("Settings card, taken address: %d %s, %d rows", rr.Code, rr.Body.String(), rows())
	}
}

func TestAdminInvite_NonSuperadminForbidden(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAPIRouter(t, db)
	sfx := testutil.UniqueSuffix(t)
	userID, _ := testutil.SeedUserWithPassword(t, db, sfx, "user-password")
	token := makeIssueJWT(t, userID, "testpw_"+sfx)
	email := "nope_" + sfx + "@test.invalid"
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM invitations WHERE email = $1`, email) })

	rr := adminRequest(t, h, http.MethodPost, "/api/admin/invitations", token,
		url.Values{"email": {email}, "from": {"users"}, "password": {"user-password"}}, "HX-Request", "true")
	if rr.Code != http.StatusForbidden {
		t.Errorf("non-superadmin: got %d, want 403", rr.Code)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM invitations WHERE email = $1`, email).Scan(&n); err != nil || n != 0 {
		t.Errorf("non-superadmin created %d invitations (%v)", n, err)
	}
}

func TestAdminInvite_WithOrgRole(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAPIRouter(t, db)
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	testutil.SetPassword(t, db, adminID, "admin-password")
	token := makeIssueJWT(t, adminID, "testadmin_"+sfx)
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM invitations WHERE invited_by_id = $1`, adminID) })
	var orgID int64
	orgName := "invh_" + sfx
	if err := db.QueryRow(`INSERT INTO organizations (name) VALUES ($1) RETURNING id`, orgName).Scan(&orgID); err != nil {
		t.Fatal(err)
	}
	testutil.DeleteOrgOnCleanup(t, db, orgID)
	invite := func(email, org, role string) string {
		t.Helper()
		rr := adminRequest(t, h, http.MethodPost, "/api/admin/invitations", token,
			url.Values{"email": {email}, "org": {org}, "org_role": {role}, "from": {"users"}, "password": {"admin-password"}}, "HX-Request", "true")
		if rr.Code != http.StatusOK {
			t.Fatalf("invite %s: %d %s", email, rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}

	page := adminRequest(t, h, http.MethodGet, "/admin/users", token, nil).Body.String()
	for _, want := range []string{`name="org"`, `name="org_role"`, `<option value="owner"`} {
		if !strings.Contains(page, want) {
			t.Errorf("Create invite link dialog lacks %s", want)
		}
	}

	body := invite("a_"+sfx+"@test.invalid", "nope_"+sfx, "owner")
	if !strings.Contains(body, "No organization has that name.") || !strings.Contains(body, `value="nope_`+sfx+`"`) ||
		!strings.Contains(body, `<option value="owner" selected`) {
		t.Errorf("unknown org: the dialog should keep the values and name the field's error: %.600s", body)
	}

	email := "b_" + sfx + "@test.invalid"
	body = invite(email, orgName, "owner")
	if !inviteLink.MatchString(body) {
		t.Fatalf("no link: %.400s", body)
	}
	if !strings.Contains(body, email) || !strings.Contains(body, `<span class="font-medium">`+orgName+`</span> as Owner`) {
		t.Errorf("the created link should name the recipient, organization and role: %.800s", body)
	}
	var gotOrg int64
	var gotRole string
	if err := db.QueryRow(`SELECT org_id, org_role FROM invitations WHERE email = $1`, email).Scan(&gotOrg, &gotRole); err != nil {
		t.Fatal(err)
	}
	if gotOrg != orgID || gotRole != "owner" {
		t.Errorf("invitation org = %d %q; want %d owner", gotOrg, gotRole, orgID)
	}

	settings := adminRequest(t, h, http.MethodGet, "/admin/settings", token, nil).Body.String()
	if !strings.Contains(settings, `href="/`+orgName+`"`) || !strings.Contains(settings, "as Owner") {
		t.Error("the invitations card doesn't name the org and role")
	}
}
