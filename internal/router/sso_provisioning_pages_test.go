package router_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func (e *scimEnv) page(path string) string {
	e.t.Helper()
	return e.pageAs(e.adminID, path)
}

func (e *scimEnv) pageAs(uid int64, path string) string {
	e.t.Helper()
	rr := serve(e.h, browserRequest(http.MethodGet, path, superadminJWT(e.t, uid, e.column(uid, "username")), nil))
	if rr.Code != http.StatusOK {
		e.t.Fatalf("GET %s = %d", path, rr.Code)
	}
	return rr.Body.String()
}

func (e *scimEnv) shows(body string, wants ...string) {
	e.t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			e.t.Errorf("the page lacks %q", want)
		}
	}
}

func (e *scimEnv) hides(body string, unwanted ...string) {
	e.t.Helper()
	for _, s := range unwanted {
		if strings.Contains(body, s) {
			e.t.Errorf("the page has %q", s)
		}
	}
}

func TestSSOPage_ShowsATokenOnce(t *testing.T) {
	e := newSCIMEnv(t)
	req := browserRequest(http.MethodPost, "/api/v1/admin/scim/tokens", superadminJWT(t, e.adminID, e.admin), url.Values{"name": {"second"}, "password": {scimAdminPassword}})
	req.Header.Set("HX-Request", "true")
	rr := serve(e.h, req)
	if rr.Code != http.StatusOK || rr.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create = %d, Cache-Control %q", rr.Code, rr.Header().Get("Cache-Control"))
	}
	e.shows(rr.Body.String(), model.SCIMTokenPrefix, "shown again", "second", "Delete a token to create another.")
	page := e.page("/admin/sso")
	e.shows(page, "second", "Delete a token to create another.", "http://localhost/api/scim/v2")
	e.hides(page, model.SCIMTokenPrefix, "shown again")
}

func TestSSOPage_EscapesWhatTheProviderSent(t *testing.T) {
	e := newSCIMGroupEnv(t)
	const evil = `<img src=x onerror=alert(1)>`
	_, email := testutil.SeedUserWithPassword(t, e.db, "jo", "a-local-password")
	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON(evil+"@corp.test.invalid", evil, email)), http.StatusConflict)
	e.mapSCIM(e.createGroup(fmt.Sprintf(`{"displayName":%q}`, evil)), "acme/red")
	body := e.page("/admin/sso")
	e.hides(body, "<img src=x")
	if n := strings.Count(body, "&lt;img src=x"); n < 4 {
		t.Errorf("escaped %d times, want the user name, external ID, group and mapping", n)
	}
}

func TestSSOPage_ConflictsOfferWhatCanBeDone(t *testing.T) {
	e := newSCIMEnv(t)
	plain, c := e.inWay("plain")
	e.shows(e.page("/admin/sso"),
		fmt.Sprintf(`data-scim-pick="%d"`, c.ID), fmt.Sprintf(`data-scim-link="%d"`, c.ID), fmt.Sprintf(`value="%d:%s"`, c.ID, c.Seen()),
		"Never verified", "Link selected")

	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = TRUE WHERE id = $1`, plain)
	body := e.page("/admin/sso")
	e.shows(body, fmt.Sprintf(`data-scim-link="%d"`, c.ID), ", a superadmin.")
	e.hides(body, `data-scim-pick="`)

	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = FALSE, password_hash = '', sso_provider = 'ldap', sso_id = 'plain' WHERE id = $1`, plain)
	body = e.page("/admin/sso")
	e.shows(body, "signs in through LDAP and can&#39;t be linked")
	e.hides(body, `data-scim-link="`, `data-scim-pick="`)
}

func TestSSOPage_SavingSAMLKeepsTheGroupSettings(t *testing.T) {
	e := newGroupEnv(t)
	e.mapGroup("devs", "acme/red")
	e.adminPost("/admin/sso", url.Values{"provider": {"saml"}, "saml_entity_id": {"cz-2"}, "saml_sso_url": {"https://idp.test.invalid/sso"}, "saml_acs_url": {"https://cz.test.invalid/acs"}, "saml_idp_cert": {"CERT"}})
	settings, err := e.svc.GroupSync.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := e.svc.SSO.GetConfig(t.Context(), "saml"); err != nil || cfg.Config[model.SAMLKeyEntityID] != "cz-2" {
		t.Fatalf("the SAML form was not saved: %v %v", cfg, err)
	}
	if settings.Source != model.GroupSourceSAML || settings.Attribute != "groups" || len(settings.Mappings) != 1 {
		t.Errorf("group settings = %+v, want them kept", settings)
	}
}

func TestMemberPages_MarkSyncedMembers(t *testing.T) {
	e := newGroupEnv(t)
	jo := testutil.SeedUser(t, e.db, "jo")
	testutil.Exec(t, e.db, `UPDATE users SET sso_provider = 'saml', sso_id = 'jo' WHERE id = $1`, jo)
	mapping := e.mapGroup("devs", "acme/red")
	e.signIn(jo, "devs")
	remove := "/members/" + e.column(jo, "username") + `"`
	for _, path := range []string{"/acme?tab=people", "/orgs/acme/teams/red"} {
		body := e.pageAs(e.owner, path)
		e.shows(body, "Added by a group at the identity provider")
		e.hides(body, `hx-delete="/api/v1/orgs/acme`+remove, `hx-delete="/api/v1/orgs/acme/teams/red`+remove)
	}
	testutil.Exec(t, e.db, `DELETE FROM group_mappings WHERE id = $1`, mapping)
	e.shows(e.pageAs(e.owner, "/orgs/acme/teams/red"), `hx-delete="/api/v1/orgs/acme/teams/red`+remove)
	e.shows(e.pageAs(e.owner, "/acme?tab=people"), `hx-delete="/api/v1/orgs/acme`+remove)
}

func TestAdminUserPage_ShowsTheProvisioning(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	path := "/admin/users/" + e.column(uid, "username")
	body := e.page(path)
	e.shows(body, "Provisioned by SCIM", "jo@corp.test.invalid", path[len("/admin"):]+"/unlink")
	e.hides(body, "by your identity provider")
	e.want(e.patch(id, "active", false), http.StatusOK)
	e.shows(e.page(path), "by your identity provider", "does so again if it repeats the change")
}

func TestAdminOrgs_SoleOwnerSuspendedOverSCIM(t *testing.T) {
	e := newGroupEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	testutil.Exec(t, e.db, `UPDATE org_members SET user_id = $1 WHERE org_id = $2`, uid, e.org)
	const path = "/admin/organizations?owners=" + model.AdminOrgOwnersNone
	e.hides(e.page(path), `href="/acme"`)
	e.want(e.patch(id, "active", false), http.StatusOK)
	e.shows(e.page(path), `href="/acme"`)
}

func TestAuditLogAPI_TellsSCIMFromAnAccountOfThatName(t *testing.T) {
	e := newSCIMEnv(t)
	named := testutil.SeedUser(t, e.db, "x")
	testutil.Exec(t, e.db, `UPDATE users SET username = 'scim' WHERE id = $1`, named)
	e.create("jo@corp.test.invalid", "ext-jo")
	testutil.Exec(t, e.db, `INSERT INTO audit_log (actor_id, actor_name, action) VALUES ($1, 'scim', 'login')`, named)
	list := func(query string) (ids []*int64) {
		var out []struct {
			Actor struct {
				ID   *int64 `json:"id"`
				Name string `json:"name"`
			} `json:"actor"`
		}
		if err := json.Unmarshal([]byte(e.page("/api/v1/admin/audit-log?"+query)), &out); err != nil {
			t.Fatal(err)
		}
		for _, entry := range out {
			if entry.Actor.Name != "scim" {
				t.Errorf("actor = %q, want scim", entry.Actor.Name)
			}
			ids = append(ids, entry.Actor.ID)
		}
		return ids
	}
	if ids := list("action=scim.user.create"); len(ids) != 1 || ids[0] != nil {
		t.Errorf("SCIM entries have actor IDs %v, want one without", ids)
	}
	if ids := list(fmt.Sprintf("actor_id=%d", named)); len(ids) != 1 || ids[0] == nil || *ids[0] != named {
		t.Errorf("the account's entries have actor IDs %v, want only its own", ids)
	}
}
