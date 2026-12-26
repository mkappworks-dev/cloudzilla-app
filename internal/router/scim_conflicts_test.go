package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *scimEnv) conflicts() []model.SCIMConflict {
	e.t.Helper()
	list, err := e.svc.SCIM.ListConflicts(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	return list
}

func (e *scimEnv) onlyConflict() model.SCIMConflict {
	e.t.Helper()
	list := e.conflicts()
	if len(list) != 1 {
		e.t.Fatalf("%d conflicts listed, want 1", len(list))
	}
	return list[0]
}

func linkForm(cs ...model.SCIMConflict) url.Values {
	f := url.Values{}
	for _, c := range cs {
		f.Add("conflict", fmt.Sprintf("%d:%s", c.ID, c.Seen()))
	}
	return f
}

// inWay seeds an account with a password and Google, and the create that collides with its address.
func (e *scimEnv) inWay(name string) (uid int64, c model.SCIMConflict) {
	e.t.Helper()
	uid, email := testutil.SeedUserWithPassword(e.t, e.db, name, "a-local-password")
	testutil.Exec(e.t, e.db, `UPDATE users SET oauth_provider = 'google', oauth_id = $2 WHERE id = $1`, uid, "g-"+name)
	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON(name+"-idp@corp.test.invalid", "ext-"+name, email)), http.StatusConflict)
	for _, c := range e.conflicts() {
		if c.ExternalID == "ext-"+name {
			return uid, c
		}
	}
	e.t.Fatal("no conflict recorded")
	return 0, c
}

func TestSCIMLink_HandsTheAccountOver(t *testing.T) {
	e := newSCIMEnv(t)
	uid, c := e.inWay("jo")
	username, version := e.column(uid, "username"), e.column(uid, "session_version")
	if c.EmailVerified || c.Username != username {
		t.Errorf("conflict = %+v, want the account, with its address unproven", c)
	}
	testutil.Exec(t, e.db, `INSERT INTO access_tokens (user_id, name, token_hash, last_eight, scopes) VALUES ($1, 't', 'h-link', 'x', '{}')`, uid)

	wrong := linkForm(c)
	wrong.Set("password", "wrong")
	if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", wrong); rr.Code < 400 {
		t.Fatalf("wrong password = %d, want a refusal", rr.Code)
	}
	if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", linkForm(c)); rr.Code != http.StatusSeeOther {
		t.Fatalf("link = %d %s", rr.Code, rr.Body)
	}
	e.wantColumns(uid, map[string]string{
		"username": username, "password_hash": "", "oauth_provider": "", "oauth_id": "", "sso_provider": "saml", "sso_id": "jo-idp@corp.test.invalid",
	})
	if e.column(uid, "session_version") == version {
		t.Error("the sessions still work")
	}
	if n := e.count(`SELECT COUNT(*) FROM access_tokens WHERE user_id = $1`, uid); n != 1 {
		t.Error("a link without revoke deleted the token")
	}
	if out := e.find(`userName eq "jo-idp@corp.test.invalid"`); out["totalResults"] != 1.0 {
		t.Errorf("lookup after the link = %v, want the account", out)
	}
	e.noConflicts()
	if meta := e.audited(model.AuditActionAdminSCIMLink); meta["external_id"] != "ext-jo" {
		t.Errorf("audit = %v", meta)
	}
}

func TestSCIMLink_RevokesWhatAStrangerMayHold(t *testing.T) {
	e := newSCIMEnv(t)
	uid, c := e.inWay("jo")
	testutil.Exec(t, e.db, `INSERT INTO access_tokens (user_id, name, token_hash, last_eight, scopes) VALUES ($1, 't', 'h-revoke', 'x', '{}')`, uid)
	testutil.Exec(t, e.db, `INSERT INTO ssh_keys (user_id, title, public_key, fingerprint) VALUES ($1, 't', 'ssh-ed25519 x', 'fp-revoke')`, uid)
	testutil.Exec(t, e.db, `INSERT INTO passkeys (user_id, credential_id, public_key, aaguid, backup_eligible, backup_state, rp_id, name) VALUES ($1, 'cid', 'k', '', FALSE, FALSE, 'localhost', 'p')`, uid)
	form := linkForm(c)
	form.Set("revoke", fmt.Sprint(c.ID))
	if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", form); rr.Code != http.StatusSeeOther {
		t.Fatalf("link = %d %s", rr.Code, rr.Body)
	}
	for _, table := range []string{"access_tokens", "ssh_keys", "passkeys"} {
		if n := e.count(`SELECT COUNT(*) FROM `+table+` WHERE user_id = $1`, uid); n != 0 {
			t.Errorf("%s: %d left, want 0", table, n)
		}
	}
	if meta := e.audited(model.AuditActionAdminSCIMLink); meta["revoked"] == nil {
		t.Errorf("audit = %v, want what was revoked", meta)
	}
}

func TestSCIMLink_RefusesWhatTheAdminDidNotSee(t *testing.T) {
	e := newSCIMEnv(t)
	uid, c := e.inWay("jo")
	before := e.column(uid, "to_jsonb(users)")
	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON("thief@corp.test.invalid", "ext-jo", e.column(uid, "email"))), http.StatusConflict)
	for name, form := range map[string]url.Values{
		"changed conflict": linkForm(c), "nothing chosen": {}, "not a number": {"conflict": {"x:y"}}, "no fingerprint": {"conflict": {fmt.Sprint(c.ID)}},
		"twice the same": {"conflict": {fmt.Sprintf("%d:%s", c.ID, e.onlyConflict().Seen()), fmt.Sprintf("%d:%s", c.ID, e.onlyConflict().Seen())}},
	} {
		if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", form); rr.Code != http.StatusConflict {
			t.Errorf("%s = %d, want 409", name, rr.Code)
		}
	}
	if after := e.column(uid, "to_jsonb(users)"); after != before {
		t.Error("a refused link changed the account")
	}
}

func TestSCIMLink_RefusesOnceTheAddressIsNoLongerVerified(t *testing.T) {
	e := newSCIMEnv(t)
	uid, _ := e.inWay("jo")
	verify := func(at string) {
		testutil.Exec(t, e.db, `UPDATE users SET email_verified_at = `+at+` WHERE id = $1`, uid)
		testutil.Exec(t, e.db, `UPDATE user_emails SET verified_at = `+at+` WHERE user_id = $1`, uid)
	}
	verify("NOW()")
	c := e.onlyConflict()
	if !c.EmailVerified {
		t.Fatal("the address is not listed as verified")
	}
	verify("NULL")
	if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", linkForm(c)); rr.Code != http.StatusConflict {
		t.Errorf("link = %d, want 409: the admin saw a verified address", rr.Code)
	}
}

func TestSCIMLink_AnotherVerifiedAddressProvesNothing(t *testing.T) {
	e := newSCIMEnv(t)
	uid := testutil.SeedUser(t, e.db, "x")
	testutil.Exec(t, e.db, `UPDATE users SET username = 'jo', email_verified_at = NOW() WHERE id = $1`, uid)
	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON("jo@corp.test.invalid", "ext-jo", "")), http.StatusConflict)
	c := e.onlyConflict()
	if c.HasEmail || c.EmailVerified {
		t.Errorf("conflict = %+v, want the address sent listed as not the account's", c)
	}
	e.shows(e.page("/admin/sso"), "Not on this account", e.column(uid, "email"), fmt.Sprintf(`name="revoke" value="%d"`, c.ID))
	testutil.Exec(t, e.db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, $2, NOW())`, uid, c.Email)
	if c = e.onlyConflict(); !c.HasEmail || !c.EmailVerified {
		t.Errorf("conflict = %+v, want an additional address to count", c)
	}
}

func TestSCIMLink_TakesTheAddressSent(t *testing.T) {
	e := newSCIMEnv(t)
	inWay := func(name string) (int64, model.SCIMConflict) {
		uid := testutil.SeedUser(t, e.db, "x-"+name)
		testutil.Exec(t, e.db, `UPDATE users SET username = $2, email_verified_at = NOW() WHERE id = $1`, uid, name)
		e.want(e.scim(http.MethodPost, "/Users", scimUserJSON(name+"@corp.test.invalid", "ext-"+name, "")), http.StatusConflict)
		return uid, e.onlyConflict()
	}
	link := func(c model.SCIMConflict) int {
		return e.adminPost("/api/v1/admin/scim/conflicts/link", linkForm(c)).Code
	}

	uid, c := inWay("jo")
	old := e.column(uid, "email")
	holder := testutil.SeedUser(t, e.db, "holder")
	testutil.Exec(t, e.db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, $2, NOW())`, holder, c.Email)
	if code := link(c); code != http.StatusConflict {
		t.Errorf("link while another account has the address = %d, want 409", code)
	}
	e.wantColumns(uid, map[string]string{"email": old, "sso_id": ""})
	testutil.Exec(t, e.db, `DELETE FROM user_emails WHERE user_id = $1`, holder)
	if code := link(c); code != http.StatusSeeOther {
		t.Fatalf("link = %d", code)
	}
	e.wantColumns(uid, map[string]string{"email": "jo@corp.test.invalid", "email_verified_at": ""})
	if meta := e.audited(model.AuditActionAdminSCIMLink); meta["old_email"] != old || meta["email"] != "jo@corp.test.invalid" {
		t.Errorf("audit = %v, want both addresses", meta)
	}

	admin, c := inWay("root2")
	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = TRUE WHERE id = $1`, admin)
	old = e.column(admin, "email")
	if code := link(e.onlyConflict()); code != http.StatusSeeOther {
		t.Fatalf("link of %s = %d", c.Username, code)
	}
	e.wantColumns(admin, map[string]string{"email": old})
}

func TestSCIMLink_Bulk(t *testing.T) {
	e := newSCIMEnv(t)
	jo, joC := e.inWay("jo")
	al, alC := e.inWay("al")
	li, liC := e.inWay("li")
	link := func(cs ...model.SCIMConflict) int {
		return e.adminPost("/api/v1/admin/scim/conflicts/link", linkForm(cs...)).Code
	}
	reload := func() {
		for _, c := range e.conflicts() {
			if c.ID == liC.ID {
				liC = c
			}
		}
	}
	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = TRUE WHERE id = $1`, li)
	reload()
	if code := link(joC, alC, liC); code != http.StatusConflict {
		t.Errorf("with a superadmin = %d, want 409", code)
	}
	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = FALSE, sso_provider = 'ldap', sso_id = 'li' WHERE id = $1`, li)
	reload()
	if code := link(joC, alC, liC); code != http.StatusConflict {
		t.Errorf("with an LDAP account = %d, want 409", code)
	}
	if code := link(liC); code != http.StatusConflict {
		t.Errorf("an LDAP account alone = %d, want 409", code)
	}
	e.wantColumns(jo, map[string]string{"sso_id": ""})
	if code := link(joC, alC); code != http.StatusSeeOther {
		t.Errorf("two ordinary accounts = %d, want 303", code)
	}
	e.wantColumns(jo, map[string]string{"sso_id": "jo-idp@corp.test.invalid"})
	e.wantColumns(al, map[string]string{"sso_id": "al-idp@corp.test.invalid"})
}

func TestSCIMLink_SuperadminKeepsTheOtherWaysIn(t *testing.T) {
	e := newSCIMEnv(t)
	uid, c := e.inWay("jo")
	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = TRUE WHERE id = $1`, uid)
	hash := e.column(uid, "password_hash")
	if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", linkForm(c)); rr.Code != http.StatusConflict {
		t.Fatalf("link of someone promoted since the page was loaded = %d, want 409", rr.Code)
	}
	e.wantColumns(uid, map[string]string{"sso_id": ""})
	if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", linkForm(e.onlyConflict())); rr.Code != http.StatusSeeOther {
		t.Fatalf("link = %d %s", rr.Code, rr.Body)
	}
	e.wantColumns(uid, map[string]string{"password_hash": hash, "oauth_provider": "google", "sso_id": "jo-idp@corp.test.invalid"})
}

func TestSCIMLink_NameTakenByNobody(t *testing.T) {
	e := newSCIMEnv(t)
	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON("admin@corp.test.invalid", "ext-1", "")), http.StatusConflict)
	if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", linkForm(e.onlyConflict())); rr.Code != http.StatusConflict {
		t.Errorf("link with no account in the way = %d, want 409", rr.Code)
	}
}

func TestSCIMLink_FollowsActive(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	e.scim(http.MethodDelete, "/Users/"+id, "")
	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON("jo@corp.test.invalid", "ext-jo", "")), http.StatusConflict)
	if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", linkForm(e.onlyConflict())); rr.Code != http.StatusSeeOther {
		t.Fatalf("link = %d %s", rr.Code, rr.Body)
	}
	e.wantColumns(uid, map[string]string{"suspended_at": "", "suspended_by_scim": "false", "sso_id": "jo@corp.test.invalid"})

	other, email := testutil.SeedUserWithPassword(t, e.db, "al", "a-local-password")
	e.want(e.scim(http.MethodPost, "/Users", `{"userName":"`+email+`","active":false}`), http.StatusConflict)
	if rr := e.adminPost("/api/v1/admin/scim/conflicts/link", linkForm(e.onlyConflict())); rr.Code != http.StatusSeeOther {
		t.Fatalf("link = %d %s", rr.Code, rr.Body)
	}
	if e.column(other, "suspended_at") == "" {
		t.Error("someone inactive at the identity provider was linked and kept access")
	}
}

func TestSCIMApprove_GivesTheSuperadminTheNewIdentity(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = TRUE WHERE id = $1`, uid)
	e.want(e.patch(id, "userName", "jo.smith@corp.test.invalid"), http.StatusConflict)
	first := e.onlyConflict()
	path := fmt.Sprintf("/api/v1/admin/scim/conflicts/%d/approve", first.ID)
	e.want(e.patch(id, "userName", "thief@corp.test.invalid"), http.StatusConflict)
	if rr := e.adminPost(path, url.Values{"seen": {first.Seen()}}); rr.Code != http.StatusConflict {
		t.Errorf("approving what changed meanwhile = %d, want 409", rr.Code)
	}
	e.want(e.patch(id, "userName", "jo.smith@corp.test.invalid"), http.StatusConflict)
	if rr := e.adminPost(path, url.Values{"seen": {e.onlyConflict().Seen()}}); rr.Code != http.StatusSeeOther {
		t.Fatalf("approve = %d %s", rr.Code, rr.Body)
	}
	e.wantColumns(uid, map[string]string{"sso_id": "jo.smith@corp.test.invalid", "username": "jo"})
	if meta := e.audited(model.AuditActionAdminSCIMApprove); meta["old_user_name"] != "jo@corp.test.invalid" || meta["user_name"] != "jo.smith@corp.test.invalid" {
		t.Errorf("audit = %v", meta)
	}
	e.want(e.patch(id, "userName", "jo.smith@corp.test.invalid"), http.StatusOK)
	e.noConflicts()
}

func TestSCIMRename_SettlesARefusedOne(t *testing.T) {
	e := newSCIMEnv(t)
	taker := testutil.SeedUser(t, e.db, "x")
	testutil.Exec(t, e.db, `UPDATE users SET username = 'smith' WHERE id = $1`, taker)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	rename := func(username string) int {
		c := e.onlyConflict()
		return e.adminPost(fmt.Sprintf("/api/v1/admin/scim/conflicts/%d/rename", c.ID), url.Values{"seen": {c.Seen()}, "username": {username}}).Code
	}
	e.want(e.patch(id, "userName", "smith@corp.test.invalid"), http.StatusOK)
	if code := rename("smith"); code != http.StatusConflict {
		t.Errorf("a name still taken = %d, want 409", code)
	}
	testutil.Exec(t, e.db, `UPDATE users SET username = 'elsewhere' WHERE id = $1`, taker)
	if code := rename("smith"); code != http.StatusSeeOther {
		t.Errorf("rename = %d, want 303", code)
	}
	e.noConflicts()
	e.want(e.patch(id, "userName", "brown@corp.test.invalid"), http.StatusOK)
	e.wantColumns(uid, map[string]string{"username": "brown"})

	e.want(e.patch(id, "userName", "elsewhere@corp.test.invalid"), http.StatusOK)
	if code := rename("jo-smith"); code != http.StatusSeeOther {
		t.Errorf("rename to another name = %d, want 303", code)
	}
	if meta := e.audited(model.AuditActionAdminSCIMRename); meta["from"] != "brown" || meta["to"] != "jo-smith" {
		t.Errorf("audit = %v", meta)
	}
	e.want(e.patch(id, "userName", "green@corp.test.invalid"), http.StatusOK)
	e.wantColumns(uid, map[string]string{"username": "jo-smith"})
	e.noConflicts()
}

func TestSCIMConflicts_LeavesOutWhatTheAccountSettled(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	testutil.Exec(t, e.db, `UPDATE users SET password_hash = 'x' WHERE id = $1`, uid)
	e.want(e.patch(id, "emails", []map[string]any{{"value": "new@corp.test.invalid"}}), http.StatusOK)
	if c := e.onlyConflict(); c.Kind != model.SCIMConflictEmail {
		t.Errorf("kind = %s", c.Kind)
	}
	testutil.Exec(t, e.db, `UPDATE users SET email = 'New@corp.test.invalid' WHERE id = $1`, uid)
	if n := len(e.conflicts()); n != 0 {
		t.Errorf("%d listed after the person took the address, want 0", n)
	}
}

func TestSCIMUnlink_LeavesAnAccountThatCanBeReset(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	if rr := e.adminPost("/api/v1/admin/users/"+e.admin+"/unlink", url.Values{}); rr.Code != http.StatusForbidden {
		t.Errorf("unlinking oneself = %d, want 403", rr.Code)
	}
	if rr := e.adminPost("/api/v1/admin/users/jo/unlink", url.Values{}); rr.Code != http.StatusSeeOther {
		t.Fatalf("unlink = %d %s", rr.Code, rr.Body)
	}
	e.wantColumns(uid, map[string]string{"sso_provider": "", "sso_id": "", "suspended_at": ""})
	e.want(e.scim(http.MethodGet, "/Users/"+id, ""), http.StatusNotFound)
	if meta := e.audited(model.AuditActionAdminSCIMUnlink); meta["name_id"] != "jo@corp.test.invalid" {
		t.Errorf("audit = %v", meta)
	}
	if rr := e.adminPost("/api/v1/admin/users/jo/password-reset-link", url.Values{}); rr.Code != http.StatusOK {
		t.Errorf("reset link after Unlink = %d %s, want 200", rr.Code, rr.Body)
	}
	if rr := e.adminPost("/api/v1/admin/users/jo/unlink", url.Values{}); rr.Code != http.StatusConflict {
		t.Errorf("unlinking again = %d, want 409", rr.Code)
	}

	gone, _ := e.create("al@corp.test.invalid", "ext-al")
	e.scim(http.MethodDelete, "/Users/"+gone, "")
	if rr := e.adminPost("/api/v1/admin/users/al/unsuspend", url.Values{}); rr.Code >= 400 {
		t.Fatalf("unsuspend = %d", rr.Code)
	}
	if rr := e.adminPost("/api/v1/admin/users/al/password-reset-link", url.Values{}); rr.Code != http.StatusOK {
		t.Errorf("reset link after DELETE and an unsuspension = %d %s, want 200", rr.Code, rr.Body)
	}
}

func TestSCIMConflicts_OnlyForSuperadmins(t *testing.T) {
	e := newSCIMEnv(t)
	uid := testutil.SeedUser(t, e.db, "plain")
	for _, path := range []string{"conflicts/link", "conflicts/1/approve", "conflicts/1/rename", "settings"} {
		if rr := serve(e.h, browserRequest(http.MethodPost, "/api/v1/admin/scim/"+path, makeJWT(t, uid, e.column(uid, "username")), url.Values{})); rr.Code != http.StatusForbidden {
			t.Errorf("%s as an ordinary user = %d, want 403", path, rr.Code)
		}
	}
}
