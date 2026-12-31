package router_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type adminListEnv struct {
	h         http.Handler
	svc       *service.Services
	db        *sql.DB
	adminID   int64
	adminName string
	admin     string
	mode      *http.Cookie
	ownerID   int64
	ownerName string
	owner     string
}

// The owner and the superadmin share a password, so either can confirm.
func newAdminListEnv(t *testing.T) *adminListEnv {
	t.Helper()
	h, svc, db := newVerificationRouter(t, config.SMTPConfig{})
	suffix := testutil.UniqueSuffix(t)
	e := &adminListEnv{h: h, svc: svc, db: db, adminName: "testadmin_" + suffix, ownerName: "testuser_" + suffix + "o"}
	e.adminID = testutil.SeedSuperadmin(t, db, suffix)
	e.ownerID = testutil.SeedUser(t, db, suffix+"o")
	testutil.SetPassword(t, db, e.adminID, adminPassword)
	testutil.SetPassword(t, db, e.ownerID, adminPassword)
	e.admin = superadminJWT(t, e.adminID, e.adminName)
	e.owner = makeJWT(t, e.ownerID, e.ownerName)
	resp := serve(h, browserRequest(http.MethodPost, "/admin/mode", e.admin, url.Values{"password": {adminPassword}})).Result()
	for _, c := range resp.Cookies() {
		if c.Name == adminModeCookieName {
			e.mode = c
		}
	}
	if e.mode == nil {
		t.Fatalf("couldn't enter admin mode: %d", resp.StatusCode)
	}
	return e
}

func (e *adminListEnv) post(session, path string, form url.Values, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := browserRequest(http.MethodPost, path, session, form)
	req.Header.Set("HX-Request", "true")
	return serve(e.h, req, cookies...)
}

func (e *adminListEnv) repo(t *testing.T, name string, private bool) *model.Repository {
	t.Helper()
	repo, err := e.svc.Repo.Create(t.Context(), e.ownerID, e.ownerName, name, "secret plans", private, service.RepoInitOptions{AddREADME: true})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return repo
}

func (e *adminListEnv) org(t *testing.T) *model.Organization {
	t.Helper()
	org, err := e.svc.Org.Create(t.Context(), e.ownerID, "testorg_"+testutil.UniqueSuffix(t), "", "")
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	testutil.DeleteOrgOnCleanup(t, e.db, org.ID)
	return org
}

// AuditService.Record writes in the background.
func (e *adminListEnv) auditMeta(t *testing.T, actorID int64, action string, targetID int64) map[string]any {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		var raw []byte
		err := e.db.QueryRow(`SELECT metadata FROM audit_log WHERE actor_id = $1 AND action = $2 AND target_id = $3`, actorID, action, targetID).Scan(&raw)
		if err == nil {
			var meta map[string]any
			_ = json.Unmarshal(raw, &meta)
			return meta
		}
		if time.Now().After(deadline) {
			t.Errorf("no %s entry by %d for %d: %v", action, actorID, targetID, err)
			return nil
		}
	}
}

func TestRepoLifecycle_IsAudited(t *testing.T) {
	e := newAdminListEnv(t)
	for _, tc := range []struct {
		name, session string
		actorID       int64
		cookies       []*http.Cookie
	}{
		{"owner", e.owner, e.ownerID, nil},
		{"admin", e.admin, e.adminID, []*http.Cookie{e.mode}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := e.repo(t, "life-"+tc.name, true)
			base := "/api/v1/repos/" + e.ownerName + "/" + repo.Name
			for _, step := range []struct {
				route, action string
				form          url.Values
			}{
				{"/archive", model.AuditActionRepoArchive, url.Values{"confirm_name": {repo.Name}}},
				{"/unarchive", model.AuditActionRepoUnarchive, url.Values{}},
				{"/delete", model.AuditActionRepoDelete, url.Values{"confirm_name": {repo.Name}, "password": {adminPassword}}},
				{"/restore", model.AuditActionRepoRestore, url.Values{}},
			} {
				if rr := e.post(tc.session, base+step.route, step.form, tc.cookies...); rr.Header().Get("HX-Redirect") == "" {
					t.Fatalf("%s: got %d %s", step.route, rr.Code, rr.Body)
				}
				if meta := e.auditMeta(t, tc.actorID, step.action, repo.ID); meta["owner"] != e.ownerName {
					t.Errorf("%s metadata = %v, want the owner", step.action, meta)
				}
			}
		})
	}
}

func TestRepoLifecycle_ARefusalIsNotAudited(t *testing.T) {
	e := newAdminListEnv(t)
	repo := e.repo(t, "refused", false)
	base := "/api/v1/repos/" + e.ownerName + "/refused"
	// Outside admin mode a superadmin is a normal user.
	for _, route := range []string{"/archive", "/unarchive", "/delete"} {
		if rr := e.post(e.admin, base+route, url.Values{"confirm_name": {"refused"}, "password": {adminPassword}}); rr.Code != http.StatusForbidden {
			t.Errorf("%s outside admin mode: got %d, want 403", route, rr.Code)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM audit_log WHERE actor_id = $1 AND target_id = $2`, e.adminID, repo.ID); n != 0 {
		t.Errorf("refused actions wrote %d entries", n)
	}
}

func TestTransferOrg_IsAudited(t *testing.T) {
	e := newAdminListEnv(t)
	org := e.org(t)
	rr := e.post(e.owner, "/api/v1/orgs/"+org.Name+"/transfer", url.Values{"new_owner": {e.adminName}, "password": {adminPassword}})
	if rr.Header().Get("HX-Redirect") == "" {
		t.Fatalf("transfer: %d %s", rr.Code, rr.Body)
	}
	if meta := e.auditMeta(t, e.ownerID, model.AuditActionOrgTransfer, org.ID); meta["to"] != e.adminName {
		t.Errorf("metadata = %v, want the new owner", meta)
	}
}
