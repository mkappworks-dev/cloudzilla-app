package router_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	gossh "golang.org/x/crypto/ssh"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestSCIMSuspend_ClosesEveryWayIn(t *testing.T) {
	e := newSCIMEnv(t)
	ctx := context.Background()
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	testutil.SeedRepo(t, e.db, uid, "jo", "s")
	pat, _, err := e.svc.AccessToken.Generate(ctx, uid, "t", []string{model.ScopeRepoRead}, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := gossh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.SSHKey.AddKey(ctx, uid, "t", string(gossh.MarshalAuthorizedKey(key))); err != nil {
		t.Fatal(err)
	}
	session, err := e.svc.User.GenerateTokenForUser(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	ways := map[string]func() bool{
		"session": func() bool {
			return serve(e.h, browserRequest(http.MethodGet, "/settings", session, nil)).Code == http.StatusOK
		},
		"token": func() bool { return e.as("Bearer "+pat, http.MethodGet, "/api/v1/user", "").Code == http.StatusOK },
		"git over HTTP": func() bool {
			req := httptest.NewRequest(http.MethodGet, "/jo/testrepo_s/info/refs?service=git-upload-pack", nil)
			req.SetBasicAuth("jo", pat)
			c := serve(e.h, req).Code
			return c != http.StatusUnauthorized && c != http.StatusForbidden
		},
		"SSH": func() bool {
			_, err := e.svc.SSHKey.AuthenticatePublicKey(ctx, key)
			if err != nil && !errors.Is(err, service.ErrAccountSuspended) {
				t.Errorf("SSH: %v", err)
			}
			return err == nil
		},
	}
	for name, open := range ways {
		if !open() {
			t.Errorf("%s doesn't work before the suspension", name)
		}
	}
	e.want(e.patch(id, "active", "False"), http.StatusOK)
	for name, open := range ways {
		if open() {
			t.Errorf("%s still works after active: false", name)
		}
	}
	e.want(e.patch(id, "active", true), http.StatusOK)
	if ways["session"]() {
		t.Error("the old session works again after the unsuspension")
	}
	e.audited(model.AuditActionSCIMUserSuspend)
	e.audited(model.AuditActionSCIMUserUnsuspend)
}

func TestSCIMSuspend_AnAdminsSuspensionStays(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	admin := func(action string) {
		t.Helper()
		if rr := e.adminPost("/api/v1/admin/users/jo/"+action, url.Values{}); rr.Code >= 400 {
			t.Fatalf("%s = %d %s", action, rr.Code, rr.Body)
		}
	}
	suspended := func(want bool, when string) {
		t.Helper()
		if got := e.column(uid, "suspended_at") != ""; got != want {
			t.Errorf("%s: suspended = %v, want %v", when, got, want)
		}
	}
	admin("suspend")
	if out := e.want(e.patch(id, "active", true), http.StatusOK); out["active"] != true {
		t.Errorf("active = %v, want what was sent", out["active"])
	}
	suspended(true, "active: true after an admin's suspension")
	e.want(e.patch(id, "active", false), http.StatusOK)
	e.want(e.patch(id, "active", true), http.StatusOK)
	suspended(true, "SCIM's suspension on top of the admin's")

	admin("unsuspend")
	e.want(e.patch(id, "active", false), http.StatusOK)
	admin("suspend")
	e.want(e.patch(id, "active", true), http.StatusOK)
	suspended(true, "an admin's suspension on top of SCIM's")

	admin("unsuspend")
	e.want(e.patch(id, "active", false), http.StatusOK)
	admin("unsuspend")
	suspended(false, "an admin's unsuspension")
	e.want(e.patch(id, "active", false), http.StatusOK)
	suspended(true, "active: false once more")
}

func TestSCIMSuspend_StandsWhenTheRestIsRefused(t *testing.T) {
	testutil.Parallel(t)
	for name, body := range map[string]string{
		"taken userName":   `{"Operations":[{"op":"replace","path":"userName","value":"al@corp.test.invalid"},{"op":"replace","path":"active","value":false}]}`,
		"unusable email":   `{"Operations":[{"op":"replace","path":"emails","value":7},{"op":"replace","path":"active","value":"False"}]}`,
		"unknown op":       `{"Operations":[{"op":"move"},{"op":"replace","value":{"active":false}}]}`,
		"empty userName":   `{"Operations":[{"op":"replace","value":{"active":false,"userName":""}}]}`,
		"bad second field": `{"Operations":[{"op":"replace","value":{"Active":false,"displayName":{"a":1}}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := newSCIMEnv(t)
			e.create("al@corp.test.invalid", "ext-al")
			id, uid := e.create("jo@corp.test.invalid", "ext-jo")
			if rr := e.scim(http.MethodPatch, "/Users/"+id, body); rr.Code != http.StatusBadRequest && rr.Code != http.StatusConflict {
				t.Errorf("status = %d, want a refusal", rr.Code)
			}
			if e.column(uid, "suspended_at") == "" {
				t.Error("the account is still open")
			}
		})
	}
}

func TestSCIMSuspend_LastSuperadminIsKept(t *testing.T) {
	e := newSCIMEnv(t)
	ids := make([]string, 2)
	uids := make([]int64, 2)
	for i, n := range []string{"a1@corp.test.invalid", "a2@corp.test.invalid"} {
		ids[i], uids[i] = e.create(n, n)
	}
	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = (id IN ($1, $2))`, uids[0], uids[1])

	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range ids {
		wg.Go(func() { codes[i] = e.patch(ids[i], "active", false).Code })
	}
	wg.Wait()
	if codes[0]+codes[1] != http.StatusOK+http.StatusConflict {
		t.Errorf("codes = %v, want one 200 and one 409", codes)
	}
	if n := e.count(`SELECT COUNT(*) FROM users WHERE is_superadmin AND suspended_at IS NULL`); n != 1 {
		t.Errorf("%d active superadmins, want 1", n)
	}
	e.audited(model.AuditActionSCIMUserSuspendRefused)
	for i, id := range ids {
		if codes[i] == http.StatusConflict {
			if out := e.want(e.scim(http.MethodGet, "/Users/"+id, ""), http.StatusOK); out["active"] != true {
				t.Error("the refused account reads active: false, so the identity provider won't try again")
			}
			e.want(e.scim(http.MethodDelete, "/Users/"+id, ""), http.StatusConflict)
		}
	}
}

func TestSCIMSuspend_NamesTheOrganizationsLeftWithoutAnOwner(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	testutil.Exec(t, e.db, `WITH o AS (INSERT INTO organizations (name) VALUES ('acme') RETURNING id)
		INSERT INTO org_members (org_id, user_id, role) SELECT id, $1, 'owner' FROM o`, uid)
	e.want(e.patch(id, "active", false), http.StatusOK)
	orgs, _ := e.audited(model.AuditActionSCIMUserSuspend)["sole_owner_of"].([]any)
	if len(orgs) != 1 || orgs[0] != "acme" {
		t.Errorf("audited organizations = %v, want acme", orgs)
	}
}

func TestSCIMSuspend_AdoptedInactive(t *testing.T) {
	e := newSCIMEnv(t)
	local := testutil.SeedUser(t, e.db, "saml")
	testutil.Exec(t, e.db, `UPDATE users SET sso_provider = 'saml', sso_id = 'jo@corp.test.invalid' WHERE id = $1`, local)
	out := e.want(e.scim(http.MethodPost, "/Users", `{"userName":"jo@corp.test.invalid","active":false}`), http.StatusCreated)
	if out["active"] != false || e.column(local, "suspended_by_scim") != "true" || e.column(local, "session_version") == "0" {
		t.Errorf("answer = %v; want the adopted account suspended and its sessions ended", out)
	}
}

func TestSCIMDelete_UnlinksAndKeepsTheAccount(t *testing.T) {
	e := newSCIMEnv(t)
	id, uid := e.create("jo@corp.test.invalid", "ext-jo")
	repo := testutil.SeedRepo(t, e.db, uid, "jo", "kept")
	if rr := e.scim(http.MethodDelete, "/Users/"+id, ""); rr.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rr.Code, rr.Body)
	}
	e.want(e.scim(http.MethodDelete, "/Users/"+id, ""), http.StatusNotFound)
	e.want(e.scim(http.MethodGet, "/Users/"+id, ""), http.StatusNotFound)
	e.wantColumns(uid, map[string]string{"username": "jo", "sso_provider": "", "sso_id": ""})
	if e.column(uid, "suspended_at") == "" || e.column(uid, "password_hash") == "" {
		t.Error("the account isn't suspended, or can't be given a reset link")
	}
	if n := e.count(`SELECT COUNT(*) FROM repositories WHERE id = $1 AND owner_id = $2`, repo, uid); n != 1 {
		t.Error("the repository is gone")
	}
	e.audited(model.AuditActionSCIMUserDelete)

	e.want(e.scim(http.MethodPost, "/Users", scimUserJSON("jo@corp.test.invalid", "ext-new-person", "")), http.StatusConflict)
	e.wantColumns(uid, map[string]string{"sso_id": ""})
	if reason, _ := e.conflict(model.SCIMConflictCreate); reason != model.SCIMReasonEmailTaken {
		t.Errorf("reason = %s", reason)
	}
}
