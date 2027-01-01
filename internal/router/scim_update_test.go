package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func scimPatchJSON(path string, value any) string {
	op := map[string]any{"op": "Replace", "value": value}
	if path != "" {
		op["path"] = path
	}
	b, _ := json.Marshal(map[string]any{"schemas": []string{"urn:ietf:params:scim:api:messages:2.0:PatchOp"}, "Operations": []any{op}})
	return string(b)
}

func (e *scimEnv) patch(id, path string, value any) *httptest.ResponseRecorder {
	return e.scim(http.MethodPatch, "/Users/"+id, scimPatchJSON(path, value))
}

func (e *scimEnv) conflict(kind string) (reason, wanted string) {
	e.t.Helper()
	if n := e.count(`SELECT COUNT(*) FROM scim_conflicts WHERE kind = $1`, kind); n != 1 {
		e.t.Fatalf("%d %s conflicts, want 1", n, kind)
	}
	if err := e.db.QueryRow(`SELECT reason, wanted_username FROM scim_conflicts WHERE kind = $1`, kind).Scan(&reason, &wanted); err != nil {
		e.t.Fatal(err)
	}
	return reason, wanted
}

func (e *scimEnv) noConflicts() {
	e.t.Helper()
	if n := e.count(`SELECT COUNT(*) FROM scim_conflicts`); n != 0 {
		e.t.Errorf("%d conflicts, want none", n)
	}
}

func (e *scimEnv) wantColumns(userID int64, want map[string]string) {
	e.t.Helper()
	for column, v := range want {
		if got := e.column(userID, column); got != v {
			e.t.Errorf("%s = %q, want %q", column, got, v)
		}
	}
}

func TestSCIMUpdate_EntraPatches(t *testing.T) {
	e := newSCIMEnv(t)
	out := e.want(e.scim(http.MethodPost, "/Users", scimFixture(t, "entra-user-create")), http.StatusCreated)
	id := out["id"].(string)
	uid := e.account(id)

	out = e.want(e.scim(http.MethodPatch, "/Users/"+id, scimFixture(t, "entra-user-patch-email-name")), http.StatusOK)
	e.wantColumns(uid, map[string]string{"email": "updatedEmail@microsoft.com", "name": "givenName updatedFamilyName"})
	if name := out["name"].(map[string]any); name["familyName"] != "updatedFamilyName" || name["formatted"] != "givenName updatedFamilyName" {
		t.Errorf("name = %v", name)
	}

	e.want(e.scim(http.MethodPatch, "/Users/"+id, scimFixture(t, "entra-user-patch-username")), http.StatusOK)
	e.wantColumns(uid, map[string]string{"sso_id": "5b50642d-79fc-4410-9e90-4c077cdd1a59@testuser.com", "username": "5b50642d-79fc-4410-9e90-4c077cdd1a59"})

	e.want(e.scim(http.MethodPatch, "/Users/"+id, scimFixture(t, "entra-user-patch-many")), http.StatusOK)
	e.wantColumns(uid, map[string]string{"email": "TestBcwqnm@test.microsoft.com", "name": "Pvlo"})
	if out := e.find(`externalId eq "Eqpj"`); out["totalResults"] != 1.0 {
		t.Errorf("externalId was not changed: %v", out)
	}
	e.want(e.scim(http.MethodPatch, "/Users/"+id, scimFixture(t, "entra-user-patch-pathless")), http.StatusOK)
	e.wantColumns(uid, map[string]string{"email": "TestMhvaes@test.microsoft.com", "name": "Bjfe"})
	out = e.want(e.scim(http.MethodGet, "/Users/"+id, ""), http.StatusOK)
	if name := out["name"].(map[string]any); name["givenName"] != "Kkom" || name["familyName"] != "Unua" {
		t.Errorf("dotted keys were not read: %v", name)
	}

	for _, name := range []string{"entra-user-disable", "entra-user-disable-string"} {
		e.want(e.patch(id, "active", true), http.StatusOK)
		out := e.want(e.scim(http.MethodPatch, "/Users/"+id, scimFixture(t, name)), http.StatusOK)
		if out["active"] != false || e.column(uid, "suspended_at") == "" {
			t.Errorf("%s: active = %v", name, out["active"])
		}
	}
	e.noConflicts()
}

func TestSCIMUpdate_OktaPutAndPatch(t *testing.T) {
	e := newSCIMEnv(t)
	out := e.want(e.scim(http.MethodPost, "/Users", scimFixture(t, "okta-user-create")), http.StatusCreated)
	id := out["id"].(string)
	uid := e.account(id)
	put := scimFixture(t, "okta-user-put", "23a35c27-23d3-4c03-b4c5-6443c09e7173", id)
	out = e.want(e.scim(http.MethodPut, "/Users/"+id, put), http.StatusOK)
	if out["name"].(map[string]any)["givenName"] != "Another" || out["externalId"] != "00ujl29u0le5T6Aj10h7" {
		t.Errorf("after PUT = %v; want the new name and the externalId it left out", out)
	}
	e.wantColumns(uid, map[string]string{"name": "Another User"})
	e.want(e.patch(id, "displayName", "Annie"), http.StatusOK)
	e.want(e.patch(id, "name.givenName", "Ann"), http.StatusOK)
	e.wantColumns(uid, map[string]string{"name": "Annie"})
	e.want(e.scim(http.MethodPatch, "/Users/"+id, scimFixture(t, "okta-user-deactivate")), http.StatusOK)
	if e.column(uid, "suspended_at") == "" {
		t.Error("a path-less replace didn't suspend")
	}
	noActive := strings.Replace(put, `"active": true,`, "", 1)
	if out := e.want(e.scim(http.MethodPut, "/Users/"+id, noActive), http.StatusOK); out["active"] != false {
		t.Error("a PUT without active let the account back in")
	}
	e.want(e.scim(http.MethodPut, "/Users/"+id, put), http.StatusOK)
	if e.column(uid, "suspended_at") != "" {
		t.Error("a PUT with active: true didn't unsuspend")
	}
}

func TestSCIMUpdate_RefusesBadPatches(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	before := e.column(uid, "to_jsonb(users)")
	for name, body := range map[string]string{
		"not JSON": "{", "no operations": `{"Operations":[]}`, "unknown op": `{"Operations":[{"op":"move","path":"userName","value":"x"}]}`,
		"unreadable active": scimPatchJSON("active", "maybe"), "number as active": scimPatchJSON("active", 0), "empty userName": scimPatchJSON("userName", ""),
		"userName removed": `{"Operations":[{"op":"remove","path":"userName"}]}`, "path-less string": scimPatchJSON("", "x"), "not an address": scimPatchJSON(`emails[type eq "work"].value`, "nope"),
	} {
		if rr := e.scim(http.MethodPatch, "/Users/"+id, body); rr.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s, want 400", name, rr.Code, rr.Body)
		}
	}
	e.want(e.patch(id, "nickName", "Babs"), http.StatusOK)
	if after := e.column(uid, "to_jsonb(users)"); after != before {
		t.Errorf("a refused or empty change wrote the account:\n%s\n%s", before, after)
	}
	e.want(e.patch("00000000-0000-0000-0000-000000000000", "active", true), http.StatusNotFound)
}

func TestSCIMUpdate_RenameKeepsIdentityWhenRefused(t *testing.T) {
	testutil.Parallel(t)
	for name, tt := range map[string]struct {
		block  func(e *scimEnv, uid int64)
		reason string
	}{
		"taken": {func(e *scimEnv, _ int64) {
			testutil.Exec(e.t, e.db, `UPDATE users SET username = 'new-name' WHERE id = $1`, testutil.SeedUser(e.t, e.db, "x"))
		}, model.SCIMReasonUsernameTaken},
		"held": {func(e *scimEnv, _ int64) {
			testutil.Exec(e.t, e.db, `INSERT INTO user_aliases (name, user_id, held_until) VALUES ('new-name', $1, NOW() + INTERVAL '1 hour')`, e.adminID)
		}, model.SCIMReasonUsernameTaken},
		"leftover directory": {func(e *scimEnv, uid int64) {
			for _, dir := range []string{"new-name", e.column(uid, "username")} {
				if err := os.MkdirAll(filepath.Join(e.reposDir, dir, "x.git"), 0o755); err != nil {
					e.t.Fatal(err)
				}
			}
		}, model.SCIMReasonUsernameTaken},
		"syncing mirror": {func(e *scimEnv, uid int64) {
			repo := testutil.SeedRepo(e.t, e.db, uid, "jo", "m")
			testutil.Exec(e.t, e.db, `INSERT INTO repo_mirrors (repo_id, remote_url, interval_seconds, next_sync_at, lease_until)
				VALUES ($1, 'https://x.test.invalid/a.git', 3600, NOW(), NOW() + INTERVAL '1 hour')`, repo)
		}, model.SCIMReasonRepoSyncing},
		"running import": {func(e *scimEnv, uid int64) {
			testutil.Exec(e.t, e.db, `INSERT INTO imports (id, user_id, owner_id, source_url, owner_name, name, status)
				VALUES ('scim-rename', $1, $1, 'https://x.test.invalid/a', 'jo', 'x', 'running')`, uid)
		}, model.SCIMReasonRepoImporting},
		"repository being created": {func(e *scimEnv, uid int64) {
			repo := testutil.SeedRepo(e.t, e.db, uid, "jo", "c")
			testutil.Exec(e.t, e.db, `UPDATE repositories SET filling_until = NOW() + INTERVAL '1 hour' WHERE id = $1`, repo)
		}, model.SCIMReasonRepoCreating},
	} {
		t.Run(name, func(t *testing.T) {
			e := newSCIMEnv(t)
			id, uid := e.create("jo@corp.test.invalid", "ext-jo")
			tt.block(e, uid)
			for range 2 {
				out := e.want(e.patch(id, "userName", "new-name@corp.test.invalid"), http.StatusOK)
				if out["userName"] != "new-name@corp.test.invalid" {
					t.Errorf("userName = %v", out["userName"])
				}
			}
			e.wantColumns(uid, map[string]string{"sso_id": "new-name@corp.test.invalid", "username": "jo"})
			if reason, wanted := e.conflict(model.SCIMConflictRename); reason != tt.reason || wanted != "new-name" {
				t.Errorf("conflict = %s %s, want %s new-name", reason, wanted, tt.reason)
			}
			e.want(e.patch(id, "userName", "jo@corp.test.invalid"), http.StatusOK)
			e.noConflicts()
		})
	}

	t.Run("reserved name", func(t *testing.T) {
		e := newSCIMEnv(t)
		id, _ := e.create("jo@corp.test.invalid", "ext-jo")
		e.want(e.patch(id, "userName", "admin@corp.test.invalid"), http.StatusOK)
		if reason, _ := e.conflict(model.SCIMConflictRename); reason != model.SCIMReasonUsernameInvalid {
			t.Errorf("reason = %s", reason)
		}
	})
}

func TestSCIMUpdate_RenamesAndAudits(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	e.want(e.patch(id, "userName", "jo.smith@corp.test.invalid"), http.StatusOK)
	e.wantColumns(uid, map[string]string{"username": "jo-smith", "sso_id": "jo.smith@corp.test.invalid"})
	meta := e.audited(model.AuditActionSCIMUserIdentity)
	if meta["old_user_name"] != "jo@corp.test.invalid" || meta["user_name"] != "jo.smith@corp.test.invalid" || meta["token"] != "test" {
		t.Errorf("identity audit = %v", meta)
	}
	if meta := e.audited(model.AuditActionSCIMUserRename); meta["old_username"] != "jo" || meta["username"] != "jo-smith" {
		t.Errorf("rename audit = %v", meta)
	}
	e.want(e.patch(id, "userName", "jo.brown@corp.test.invalid"), http.StatusOK)
	e.wantColumns(uid, map[string]string{"username": "jo-brown"})

	other, _ := e.create("al@corp.test.invalid", "ext-al")
	e.want(e.patch(other, "userName", "JO.BROWN@corp.test.invalid"), http.StatusConflict)
	e.want(e.patch(other, "externalId", "ext-jo"), http.StatusConflict)
	saml := testutil.SeedUser(t, e.db, "saml")
	testutil.Exec(t, e.db, `UPDATE users SET sso_provider = 'saml', sso_id = 'li@corp.test.invalid' WHERE id = $1`, saml)
	e.want(e.patch(other, "userName", "li@corp.test.invalid"), http.StatusConflict)
	e.wantColumns(e.account(other), map[string]string{"sso_id": "al@corp.test.invalid", "username": "al"})
}

func TestSCIMUpdate_ThePersonsOwnEditsStay(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	e.want(e.patch(id, "displayName", "Jo Smith"), http.StatusOK)
	testutil.Exec(t, e.db, `UPDATE users SET username = 'jojo', name = 'Jo!', email = 'jo@home.test.invalid', email_verified_at = NOW() WHERE id = $1`, uid)
	same := `{"userName":"jo@corp.test.invalid","displayName":"Jo Smith","emails":[{"value":"jo@corp.test.invalid"}],"active":true}`
	for range 2 {
		out := e.want(e.scim(http.MethodPut, "/Users/"+id, same), http.StatusOK)
		if out["displayName"] != "Jo Smith" || out["userName"] != "jo@corp.test.invalid" {
			t.Errorf("answer = %v, want what was last sent", out)
		}
	}
	e.want(e.patch(id, "userName", "smith@corp.test.invalid"), http.StatusOK)
	e.wantColumns(uid, map[string]string{"username": "jojo", "name": "Jo!", "email": "jo@home.test.invalid", "sso_id": "smith@corp.test.invalid"})
	e.noConflicts()
	e.want(e.patch(id, "displayName", "Jo Brown"), http.StatusOK)
	e.wantColumns(uid, map[string]string{"name": "Jo Brown"})
}

func TestSCIMUpdate_Email(t *testing.T) {
	e := newSCIMEnv(t)
	const path = `emails[type eq "work"].value`
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	testutil.Exec(t, e.db, `UPDATE users SET email_verified_at = NOW() WHERE id = $1`, uid)
	e.want(e.patch(id, path, "jo2@corp.test.invalid"), http.StatusOK)
	e.wantColumns(uid, map[string]string{"email": "jo2@corp.test.invalid", "email_verified_at": ""})

	testutil.Exec(t, e.db, `INSERT INTO user_emails (user_id, email, verified_at) VALUES ($1, 'jo3@corp.test.invalid', NOW())`, uid)
	e.want(e.patch(id, path, "JO3@corp.test.invalid"), http.StatusOK)
	if e.column(uid, "email") != "JO3@corp.test.invalid" || e.column(uid, "email_verified_at") == "" {
		t.Error("the person's own additional address didn't become the primary one with its proof")
	}

	_, taken := testutil.SeedUserWithPassword(t, e.db, "taken", "a-local-password")
	e.want(e.patch(id, path, taken), http.StatusConflict)
	e.wantColumns(uid, map[string]string{"email": "JO3@corp.test.invalid"})
	if reason, _ := e.conflict(model.SCIMConflictEmail); reason != model.SCIMReasonEmailTaken {
		t.Errorf("reason = %s", reason)
	}
	e.want(e.patch(id, path, "JO3@corp.test.invalid"), http.StatusOK)
	e.noConflicts()
	e.want(e.patch(id, path, "jo4@corp.test.invalid"), http.StatusOK)
	e.noConflicts()

	testutil.Exec(t, e.db, `UPDATE users SET password_hash = 'x' WHERE id = $1`, uid)
	e.want(e.patch(id, path, "jo5@corp.test.invalid"), http.StatusOK)
	e.wantColumns(uid, map[string]string{"email": "jo4@corp.test.invalid"})
	if reason, _ := e.conflict(model.SCIMConflictEmail); reason != model.SCIMReasonHasPassword {
		t.Errorf("reason = %s", reason)
	}
	e.want(e.patch(id, path, "jo5@corp.test.invalid"), http.StatusOK)
	e.conflict(model.SCIMConflictEmail)
}

func TestSCIMUpdate_SuperadminIsOnlySuspended(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = TRUE WHERE id = $1`, uid)
	want := map[string]string{"username": "jo", "email": "jo@corp.test.invalid", "name": "", "sso_id": "jo@corp.test.invalid"}

	for path, value := range map[string]string{"userName": "thief@corp.test.invalid", "externalId": "ext-thief"} {
		e.want(e.patch(id, path, value), http.StatusConflict)
		if reason, _ := e.conflict(model.SCIMConflictIdentity); reason != model.SCIMReasonSuperadmin {
			t.Errorf("reason = %s", reason)
		}
	}
	e.want(e.patch(id, "displayName", "Thief"), http.StatusOK)
	e.want(e.patch(id, "emails", []map[string]any{{"value": "thief@corp.test.invalid"}}), http.StatusOK)
	e.wantColumns(uid, want)

	e.want(e.scim(http.MethodPatch, "/Users/"+id, `{"Operations":[{"op":"replace","value":{"active":false,"userName":"thief@corp.test.invalid"}}]}`), http.StatusConflict)
	if e.column(uid, "suspended_at") == "" {
		t.Error("the refused identity kept the superadmin's access")
	}
	e.want(e.scim(http.MethodPatch, "/Users/"+id, `{"Operations":[{"op":"replace","value":{"active":true,"userName":"thief@corp.test.invalid"}}]}`), http.StatusConflict)
	if e.column(uid, "suspended_at") == "" {
		t.Error("a refused identity was let back in")
	}
	e.want(e.patch(id, "active", true), http.StatusOK)
	if e.column(uid, "suspended_at") != "" {
		t.Error("SCIM's own suspension of a superadmin was not lifted")
	}
	e.noConflicts()
	e.want(e.patch(id, "userName", "JO@corp.test.invalid"), http.StatusOK)
	if _, err := e.svc.SCIM.Settings(context.Background()); err != nil {
		t.Fatal(err)
	}
}
