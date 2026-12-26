package router_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type groupEnv struct {
	*scimEnv
	org   int64
	owner int64
	teams map[string]int64
}

// newGroupEnv has the organization "acme" with an owner and the teams red and blue, and groups from SAML.
func newGroupEnv(t *testing.T) *groupEnv {
	t.Helper()
	e := &groupEnv{scimEnv: newSCIMEnv(t), teams: map[string]int64{}}
	e.owner = testutil.SeedUser(t, e.db, "owner")
	if err := e.db.QueryRow(`INSERT INTO organizations (name) VALUES ('acme') RETURNING id`).Scan(&e.org); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'owner')`, e.org, e.owner)
	for _, name := range []string{"red", "blue"} {
		var id int64
		if err := e.db.QueryRow(`INSERT INTO teams (org_id, name, slug) VALUES ($1, $2, $2) RETURNING id`, e.org, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		e.teams[name] = id
	}
	e.source(model.GroupSourceSAML)
	return e
}

func (e *groupEnv) source(source string) {
	e.t.Helper()
	e.done(e.adminPost("/api/v1/admin/sso/groups/settings", url.Values{"source": {source}, "attribute": {"groups"}}).Code)
}

func (e *groupEnv) done(code int) {
	e.t.Helper()
	if code != http.StatusSeeOther {
		e.t.Fatalf("status = %d, want 303", code)
	}
}

func (e *groupEnv) mapGroup(group, target string) int64 {
	e.t.Helper()
	e.done(e.adminPost("/api/v1/admin/sso/groups/mappings", url.Values{"source": {"saml"}, "group": {group}, "target": {target}}).Code)
	return int64(e.count(`SELECT MAX(id) FROM group_mappings`))
}

func (e *groupEnv) unmap(id int64) {
	e.t.Helper()
	e.done(e.adminPost(fmt.Sprintf("/api/v1/admin/sso/groups/mappings/%d/delete", id), url.Values{}).Code)
}

func (e *groupEnv) signIn(uid int64, groups ...string) {
	e.t.Helper()
	if err := e.svc.GroupSync.SetSAMLGroups(context.Background(), uid, groups); err != nil {
		e.t.Fatal(err)
	}
}

// in describes a person's memberships as "role[*] team[*]…", a star marking a synced one.
func (e *groupEnv) in(uid int64) string {
	e.t.Helper()
	var s string
	if err := e.db.QueryRow(
		`SELECT COALESCE((SELECT role || CASE WHEN synced THEN '*' ELSE '' END FROM org_members WHERE org_id = $1 AND user_id = $2), 'out')
		     || COALESCE((SELECT string_agg(' ' || t.slug || CASE WHEN tm.synced THEN '*' ELSE '' END, '' ORDER BY t.slug)
		                    FROM team_members tm JOIN teams t ON t.id = tm.team_id WHERE t.org_id = $1 AND tm.user_id = $2), '')`,
		e.org, uid).Scan(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func (e *groupEnv) wantIn(uid int64, want string) {
	e.t.Helper()
	if got := e.in(uid); got != want {
		e.t.Errorf("memberships = %q, want %q", got, want)
	}
}

func (e *groupEnv) as(uid int64, method, path string, form url.Values) int {
	e.t.Helper()
	return serve(e.h, browserRequest(method, path, superadminJWT(e.t, uid, e.column(uid, "username")), form)).Code
}

func TestGroupSync_FollowsTheGroups(t *testing.T) {
	e := newGroupEnv(t)
	jo := testutil.SeedUser(t, e.db, "jo")
	e.mapGroup("eng", "acme/red")
	e.mapGroup("ops", "acme/red")
	e.mapGroup("ops", "acme/blue")
	e.mapGroup("staff", "acme")

	e.signIn(jo, "eng", "ops", "unmapped", "ENG")
	e.wantIn(jo, "member* blue* red*")
	if meta := e.audited(model.AuditActionSSOMemberAdd); meta["organization"] != "acme" || meta["team"] == nil || meta["group"] == nil {
		t.Errorf("audit = %v", meta)
	}
	if n := e.count(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND actor_name = 'saml' AND actor_id IS NULL`, model.AuditActionSSOMemberAdd); n != 3 {
		t.Errorf("%d additions recorded, want 3", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM idp_groups WHERE name IN ('unmapped', 'ENG')`); n != 0 {
		t.Error("a group without a mapping was stored")
	}
	e.signIn(jo, "eng")
	e.wantIn(jo, "member* red*")
	e.signIn(jo, "staff")
	e.wantIn(jo, "member*")
	e.signIn(jo)
	e.wantIn(jo, "out")
	if n := e.count(`SELECT COUNT(*) FROM audit_log WHERE action = $1`, model.AuditActionSSOMemberRemove); n != 3 {
		t.Errorf("%d removals recorded, want 3", n)
	}
}

func TestGroupSync_LeavesWhatWasMadeByHand(t *testing.T) {
	e := newGroupEnv(t)
	manual := testutil.SeedUser(t, e.db, "manual")
	testutil.Exec(t, e.db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'member')`, e.org, manual)
	testutil.Exec(t, e.db, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, e.teams["red"], manual)
	e.mapGroup("eng", "acme/red")
	e.mapGroup("eng", "acme/blue")
	for _, uid := range []int64{manual, e.owner} {
		e.signIn(uid, "eng")
	}
	e.wantIn(manual, "member blue* red")
	e.wantIn(e.owner, "owner blue* red*")
	e.signIn(manual)
	e.signIn(e.owner)
	e.wantIn(manual, "member red")
	e.wantIn(e.owner, "owner")
}

func TestGroupSync_OrganizationOutlivesTheGroupWhileATeamHolds(t *testing.T) {
	e := newGroupEnv(t)
	jo := testutil.SeedUser(t, e.db, "jo")
	name := e.column(jo, "username")
	e.mapGroup("eng", "acme/red")
	e.signIn(jo, "eng")
	if code := e.as(e.owner, http.MethodPost, "/api/v1/orgs/acme/teams/blue/members", url.Values{"username": {name}}); code >= 300 {
		t.Fatalf("add to a team = %d", code)
	}
	e.signIn(jo)
	e.wantIn(jo, "member* blue")
	if code := e.as(e.owner, http.MethodDelete, "/api/v1/orgs/acme/teams/blue/members/"+name, nil); code >= 300 {
		t.Fatalf("remove from a team = %d", code)
	}
	e.wantIn(jo, "out")
}

func TestGroupSync_OwnersAreNeverSynced(t *testing.T) {
	for name, promote := range map[string]func(e *groupEnv, username string) int{
		"by an owner": func(e *groupEnv, username string) int {
			testutil.SetPassword(e.t, e.db, e.owner, "an-owner-password")
			return e.as(e.owner, http.MethodPost, "/api/v1/orgs/acme/members/"+username+"/role", url.Values{"role": {"owner"}, "password": {"an-owner-password"}})
		},
		"by a superadmin": func(e *groupEnv, username string) int {
			return e.adminPost("/api/v1/admin/orgs/acme/owners", url.Values{"username": {username}}).Code
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newGroupEnv(t)
			jo := testutil.SeedUser(t, e.db, "jo")
			e.mapGroup("eng", "acme/red")
			e.signIn(jo, "eng")
			if code := promote(e, e.column(jo, "username")); code >= 400 {
				t.Fatalf("promote = %d", code)
			}
			e.wantIn(jo, "owner red*")
			e.signIn(jo)
			e.wantIn(jo, "owner")
		})
	}
}

func TestGroupSync_RemovalIsRefusedWhileOn(t *testing.T) {
	e := newGroupEnv(t)
	jo := testutil.SeedUser(t, e.db, "jo")
	member, team := "/api/v1/orgs/acme/members/"+e.column(jo, "username"), "/api/v1/orgs/acme/teams/red/members/"+e.column(jo, "username")
	e.mapGroup("eng", "acme/red")
	e.signIn(jo, "eng")
	for name, code := range map[string]int{
		"by the owner": e.as(e.owner, http.MethodDelete, member, nil), "leaving": e.as(jo, http.MethodDelete, member, nil),
		"from the team": e.as(e.owner, http.MethodDelete, team, nil),
	} {
		if code != http.StatusConflict {
			t.Errorf("%s = %d, want 409", name, code)
		}
	}
	e.wantIn(jo, "member* red*")
	e.source(model.GroupSourceOff)
	e.wantIn(jo, "member* red*")
	if code := e.as(e.owner, http.MethodDelete, team, nil); code != http.StatusNoContent {
		t.Errorf("from the team while off = %d, want 204", code)
	}
	e.wantIn(jo, "member*")
	if code := e.as(jo, http.MethodDelete, member, nil); code != http.StatusNoContent {
		t.Errorf("leaving while off = %d, want 204", code)
	}
	e.wantIn(jo, "out")
}

func TestGroupSync_RemovalOfAHandAddedMemberInTheGroup(t *testing.T) {
	e := newGroupEnv(t)
	jo := testutil.SeedUser(t, e.db, "jo")
	testutil.Exec(t, e.db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'member')`, e.org, jo)
	testutil.Exec(t, e.db, `INSERT INTO team_members (team_id, user_id) VALUES ($1, $2)`, e.teams["red"], jo)
	e.mapGroup("eng", "acme/red")
	e.signIn(jo, "eng")
	member, team := "/api/v1/orgs/acme/members/"+e.column(jo, "username"), "/api/v1/orgs/acme/teams/red/members/"+e.column(jo, "username")
	for _, path := range []string{team, member} {
		if code := e.as(e.owner, http.MethodDelete, path, nil); code != http.StatusConflict {
			t.Errorf("DELETE %s = %d, want 409: the next sync would add them again", path, code)
		}
	}
	e.wantIn(jo, "member red")
	e.signIn(jo)
	for _, path := range []string{team, member} {
		if code := e.as(e.owner, http.MethodDelete, path, nil); code != http.StatusNoContent {
			t.Errorf("DELETE %s after leaving the group = %d, want 204", path, code)
		}
	}
	e.wantIn(jo, "out")
}

func TestGroupSync_WhatNoGroupGivesCanBeRemoved(t *testing.T) {
	e := newGroupEnv(t)
	jo := testutil.SeedUser(t, e.db, "jo")
	name := e.column(jo, "username")
	e.mapGroup("eng", "acme/red")
	e.signIn(jo, "eng")
	e.source(model.GroupSourceSCIM)
	if code := e.as(e.owner, http.MethodDelete, "/api/v1/orgs/acme/teams/red/members/"+name, nil); code != http.StatusNoContent {
		t.Errorf("from the team = %d, want 204", code)
	}
	e.wantIn(jo, "out")
	e.source(model.GroupSourceSAML)
	e.signIn(jo, "eng")
	e.source(model.GroupSourceSCIM)
	if code := e.as(e.owner, http.MethodDelete, "/api/v1/orgs/acme/members/"+name, nil); code != http.StatusNoContent {
		t.Errorf("from the organization = %d, want 204", code)
	}
	e.wantIn(jo, "out")
}

func TestGroupSync_SwitchingTheSourceRemovesNobody(t *testing.T) {
	e := newGroupEnv(t)
	jo, al := testutil.SeedUser(t, e.db, "jo"), testutil.SeedUser(t, e.db, "al")
	eng := e.mapGroup("eng", "acme/red")
	ops := e.mapGroup("ops", "acme/red")
	e.signIn(jo, "eng")
	e.signIn(al, "ops")
	testutil.Exec(t, e.db, `DELETE FROM idp_group_members WHERE user_id = $1`, al)
	for _, source := range []string{"scim", "off", "saml"} {
		e.source(source)
		e.wantIn(jo, "member* red*")
	}
	e.unmap(eng)
	e.wantIn(jo, "out")
	e.wantIn(al, "member* red*")
	e.unmap(ops)
	e.wantIn(al, "out")
	if n := e.count(`SELECT COUNT(*) FROM idp_groups`); n != 0 {
		t.Errorf("%d groups left, want 0", n)
	}
}

func TestGroupSync_DeletingATargetLeavesNothing(t *testing.T) {
	e := newGroupEnv(t)
	jo := testutil.SeedUser(t, e.db, "jo")
	e.mapGroup("eng", "acme/red")
	e.mapGroup("ops", "acme")
	e.signIn(jo, "eng")
	if code := e.as(e.owner, http.MethodDelete, "/api/v1/orgs/acme/teams/red", nil); code >= 300 {
		t.Fatalf("delete team = %d", code)
	}
	e.wantIn(jo, "out")
	if n := e.count(`SELECT COUNT(*) FROM idp_groups`); n != 1 {
		t.Errorf("%d groups left, want the one mapped to the organization", n)
	}
	if err := e.svc.Org.Delete(context.Background(), e.org, e.owner); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT (SELECT COUNT(*) FROM idp_groups) + (SELECT COUNT(*) FROM group_mappings) + (SELECT COUNT(*) FROM idp_group_members)`); n != 0 {
		t.Errorf("%d rows left, want 0", n)
	}
}

func TestGroupSync_MappingRefusals(t *testing.T) {
	e := newGroupEnv(t)
	e.mapGroup("eng", "acme/red")
	post := func(source, group, target string) int {
		return e.adminPost("/api/v1/admin/sso/groups/mappings", url.Values{"source": {source}, "group": {group}, "target": {target}}).Code
	}
	for name, c := range map[string]struct{ got, want int }{
		"twice":                  {post("saml", "eng", "acme/red"), http.StatusConflict},
		"no such organization":   {post("saml", "x", "nope"), http.StatusUnprocessableEntity},
		"no such team":           {post("saml", "x", "acme/nope"), http.StatusUnprocessableEntity},
		"no team name":           {post("saml", "x", "acme/"), http.StatusUnprocessableEntity},
		"no group":               {post("saml", " ", "acme"), http.StatusUnprocessableEntity},
		"another source":         {post("scim", "x", "acme"), http.StatusConflict},
		"wrong password":         {e.adminPost("/api/v1/admin/sso/groups/mappings", url.Values{"password": {"no"}, "source": {"saml"}, "group": {"x"}, "target": {"acme"}}).Code, http.StatusForbidden},
		"not a superadmin":       {e.as(testutil.SeedUser(t, e.db, "plain"), http.MethodPost, "/api/v1/admin/sso/groups/mappings", url.Values{"source": {"saml"}, "group": {"x"}, "target": {"acme"}}), http.StatusForbidden},
		"SAML without attribute": {e.adminPost("/api/v1/admin/sso/groups/settings", url.Values{"source": {"saml"}}).Code, http.StatusUnprocessableEntity},
		"unknown source":         {e.adminPost("/api/v1/admin/sso/groups/settings", url.Values{"source": {"ldap"}}).Code, http.StatusUnprocessableEntity},
		"delete nothing":         {e.adminPost("/api/v1/admin/sso/groups/mappings/999999/delete", url.Values{}).Code, http.StatusNotFound},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", name, c.got, c.want)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM idp_groups`); n != 1 {
		t.Errorf("%d groups, want 1: a refused mapping left its group", n)
	}
}

func TestGroupSync_Races(t *testing.T) {
	e := newGroupEnv(t)
	jo := testutil.SeedUser(t, e.db, "jo")
	name := e.column(jo, "username")
	e.mapGroup("eng", "acme/red")
	at := func(fns ...func()) {
		var wg sync.WaitGroup
		for _, fn := range fns {
			wg.Go(fn)
		}
		wg.Wait()
	}
	sync := func(groups ...string) func() {
		return func() {
			if err := e.svc.GroupSync.SetSAMLGroups(context.Background(), jo, groups); err != nil {
				t.Errorf("sync: %v", err)
			}
		}
	}
	for range 15 {
		testutil.Exec(t, e.db, `DELETE FROM org_members WHERE user_id = $1`, jo)
		testutil.Exec(t, e.db, `DELETE FROM team_members WHERE user_id = $1`, jo)
		testutil.Exec(t, e.db, `INSERT INTO org_members (org_id, user_id, role) VALUES ($1, $2, 'member')`, e.org, jo)
		at(sync("eng"), func() { e.as(e.owner, http.MethodDelete, "/api/v1/orgs/acme/members/"+name, nil) })
		if got := e.in(jo); got != "member* red*" && got != "member red*" {
			t.Fatalf("sync against a removal = %q, want a member in the team", got)
		}

		sync("eng")()
		at(sync(), func() {
			if err := e.svc.Org.UpdateMemberRole(context.Background(), e.org, e.owner, jo, model.OrgRoleOwner); err != nil && err.Error() != "member not found" {
				t.Errorf("promote: %v", err)
			}
		})
		if got := e.in(jo); got != "out" && got != "owner" && got != "member" {
			t.Fatalf("sync against a promotion = %q, want out or an owner", got)
		}

		testutil.Exec(t, e.db, `DELETE FROM org_members WHERE user_id = $1`, jo)
		sync("eng")()
		at(sync(), func() {
			if _, _, err := e.svc.Org.AdminAddOwner(context.Background(), "acme", name); err != nil {
				t.Errorf("add owner: %v", err)
			}
		})
		if got := e.in(jo); got != "owner" {
			t.Fatalf("sync against a superadmin's promotion = %q, want an owner", got)
		}
	}
}

func TestGroupSync_UnlinkKeepsAndDeleteDrops(t *testing.T) {
	e := newGroupEnv(t)
	e.mapGroup("eng", "acme/red")
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	_, other := e.create("al@corp.test.invalid", "ext-al")
	e.signIn(uid, "eng")
	e.signIn(other, "eng")
	e.want(e.scim(http.MethodDelete, "/Users/"+id, ""), http.StatusNoContent)
	e.wantIn(uid, "out")
	if n := e.count(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND actor_name = 'scim' AND target_id = $2`, model.AuditActionSSOMemberRemove, uid); n != 2 {
		t.Errorf("%d removals recorded for DELETE, want the team and the organization", n)
	}
	if rr := e.adminPost("/api/v1/admin/users/"+e.column(other, "username")+"/unlink", url.Values{}); rr.Code >= 400 {
		t.Fatalf("unlink = %d %s", rr.Code, rr.Body)
	}
	e.wantIn(other, "member red")
	if n := e.count(`SELECT COUNT(*) FROM idp_group_members`); n != 0 {
		t.Errorf("%d group members left, want 0", n)
	}
}

func TestGroupSync_UnlinkAgainstASync(t *testing.T) {
	e := newGroupEnv(t)
	e.mapGroup("eng", "acme/red")
	jo := testutil.SeedUser(t, e.db, "jo")
	name := e.column(jo, "username")
	for range 15 {
		testutil.Exec(t, e.db, `UPDATE users SET sso_provider = 'saml', sso_id = 'jo' WHERE id = $1`, jo)
		e.signIn(jo, "eng")
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := e.svc.GroupSync.SetSAMLGroups(context.Background(), jo, nil); err != nil {
				t.Errorf("sync: %v", err)
			}
		})
		wg.Go(func() {
			if rr := e.adminPost("/api/v1/admin/users/"+name+"/unlink", url.Values{}); rr.Code != http.StatusSeeOther {
				t.Errorf("unlink = %d %s", rr.Code, rr.Body)
			}
		})
		wg.Wait()
	}
}
