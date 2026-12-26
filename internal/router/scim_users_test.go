package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func scimFixture(t *testing.T, name string, replace ...string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "scim", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.NewReplacer(replace...).Replace(string(b))
}

func scimUserJSON(userName, externalID, email string) string {
	b, _ := json.Marshal(map[string]any{
		"schemas": []string{"urn:ietf:params:scim:schemas:core:2.0:User"}, "userName": userName, "externalId": externalID,
		"emails": []map[string]any{{"value": email, "type": "work", "primary": true}}, "active": true,
	})
	return string(b)
}

func (e *scimEnv) create(userName, externalID string) (id string, userID int64) {
	e.t.Helper()
	out := e.want(e.scim(http.MethodPost, "/Users", scimUserJSON(userName, externalID, userName)), http.StatusCreated)
	id, _ = out["id"].(string)
	return id, e.account(id)
}

func (e *scimEnv) account(id string) int64 {
	e.t.Helper()
	var userID int64
	if err := e.db.QueryRow(`SELECT user_id FROM scim_users WHERE id = $1`, id).Scan(&userID); err != nil {
		e.t.Fatal(err)
	}
	return userID
}

func (e *scimEnv) column(userID int64, column string) string {
	e.t.Helper()
	var v string
	if err := e.db.QueryRow(`SELECT COALESCE(`+column+`::text, '') FROM users WHERE id = $1`, userID).Scan(&v); err != nil {
		e.t.Fatal(err)
	}
	return v
}

func (e *scimEnv) find(filter string) map[string]any {
	e.t.Helper()
	return e.want(e.scim(http.MethodGet, "/Users?filter="+url.QueryEscape(filter), ""), http.StatusOK)
}

func TestSCIMUsers_EntraLooksUpAndCreates(t *testing.T) {
	e := newSCIMEnv(t)
	const name = "Test_User_00aa00aa-bb11-cc22-dd33-44ee44ee44ee"
	if out := e.find(`userName eq "` + name + `"`); out["totalResults"] != 0.0 || out["Resources"] == nil {
		t.Errorf("lookup before create = %v, want an empty list", out)
	}
	rr := e.scim(http.MethodPost, "/Users", scimFixture(t, "entra-user-create"))
	out := e.want(rr, http.StatusCreated)
	id, _ := out["id"].(string)
	if want := "http://localhost/api/scim/v2/Users/" + id; rr.Header().Get("Location") != want {
		t.Errorf("Location = %q, want %q", rr.Header().Get("Location"), want)
	}
	if out["userName"] != name || out["externalId"] != "0a21f0f2-8d2a-4f8e-bf98-7363c4aed4ef" || out["active"] != true {
		t.Errorf("created = %v", out)
	}
	uid := e.account(id)
	for column, want := range map[string]string{
		"username": strings.ToLower(name)[:min(len(name), 39)], "email": "Test_User_11bb11bb-cc22-dd33-ee44-55ff55ff55ff@testuser.com",
		"name": "givenName familyName", "sso_provider": "saml", "sso_id": name, "password_hash": "", "is_superadmin": "false",
		"suspended_at": "", "email_verified_at": "", "is_invited": "true",
	} {
		if got := e.column(uid, column); got != want {
			t.Errorf("%s = %q, want %q", column, got, want)
		}
	}
	for _, f := range []string{`userName eq "` + strings.ToUpper(name) + `"`, `externalId eq 0a21f0f2-8d2a-4f8e-bf98-7363c4aed4ef`,
		`USERNAME EQ "` + name + `" and externalId eq "0a21f0f2-8d2a-4f8e-bf98-7363c4aed4ef"`,
		`urn:ietf:params:scim:schemas:core:2.0:User:userName eq "` + name + `"`, `id eq "` + id + `"`} {
		if out := e.find(f); out["totalResults"] != 1.0 {
			t.Errorf("%s = %v, want one", f, out)
		}
	}
	e.want(e.scim(http.MethodGet, "/Users/"+id, ""), http.StatusOK)
	e.want(e.scim(http.MethodGet, "/Users/not-a-uuid", ""), http.StatusNotFound)
	out = e.want(e.scim(http.MethodPost, "/Users", scimFixture(t, "entra-user-create")), http.StatusConflict)
	if out["scimType"] != "uniqueness" {
		t.Errorf("second create = %v, want uniqueness", out)
	}
	if n := e.count(`SELECT COUNT(*) FROM scim_conflicts`); n != 0 {
		t.Errorf("%d conflicts, want none: the person is already provisioned", n)
	}
	e.audited(model.AuditActionSCIMUserCreate)

	joy := e.want(e.scim(http.MethodPost, "/Users", scimFixture(t, "entra-user-create-joy")), http.StatusCreated)
	if joy["displayName"] != "Joy Young" {
		t.Errorf("joy = %v", joy)
	}
	if out := e.find("externalId eq jyoung"); out["totalResults"] != 1.0 {
		t.Errorf("unquoted lookup = %v, want one", out)
	}
}

func TestSCIMUsers_OktaLooksUpAndCreatesWithoutThePassword(t *testing.T) {
	e := newSCIMEnv(t)
	out := e.want(e.scim(http.MethodGet, "/Users?filter=userName%20eq%20%22test.user%40okta.local%22&startIndex=1&count=100", ""), http.StatusOK)
	if out["totalResults"] != 0.0 {
		t.Errorf("lookup = %v", out)
	}
	rr := e.scim(http.MethodPost, "/Users", scimFixture(t, "okta-user-create"))
	out = e.want(rr, http.StatusCreated)
	uid := e.account(out["id"].(string))
	if got := e.column(uid, "username"); got != "test-user" {
		t.Errorf("username = %q, want test-user", got)
	}
	if got := e.column(uid, "password_hash"); got != "" {
		t.Error("a password was stored")
	}
	if strings.Contains(rr.Body.String(), "1mz050nq") || e.count(`SELECT COUNT(*) FROM audit_log WHERE metadata::text LIKE '%1mz050nq%'`) != 0 {
		t.Error("the password came back or was audited")
	}
}

func TestSCIMUsers_Lists(t *testing.T) {
	e := newSCIMEnv(t)
	for i := range 3 {
		e.create(fmt.Sprintf("p%d@corp.test.invalid", i), fmt.Sprintf("x%d", i))
	}
	for query, want := range map[string][3]float64{ // total, start, page
		"": {3, 1, 3}, "?startIndex=2&count=1": {3, 2, 1}, "?count=0": {3, 1, 0}, "?startIndex=9": {3, 9, 0}, "?startIndex=-4&count=-1": {3, 1, 0}, "?count=100000": {3, 1, 3},
	} {
		out := e.want(e.scim(http.MethodGet, "/Users"+query, ""), http.StatusOK)
		page, _ := out["Resources"].([]any)
		if got := [3]float64{out["totalResults"].(float64), out["startIndex"].(float64), float64(len(page))}; got != want || out["itemsPerPage"] != want[2] {
			t.Errorf("%q = %v, want %v", query, got, want)
		}
	}
	for _, f := range []string{`userName co "p"`, `userName eq`, `userName eq "p" or id eq "x"`, `not (userName eq "p")`, `password eq "x"`, `emails[type eq "work"]`, `userName eq "p`, `userName pr`} {
		if out := e.want(e.scim(http.MethodGet, "/Users?filter="+url.QueryEscape(f), ""), http.StatusBadRequest); out["scimType"] != "invalidFilter" {
			t.Errorf("%s = %v, want invalidFilter", f, out)
		}
	}
	e.want(e.scim(http.MethodGet, "/Users?count=many", ""), http.StatusBadRequest)
}

func TestSCIMUsers_RefusesBadBodies(t *testing.T) {
	e := newSCIMEnv(t)
	for name, body := range map[string]string{
		"not JSON": "{", "a list": "[]", "null": "null", "no userName": `{"active":true}`, "blank userName": `{"userName":" "}`, "no address at all": `{"userName":"jo"}`,
		"unreadable active": `{"userName":"jo@corp.test.invalid","active":"nope"}`, "null active": `{"userName":"jo@corp.test.invalid","active":null}`,
		"NUL byte": `{"userName":"jo\u0000@corp.test.invalid"}`, "too long": `{"userName":"` + strings.Repeat("a", 600) + `@corp.test.invalid"}`,
		"object as userName": `{"userName":{"a":1}}`,
	} {
		if rr := e.scim(http.MethodPost, "/Users", body); rr.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s, want 400", name, rr.Code, rr.Body)
		}
	}
	if rr := e.scim(http.MethodPost, "/Users", `{"userName":"`+strings.Repeat("a", 5<<20)+`"}`); rr.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("over 5 MB = %d, want 413", rr.Code)
	}
	if n := e.count(`SELECT COUNT(*) FROM scim_users`); n != 0 {
		t.Errorf("%d accounts made, want none", n)
	}
}

func TestSCIMUsers_ExistingAccountIsAConflictNotALink(t *testing.T) {
	e := newSCIMEnv(t)
	local, email := testutil.SeedUserWithPassword(t, e.db, "local", "a-local-password")
	username := e.column(local, "username")
	testutil.Exec(t, e.db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, 'second@corp.test.invalid', NOW())`, local)
	testutil.Exec(t, e.db, `INSERT INTO organizations (name) VALUES ('taken-org')`)
	testutil.Exec(t, e.db, `INSERT INTO user_aliases (name, user_id, held_until) VALUES ('held-name', $1, NOW() + INTERVAL '1 hour')`, local)
	before := e.column(local, "to_jsonb(users)")

	for name, tt := range map[string]struct {
		userName, email, reason string
		owner                   bool
	}{
		"email":            {"new1@corp.test.invalid", strings.ToUpper(email), model.SCIMReasonEmailTaken, true},
		"additional email": {"new2@corp.test.invalid", "Second@corp.test.invalid", model.SCIMReasonEmailTaken, true},
		"username":         {strings.ToUpper(username) + "@corp.test.invalid", "", model.SCIMReasonUsernameTaken, true},
		"organization":     {"taken-org@corp.test.invalid", "", model.SCIMReasonUsernameTaken, false},
		"held name":        {"held-name@corp.test.invalid", "", model.SCIMReasonUsernameTaken, false},
		"reserved name":    {"admin@corp.test.invalid", "", model.SCIMReasonUsernameInvalid, false},
		"nothing usable":   {"...@corp.test.invalid", "fine@corp.test.invalid", model.SCIMReasonUsernameInvalid, false},
	} {
		t.Run(name, func(t *testing.T) {
			ext := "ext-" + name
			body := scimUserJSON(tt.userName, ext, tt.email)
			var msg string
			for range 3 {
				out := e.want(e.scim(http.MethodPost, "/Users", body), http.StatusConflict)
				if out["scimType"] != "uniqueness" {
					t.Errorf("answer = %v", out)
				}
				msg, _ = out["detail"].(string)
			}
			if strings.Contains(msg, username) || strings.Contains(strings.ToLower(msg), email) {
				t.Errorf("the answer names the account: %q", msg)
			}
			var reason string
			var owner *int64
			if err := e.db.QueryRow(`SELECT reason, user_id FROM scim_conflicts WHERE external_id = $1`, ext).Scan(&reason, &owner); err != nil {
				t.Fatal(err)
			}
			if n := e.count(`SELECT COUNT(*) FROM scim_conflicts WHERE external_id = $1`, ext); n != 1 {
				t.Errorf("%d conflicts after three tries, want 1", n)
			}
			if reason != tt.reason || (owner != nil) != tt.owner || (owner != nil && *owner != local) {
				t.Errorf("conflict = %s %v, want %s for the owner: %v", reason, owner, tt.reason, tt.owner)
			}
			if out := e.find(`userName eq "` + tt.userName + `"`); out["totalResults"] != 0.0 {
				t.Errorf("lookup = %v, want nobody", out)
			}
		})
	}
	if after := e.column(local, "to_jsonb(users)"); after != before {
		t.Errorf("the local account changed:\n%s\n%s", before, after)
	}
	if out := e.find(`userName eq "` + username + `"`); out["totalResults"] != 0.0 {
		t.Errorf("lookup of a local account = %v, want nobody", out)
	}
}

func TestSCIMUsers_ConflictGoesOnceTheNameIsFree(t *testing.T) {
	e := newSCIMEnv(t)
	local := testutil.SeedUser(t, e.db, "inway")
	body := scimUserJSON(e.column(local, "username")+"@corp.test.invalid", "ext-1", "")
	e.want(e.scim(http.MethodPost, "/Users", body), http.StatusConflict)
	testutil.Exec(t, e.db, `UPDATE users SET username = 'elsewhere' WHERE id = $1`, local)
	e.want(e.scim(http.MethodPost, "/Users", body), http.StatusCreated)
	if n := e.count(`SELECT COUNT(*) FROM scim_conflicts`); n != 0 {
		t.Errorf("%d conflicts left, want 0", n)
	}
}

func TestSCIMUsers_ConflictGoesWithItsAddress(t *testing.T) {
	e := newSCIMEnv(t)
	local := testutil.SeedUser(t, e.db, "inway")
	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON(e.column(local, "username")+"@corp.test.invalid", "", "jo@corp.test.invalid")), http.StatusConflict)
	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON("jo@corp.test.invalid", "", "jo@corp.test.invalid")), http.StatusCreated)
	e.noConflicts()
}

func TestSCIMUsers_AdoptsTheSameNameID(t *testing.T) {
	e := newSCIMEnv(t)
	local := testutil.SeedUser(t, e.db, "saml")
	testutil.Exec(t, e.db, `UPDATE users SET sso_provider = 'saml', sso_id = 'jo@corp.test.invalid', name = 'Mine' WHERE id = $1`, local)
	username, email := e.column(local, "username"), e.column(local, "email")
	out := e.want(e.scim(http.MethodPost, "/Users", scimUserJSON("jo@corp.test.invalid", "ext-jo", "jo@corp.test.invalid")), http.StatusCreated)
	if got := e.account(out["id"].(string)); got != local {
		t.Fatalf("account = %d, want the linked %d", got, local)
	}
	if e.column(local, "username") != username || e.column(local, "email") != email || e.column(local, "name") != "Mine" {
		t.Error("adoption changed the account")
	}
	e.audited(model.AuditActionSCIMUserAdopt)

	ldap := testutil.SeedUser(t, e.db, "ldap")
	testutil.Exec(t, e.db, `UPDATE users SET sso_provider = 'ldap', sso_id = 'li@corp.test.invalid' WHERE id = $1`, ldap)
	out = e.want(e.scim(http.MethodPost, "/Users", scimUserJSON("li@corp.test.invalid", "ext-li", "")), http.StatusCreated)
	if got := e.account(out["id"].(string)); got == ldap {
		t.Error("an LDAP account was adopted")
	}
}

func TestSCIMUsers_NameIDFromExternalID(t *testing.T) {
	e := newSCIMEnv(t)
	testutil.Exec(t, e.db, `UPDATE sso_configs SET config = '{"nameid_field":"externalId"}' WHERE provider = 'scim'`)
	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON("a@corp.test.invalid", "", "")), http.StatusBadRequest)
	_, uid := e.create("a@corp.test.invalid", "ext-a")
	if got := e.column(uid, "sso_id"); got != "ext-a" {
		t.Errorf("sso_id = %q, want ext-a", got)
	}
}

func TestSCIMUsers_CreatedInactiveIsSuspended(t *testing.T) {
	e := newSCIMEnv(t)
	out := e.want(e.scim(http.MethodPost, "/Users", `{"userName":"off@corp.test.invalid","active":"False"}`), http.StatusCreated)
	uid := e.account(out["id"].(string))
	if out["active"] != false || e.column(uid, "suspended_at") == "" || e.column(uid, "suspended_by_scim") != "true" {
		t.Errorf("answer = %v, suspended_at = %q", out, e.column(uid, "suspended_at"))
	}
}

func TestSCIMUsers_ConcurrentCreatesMakeOneAccount(t *testing.T) {
	e := newSCIMEnv(t)
	for i := range 5 {
		body := scimUserJSON(fmt.Sprintf("twin%d@corp.test.invalid", i), fmt.Sprintf("twin-%d", i), "")
		codes := make([]int, 6)
		var wg sync.WaitGroup
		for j := range codes {
			wg.Go(func() { codes[j] = e.scim(http.MethodPost, "/Users", body).Code })
		}
		wg.Wait()
		var created int
		for _, c := range codes {
			switch c {
			case http.StatusCreated:
				created++
			case http.StatusConflict:
			default:
				t.Errorf("status = %d, want 201 or 409", c)
			}
		}
		if created != 1 {
			t.Errorf("%d creates succeeded, want 1: %v", created, codes)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM scim_conflicts`); n != 0 {
		t.Errorf("%d conflicts, want none", n)
	}
	if _, err := e.svc.SCIM.Settings(context.Background()); err != nil {
		t.Fatal(err)
	}
}
