package router_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const (
	entraMember = "f648f8d5ea4e4cd38e9c"
	oktaMember  = "23a35c27-23d3-4c03-b4c5-6443c09e7173"
	oktaOther   = "89bb1940-b905-4575-9e7f-6f887cfb368e"
	noSuchUUID  = "00000000-0000-4000-8000-000000000000"
)

func newSCIMGroupEnv(t *testing.T) *groupEnv {
	t.Helper()
	e := newGroupEnv(t)
	e.source(model.GroupSourceSCIM)
	return e
}

func (e *groupEnv) createGroup(body string) string {
	e.t.Helper()
	id, _ := e.want(e.scim(http.MethodPost, "/Groups", body), http.StatusCreated)["id"].(string)
	return id
}

func (e *groupEnv) mapSCIM(id, target string) {
	e.t.Helper()
	e.done(e.adminPost("/api/v1/admin/sso/groups/mappings", url.Values{"source": {"scim"}, "group": {id}, "target": {target}}).Code)
}

func (e *groupEnv) patchGroup(id, body string) {
	e.t.Helper()
	if rr := e.scim(http.MethodPatch, "/Groups/"+id, body); rr.Code != http.StatusNoContent || rr.Body.Len() != 0 {
		e.t.Fatalf("PATCH = %d %s, want an empty 204", rr.Code, rr.Body)
	}
}

func (e *groupEnv) members(id string) string {
	e.t.Helper()
	var out []string
	list, ok := e.want(e.scim(http.MethodGet, "/Groups/"+id, ""), http.StatusOK)["members"].([]any)
	if !ok {
		e.t.Fatal("no members in the answer")
	}
	for _, m := range list {
		out = append(out, m.(map[string]any)["value"].(string))
	}
	return strings.Join(out, " ")
}

func groupPatch(op, path, value string) string {
	if value != "" {
		value = `,"value":` + value
	}
	return fmt.Sprintf(`{"Operations":[{"op":%q,"path":%q%s}]}`, op, path, value)
}

func TestSCIMGroups_Entra(t *testing.T) {
	e := newSCIMGroupEnv(t)
	jo, joUID := e.create("jo@corp.test.invalid", "ext-jo")
	id := e.createGroup(scimFixture(t, "entra-group-create"))

	list := e.want(e.scim(http.MethodGet, "/Groups?excludedAttributes=members&filter="+url.QueryEscape(`displayName eq "displayName"`), ""), http.StatusOK)
	found, _ := list["Resources"].([]any)
	if len(found) != 1 {
		t.Fatalf("lookup = %v, want the group", list)
	}
	if g := found[0].(map[string]any); g["id"] != id || g["externalId"] != "8aa1a0c0-c4c3-4bc0-b4a5-2ef676900159" || g["members"] != nil {
		t.Errorf("group = %v", g)
	}

	e.patchGroup(id, scimFixture(t, "entra-group-add-member", entraMember, jo))
	e.wantIn(joUID, "out")
	e.mapSCIM(id, "acme/red")
	e.wantIn(joUID, "member* red*")
	if got := e.members(id); got != jo {
		t.Errorf("members = %q", got)
	}
	member := e.want(e.scim(http.MethodGet, "/Groups?filter="+url.QueryEscape(fmt.Sprintf(`id eq %q and members eq %q`, id, jo)), ""), http.StatusOK)
	if member["totalResults"] != 1.0 {
		t.Errorf("lookup by member = %v", member)
	}

	e.patchGroup(id, scimFixture(t, "entra-group-patch-name"))
	if n := e.count(`SELECT COUNT(*) FROM group_mappings m JOIN idp_groups g ON g.id = m.group_id WHERE g.name LIKE '%updatedDisplayName'`); n != 1 {
		t.Error("the rename lost the mapping")
	}
	for fixture, placeholder := range map[string]string{
		"entra-group-remove-member": entraMember, "entra-group-remove-member-legacy": "u1091", "entra-group-remove-member-filter": "7f4bc1a3-285e-48ae-8202-5accb43efb0e",
	} {
		e.patchGroup(id, scimFixture(t, "entra-group-add-member", entraMember, jo))
		e.wantIn(joUID, "member* red*")
		e.patchGroup(id, scimFixture(t, fixture))
		e.wantIn(joUID, "member* red*")
		e.patchGroup(id, scimFixture(t, fixture, placeholder, jo))
		e.wantIn(joUID, "out")
	}
	meta := e.audited(model.AuditActionSSOMemberRemove)
	if meta["token"] != "test" || meta["organization"] != "acme" {
		t.Errorf("audit = %v", meta)
	}
	if n := e.count(`SELECT COUNT(*) FROM audit_log WHERE action LIKE 'sso.member.%' AND (actor_name <> 'scim' OR actor_id IS NOT NULL)`); n != 0 {
		t.Errorf("%d entries with another actor", n)
	}
}

func TestSCIMGroups_Okta(t *testing.T) {
	e := newSCIMGroupEnv(t)
	jo, joUID := e.create("jo@corp.test.invalid", "ext-jo")
	al, alUID := e.create("al@corp.test.invalid", "ext-al")
	id := e.createGroup(scimFixture(t, "okta-group-create"))
	if got := e.members(id); got != "" {
		t.Errorf("members = %q, want an empty list", got)
	}
	e.mapSCIM(id, "acme/blue")

	e.patchGroup(id, scimFixture(t, "okta-group-replace-members", oktaMember, jo, oktaOther, al))
	e.wantIn(joUID, "member* blue*")
	e.wantIn(alUID, "member* blue*")
	e.want(e.scim(http.MethodPut, "/Groups/"+id, scimFixture(t, "okta-group-put", oktaMember, al)), http.StatusOK)
	e.wantIn(joUID, "out")
	e.patchGroup(id, scimFixture(t, "okta-group-patch-members", oktaMember, jo, oktaOther, al))
	e.wantIn(joUID, "member* blue*")
	e.wantIn(alUID, "out")
	e.patchGroup(id, scimFixture(t, "okta-group-patch-name", "Test SCIMv2", "Renamed"))
	e.want(e.scim(http.MethodPut, "/Groups/"+id, `{"displayName":"Again"}`), http.StatusOK)
	if got := e.members(id); got != jo {
		t.Errorf("members after two renames = %q, want them kept", got)
	}
	e.want(e.scim(http.MethodDelete, "/Groups/"+id, ""), http.StatusNoContent)
	e.wantIn(joUID, "out")
	e.want(e.scim(http.MethodGet, "/Groups/"+id, ""), http.StatusNotFound)
	if n := e.count(`SELECT COUNT(*) FROM group_mappings`); n != 0 {
		t.Error("the mapping of a deleted group is left")
	}
}

func TestSCIMGroups_Refusals(t *testing.T) {
	e := newSCIMGroupEnv(t)
	jo, _ := e.create("jo@corp.test.invalid", "ext-jo")
	id := e.createGroup(`{"displayName":"Eng","externalId":"g1","members":[{"value":"` + jo + `"}]}`)
	other := e.createGroup(`{"displayName":"Ops"}`)
	for name, c := range map[string]struct {
		method, path, body string
		status             int
	}{
		"same name, other case":  {http.MethodPost, "/Groups", `{"displayName":"ENG"}`, http.StatusConflict},
		"same externalId":        {http.MethodPost, "/Groups", `{"displayName":"x","externalId":"g1"}`, http.StatusConflict},
		"rename to a taken name": {http.MethodPatch, "/Groups/" + other, groupPatch("replace", "displayName", `"eng"`), http.StatusConflict},
		"no name":                {http.MethodPost, "/Groups", `{}`, http.StatusBadRequest},
		"empty name":             {http.MethodPut, "/Groups/" + id, `{"displayName":""}`, http.StatusBadRequest},
		"unknown member":         {http.MethodPatch, "/Groups/" + id, groupPatch("add", "members", `[{"value":"`+noSuchUUID+`"}]`), http.StatusBadRequest},
		"member that is no ID":   {http.MethodPost, "/Groups", `{"displayName":"x","members":[{"value":"jo"}]}`, http.StatusBadRequest},
		"members as text":        {http.MethodPatch, "/Groups/" + id, groupPatch("replace", "members", `"jo"`), http.StatusBadRequest},
		"unknown op":             {http.MethodPatch, "/Groups/" + id, groupPatch("move", "members", `[]`), http.StatusBadRequest},
		"unclear removal":        {http.MethodPatch, "/Groups/" + id, groupPatch("remove", `members[display eq "jo"]`, ""), http.StatusBadRequest},
		"no such group":          {http.MethodPatch, "/Groups/" + noSuchUUID, groupPatch("replace", "displayName", `"x"`), http.StatusNotFound},
		"no such group, delete":  {http.MethodDelete, "/Groups/nope", "", http.StatusNotFound},
		"unsupported filter":     {http.MethodGet, "/Groups?filter=" + url.QueryEscape(`displayName sw "E"`), "", http.StatusBadRequest},
	} {
		if rr := e.scim(c.method, c.path, c.body); rr.Code != c.status {
			t.Errorf("%s = %d, want %d: %s", name, rr.Code, c.status, rr.Body)
		}
	}
	if got := e.members(id); got != jo {
		t.Errorf("members = %q: a refused request changed them", got)
	}
	if n := e.count(`SELECT COUNT(*) FROM idp_groups`); n != 2 {
		t.Errorf("%d groups, want 2", n)
	}
	e.patchGroup(id, groupPatch("remove", "members", `[]`))
	if got := e.members(id); got != jo {
		t.Error("removing nobody removed someone")
	}
	e.patchGroup(id, groupPatch("remove", "members", ""))
	if got := e.members(id); got != "" {
		t.Errorf("members = %q, want none", got)
	}
}

func TestSCIMGroups_AnotherSourceStoresOnly(t *testing.T) {
	e := newSCIMGroupEnv(t)
	jo, joUID := e.create("jo@corp.test.invalid", "ext-jo")
	id := e.createGroup(`{"displayName":"Eng"}`)
	e.mapSCIM(id, "acme/red")
	for _, source := range []string{model.GroupSourceOff, model.GroupSourceSAML} {
		e.source(source)
		e.patchGroup(id, groupPatch("add", "members", `[{"value":"`+jo+`"}]`))
		e.wantIn(joUID, "out")
	}
	if got := e.members(id); got != jo {
		t.Errorf("members = %q, want them stored", got)
	}
	e.source(model.GroupSourceSCIM)
	e.wantIn(joUID, "out")
	e.patchGroup(id, groupPatch("add", "members", `[{"value":"`+jo+`"}]`))
	e.wantIn(joUID, "member* red*")
}

func TestSCIMGroups_ConcurrentChanges(t *testing.T) {
	e := newSCIMGroupEnv(t)
	jo, joUID := e.create("jo@corp.test.invalid", "ext-jo")
	eng, ops := e.createGroup(`{"displayName":"Eng"}`), e.createGroup(`{"displayName":"Ops"}`)
	e.mapSCIM(eng, "acme/red")
	e.mapSCIM(ops, "acme/red")
	add, remove := groupPatch("add", "members", `[{"value":"`+jo+`"}]`), groupPatch("remove", "members", `[{"value":"`+jo+`"}]`)
	for range 15 {
		e.patchGroup(ops, remove)
		e.patchGroup(eng, add)
		done := make(chan int, 2)
		go func() { done <- e.scim(http.MethodPatch, "/Groups/"+eng, remove).Code }()
		go func() { done <- e.scim(http.MethodPatch, "/Groups/"+ops, add).Code }()
		for range 2 {
			if code := <-done; code != http.StatusNoContent {
				t.Fatalf("PATCH = %d", code)
			}
		}
		e.wantIn(joUID, "member* red*")
	}
}

func TestSCIMGroups_LocalAccountsStayInvisible(t *testing.T) {
	e := newSCIMGroupEnv(t)
	uid := testutil.SeedUser(t, e.db, "local")
	rr := e.scim(http.MethodPost, "/Groups", fmt.Sprintf(`{"displayName":"x","members":[{"value":"%d"}]}`, uid))
	if rr.Code != http.StatusBadRequest {
		t.Errorf("a local account as a member = %d, want 400", rr.Code)
	}
}

func TestSCIM_Authentik(t *testing.T) {
	const joyID, liID = "e8c08808-711f-4d25-934e-c750cfab7519", "e8de6cc0-5c7e-4383-8842-80096222bc87"
	e := newSCIMGroupEnv(t)
	joy, _ := e.want(e.scim(http.MethodPost, "/Users", scimFixture(t, "authentik-user-create")), http.StatusCreated)["id"].(string)
	uid := e.account(joy)
	group := e.createGroup(scimFixture(t, "authentik-group-create"))
	e.mapSCIM(group, "acme/red")
	e.patchGroup(group, scimFixture(t, "authentik-group-add-member", joyID, joy))
	e.wantIn(uid, "member* red*")

	e.want(e.scim(http.MethodPut, "/Users/"+joy, scimFixture(t, "authentik-user-rename", joyID, joy)), http.StatusOK)
	e.wantColumns(uid, map[string]string{"username": "joy-new", "sso_id": "joy.new@corp.example.test", "email": "joy@corp.example.test"})
	e.patchGroup(group, scimFixture(t, "authentik-group-rename"))
	if name := e.want(e.scim(http.MethodGet, "/Groups/"+group, ""), http.StatusOK)["displayName"]; name != "Engineers" {
		t.Errorf("group = %v, want Engineers", name)
	}
	e.wantIn(uid, "member* red*")

	e.want(e.scim(http.MethodPut, "/Users/"+joy, scimFixture(t, "authentik-user-suspend", joyID, joy)), http.StatusOK)
	e.wantColumns(uid, map[string]string{"suspended_by_scim": "true"})
	e.patchGroup(group, scimFixture(t, "authentik-group-remove-member", liID, joy))
	e.wantIn(uid, "out")
}
