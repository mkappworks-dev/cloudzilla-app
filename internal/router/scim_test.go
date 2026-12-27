package router_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/router"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const scimAdminPassword = "scim-admin-password"

type scimEnv struct {
	t        *testing.T
	h        http.Handler
	svc      *service.Services
	db       *sql.DB
	adminID  int64
	admin    string
	token    string
	reposDir string
}

func newSCIMEnv(t *testing.T) *scimEnv {
	t.Helper()
	db := testutil.OpenFreshTestDB(t)
	cfg := &config.Config{
		Server:   config.ServerConfig{BaseURL: "http://localhost"},
		Auth:     config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: time.Hour, CookieName: "cz_token"},
		Git:      config.GitConfig{ReposRoot: t.TempDir()},
		CI:       config.DefaultCI(),
		Accounts: config.AccountsConfig{UsernameHold: time.Hour},
		RateLimit: config.RateLimitConfig{Enabled: true, Window: time.Hour,
			SCIM: config.RateBudget{Authenticated: 1000, Anonymous: 50}},
	}
	svc := service.New(store.New(db), cfg)
	h, err := router.New(svc, cfg, fstest.MapFS{})
	if err != nil {
		t.Fatalf("router.New: %v", err)
	}
	e := &scimEnv{t: t, h: h, svc: svc, db: db, reposDir: cfg.Git.ReposRoot}
	e.adminID, _ = testutil.SeedUserWithPassword(t, db, "scimadmin", scimAdminPassword)
	testutil.Exec(t, db, `UPDATE users SET is_superadmin = TRUE WHERE id = $1`, e.adminID)
	if err := db.QueryRow(`SELECT username FROM users WHERE id = $1`, e.adminID).Scan(&e.admin); err != nil {
		t.Fatal(err)
	}
	if err := svc.SSO.SetConfig(context.Background(), "saml", map[string]string{
		model.SAMLKeyEntityID: "cz", model.SAMLKeySSOURL: "https://idp.test.invalid/sso",
		model.SAMLKeyACSURL: "https://cz.test.invalid/acs", model.SAMLKeyCert: "MIIB",
	}, true); err != nil {
		t.Fatal(err)
	}
	if err := svc.SCIM.SetEnabled(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if e.token, _, err = svc.SCIM.CreateToken(context.Background(), e.adminID, "test", nil); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *scimEnv) as(auth, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/scim+json")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	return serve(e.h, req)
}

func (e *scimEnv) scim(method, path, body string) *httptest.ResponseRecorder {
	return e.as("Bearer "+e.token, method, "/api/scim/v2"+path, body)
}

func (e *scimEnv) want(rr *httptest.ResponseRecorder, status int) map[string]any {
	e.t.Helper()
	if rr.Code != status {
		e.t.Fatalf("status = %d, want %d: %s", rr.Code, status, rr.Body)
	}
	out := map[string]any{}
	if rr.Body.Len() > 0 {
		if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
			e.t.Fatalf("body is not JSON: %v: %s", err, rr.Body)
		}
	}
	return out
}

func (e *scimEnv) adminPost(path string, form url.Values) *httptest.ResponseRecorder {
	if form.Get("password") == "" {
		form.Set("password", scimAdminPassword)
	}
	return serve(e.h, browserRequest(http.MethodPost, path, superadminJWT(e.t, e.adminID, e.admin), form))
}

func (e *scimEnv) audited(action string) map[string]any {
	e.t.Helper()
	var raw []byte
	var actor string
	var actorID *int64
	if err := e.db.QueryRow(`SELECT actor_name, actor_id, metadata FROM audit_log WHERE action = $1 ORDER BY id DESC LIMIT 1`, action).Scan(&actor, &actorID, &raw); err != nil {
		e.t.Fatalf("audit entry %s: %v", action, err)
	}
	if strings.HasPrefix(action, "scim.") && (actor != "scim" || actorID != nil) {
		e.t.Errorf("%s: actor = %q (%v), want scim without an ID", action, actor, actorID)
	}
	meta := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &meta); err != nil {
			e.t.Fatal(err)
		}
	}
	return meta
}

func (e *scimEnv) count(query string, args ...any) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestSCIM_OnlyItsOwnTokenOpensIt(t *testing.T) {
	e := newSCIMEnv(t)
	repoID := testutil.SeedRepo(t, e.db, e.adminID, e.admin, "scim")
	pat, _, err := e.svc.AccessToken.Generate(context.Background(), e.adminID, "t", []string{model.ScopeRepoWrite}, nil)
	if err != nil {
		t.Fatal(err)
	}
	workflow, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{RepoID: repoID})
	session := superadminJWT(t, e.adminID, e.admin)

	for name, auth := range map[string]string{
		"nothing": "", "personal token": "Bearer " + pat, "OAuth token": "Bearer " + grantOAuthToken(t, e.svc, e.adminID, model.ScopeRepoRead),
		"Workflow token": "Bearer " + workflow, "session as bearer": "Bearer " + session, "unknown token": "Bearer czs_" + strings.Repeat("0", 64),
		"empty bearer": "Bearer ", "token as basic": "Basic " + e.token,
	} {
		rr := e.as(auth, http.MethodGet, "/api/scim/v2/ServiceProviderConfig", "")
		if rr.Code != http.StatusUnauthorized || rr.Header().Get("Content-Type") != "application/scim+json" {
			t.Errorf("%s = %d %s, want a SCIM 401", name, rr.Code, rr.Header().Get("Content-Type"))
		}
	}
	if rr := serve(e.h, browserRequest(http.MethodGet, "/api/scim/v2/ServiceProviderConfig", session, nil)); rr.Code != http.StatusUnauthorized {
		t.Errorf("session cookie = %d, want 401", rr.Code)
	}
	if rr := e.scim(http.MethodGet, "/ServiceProviderConfig", ""); rr.Code != http.StatusOK {
		t.Errorf("SCIM token = %d, want 200", rr.Code)
	}

	for _, target := range []string{
		"GET /api/v1/user", "GET /api/v1/user/repos", "GET /admin/sso", "POST /api/v1/admin/scim/tokens", "POST /api/runner/claim", "GET /v2/", "GET /settings",
		"POST /api/v1/admin/users", "GET /" + e.admin + "/testrepo_scim/info/refs?service=git-receive-pack",
	} {
		method, path, _ := strings.Cut(target, " ")
		if rr := e.as("Bearer "+e.token, method, path, ""); rr.Code < 300 {
			t.Errorf("SCIM token on %s = %d, want a refusal", target, rr.Code)
		}
	}
}

func TestSCIM_TokenOutlivesItsCreator(t *testing.T) {
	e := newSCIMEnv(t)
	other := testutil.SeedSuperadmin(t, e.db, "other")
	raw, _, err := e.svc.SCIM.CreateToken(context.Background(), other, "other", nil)
	if err != nil {
		t.Fatal(err)
	}
	probe := func(when string) {
		if rr := e.as("Bearer "+raw, http.MethodGet, "/api/scim/v2/Schemas", ""); rr.Code != http.StatusOK {
			t.Errorf("%s = %d, want 200", when, rr.Code)
		}
	}
	testutil.Exec(t, e.db, `UPDATE users SET suspended_at = NOW() WHERE id = $1`, other)
	probe("creator suspended")
	testutil.DeleteUsers(t, e.db, other)
	probe("creator deleted")
}

func TestSCIM_TokenLimitsAndSwitch(t *testing.T) {
	e := newSCIMEnv(t)
	ctx := context.Background()
	soon := time.Now().Add(time.Hour)
	raw, tok, err := e.svc.SCIM.CreateToken(ctx, e.adminID, "second", &soon)
	if err != nil {
		t.Fatal(err)
	}
	if rr := e.adminPost("/api/v1/admin/scim/tokens", url.Values{"name": {"third"}}); rr.Code != http.StatusConflict {
		t.Errorf("third token = %d, want 409", rr.Code)
	}
	testutil.Exec(t, e.db, `UPDATE scim_tokens SET expires_at = NOW() - INTERVAL '1 second' WHERE id = $1`, tok.ID)
	if rr := e.as("Bearer "+raw, http.MethodGet, "/api/scim/v2/Schemas", ""); rr.Code != http.StatusUnauthorized {
		t.Errorf("expired token = %d, want 401", rr.Code)
	}

	if err := e.svc.SCIM.SetEnabled(ctx, false); err != nil {
		t.Fatal(err)
	}
	if rr := e.scim(http.MethodGet, "/Schemas", ""); rr.Code != http.StatusForbidden {
		t.Errorf("SCIM off = %d, want 403", rr.Code)
	}
	if err := e.svc.SSO.SetEnabled(ctx, "saml", false); err != nil {
		t.Fatal(err)
	}
	if rr := e.adminPost("/api/v1/admin/scim/enabled", url.Values{"enabled": {"true"}}); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("SCIM on without SAML = %d, want 422", rr.Code)
	}
}

func TestSCIM_KeepsRunningWhenSAMLIsTurnedOff(t *testing.T) {
	e := newSCIMEnv(t)
	if err := e.svc.SSO.SetEnabled(context.Background(), "saml", false); err != nil {
		t.Fatal(err)
	}
	e.want(e.scim(http.MethodGet, "/ResourceTypes", ""), http.StatusOK)
}

func TestSCIM_TokenAdminIsConfirmedAndAudited(t *testing.T) {
	e := newSCIMEnv(t)
	if rr := e.adminPost("/api/v1/admin/scim/tokens", url.Values{"name": {"Entra"}, "password": {"wrong"}}); rr.Code < 400 {
		t.Errorf("wrong password = %d, want a refusal", rr.Code)
	}
	out := e.want(e.adminPost("/api/v1/admin/scim/tokens", url.Values{"name": {"Entra"}, "expires_days": {"90"}}), http.StatusOK)
	raw, _ := out["token"].(string)
	if !strings.HasPrefix(raw, "czs_") {
		t.Fatalf("token = %q", raw)
	}
	e.audited(model.AuditActionAdminSCIMTokenCreate)
	if n := e.count(`SELECT COUNT(*) FROM scim_tokens WHERE token_hash = $1`, raw); n != 0 {
		t.Error("the raw token is stored")
	}

	var id string
	if err := e.db.QueryRow(`SELECT id::text FROM scim_tokens WHERE name = 'Entra'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if rr := e.adminPost("/api/v1/admin/scim/tokens/"+id+"/delete", url.Values{"password": {"wrong"}}); rr.Code < 400 {
		t.Errorf("wrong password = %d, want a refusal", rr.Code)
	}
	if rr := e.adminPost("/api/v1/admin/scim/tokens/"+id+"/delete", url.Values{}); rr.Code != http.StatusSeeOther {
		t.Errorf("delete = %d, want 303", rr.Code)
	}
	e.audited(model.AuditActionAdminSCIMTokenDelete)
	if rr := e.as("Bearer "+raw, http.MethodGet, "/api/scim/v2/Schemas", ""); rr.Code != http.StatusUnauthorized {
		t.Errorf("deleted token = %d, want 401", rr.Code)
	}
}

func TestSCIM_AddressAndLimits(t *testing.T) {
	e := newSCIMEnv(t)
	if rr := e.as("Bearer "+e.token, http.MethodGet, "/api/v1/scim/v2/Schemas", ""); rr.Code != http.StatusNotFound {
		t.Errorf("/api/v1/scim = %d, want 404", rr.Code)
	}
	rr := e.scim(http.MethodGet, "/ServiceProviderConfig", "")
	if got := rr.Header().Get("X-RateLimit-Resource"); got != "scim" {
		t.Errorf("rate-limit resource = %q, want scim", got)
	}
	if got := rr.Header().Get("X-RateLimit-Limit"); got != "1000" {
		t.Errorf("limit with a token = %q, want its own budget of 1000", got)
	}
	if got := e.as("Bearer czs_bad", http.MethodGet, "/api/scim/v2/Schemas", "").Header().Get("X-RateLimit-Limit"); got != "50" {
		t.Errorf("limit with a bad token = %q, want the address's 50", got)
	}
	e.want(e.scim(http.MethodGet, "/Nothing", ""), http.StatusNotFound)
	e.want(e.scim(http.MethodPost, "/Schemas", "{}"), http.StatusMethodNotAllowed)
	e.want(e.scim(http.MethodGet, "/Schemas/urn:ietf:params:scim:schemas:core:2.0:User", ""), http.StatusOK)
	e.want(e.scim(http.MethodGet, "/ResourceTypes/Group", ""), http.StatusOK)

	if _, err := e.svc.IPAllowlist.Add(context.Background(), "203.0.113.0/24", "office", netip.Addr{}); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/scim/v2/Schemas", nil)
	req.Header.Set("Authorization", "Bearer "+e.token)
	if rr := serve(e.h, fromAddr(req, allowlistOutside)); rr.Code != http.StatusForbidden {
		t.Errorf("outside the IP allowlist = %d, want 403", rr.Code)
	}
}

func TestSCIM_NameIDSettingIsConfirmedAndAudited(t *testing.T) {
	e := newSCIMEnv(t)
	if rr := e.adminPost("/api/v1/admin/scim/settings", url.Values{"nameid_field": {"externalId"}, "password": {"wrong"}}); rr.Code < 400 {
		t.Errorf("wrong password = %d, want a refusal", rr.Code)
	}
	if rr := e.adminPost("/api/v1/admin/scim/settings", url.Values{"nameid_field": {"externalId"}, "superadmins_seen": {model.SCIMIdentitiesSeen(nil)}}); rr.Code != http.StatusSeeOther {
		t.Errorf("save = %d %s, want 303", rr.Code, rr.Body)
	}
	_, uid := e.create("jo@corp.test.invalid", "ext-jo")
	testutil.Exec(t, e.db, `UPDATE users SET is_superadmin = TRUE WHERE id = $1`, uid)
	seen := func() string {
		s, err := e.svc.SCIM.Settings(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return model.SCIMIdentitiesSeen(s.Superadmins)
	}
	stale := seen()
	testutil.Exec(t, e.db, `UPDATE scim_users SET external_id = 'ext-thief' WHERE user_id = $1`, uid)
	if rr := e.adminPost("/api/v1/admin/scim/settings", url.Values{"nameid_field": {"externalId"}, "superadmins_seen": {stale}}); rr.Code != http.StatusConflict {
		t.Errorf("a superadmin's identity that changed since it was shown = %d, want 409", rr.Code)
	}
	if rr := e.adminPost("/api/v1/admin/scim/settings", url.Values{"nameid_field": {"userName"}, "superadmins_seen": {seen()}}); rr.Code != http.StatusSeeOther {
		t.Errorf("save with the superadmin shown = %d %s, want 303", rr.Code, rr.Body)
	}
	e.wantColumns(uid, map[string]string{"sso_id": "jo@corp.test.invalid"})
	testutil.Exec(t, e.db, `DELETE FROM audit_log WHERE metadata->>'nameid_field' = 'userName'`)
	if meta := e.audited(model.AuditActionAdminSCIMSettings); meta["nameid_field"] != "externalId" {
		t.Errorf("audit = %v", meta)
	}
	if rr := e.adminPost("/api/v1/admin/scim/settings", url.Values{"nameid_field": {"email"}}); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown field = %d, want 422", rr.Code)
	}
}
