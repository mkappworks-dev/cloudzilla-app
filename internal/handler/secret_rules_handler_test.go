package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretscan"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func browserRequest(h http.Handler, method, path, token string, form url.Values, htmx bool) *httptest.ResponseRecorder {
	body := url.Values{"csrf_token": {"csrf-test-token"}}
	for k, v := range form {
		body[k] = v
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "csrf-test-token"})
	if token != "" {
		req.AddCookie(&http.Cookie{Name: testCookieName, Value: token})
	}
	if htmx {
		req.Header.Set("HX-Request", "true")
		req.Header.Set("X-CSRF-Token", "csrf-test-token")
	}
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func (e *pushEnv) postSettings(path, token string, form url.Values) *httptest.ResponseRecorder {
	return browserRequest(e.h, http.MethodPost, e.r.path+"/settings/secret-scanning/"+path, token, form, false)
}

func (e *pushEnv) awsSetting(t *testing.T) secretscan.Setting {
	t.Helper()
	s, err := e.svcs.SecretRule.Settings(context.Background(), e.r.id)
	if err != nil {
		t.Fatal(err)
	}
	r, _ := s.Rule("aws_access_key_id")
	return r.Setting
}

func TestSecretRules_WhoMayChangeThem(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	testutil.Exec(t, db, `UPDATE repositories SET private = TRUE WHERE id = $1`, e.r.id)
	member := func(role model.Role) signedInUser {
		u := seedSignedInUser(t, db)
		grantRepoRole(t, db, e.r.id, u.id, role)
		return u
	}
	writer, reader, stranger := member(model.RoleWriter), member(model.RoleReader), seedSignedInUser(t, db)
	off := url.Values{"mode_aws_access_key_id": {"off"}}
	for _, tt := range []struct {
		name, token string
		write, page int
	}{
		{"writer", writer.token, http.StatusForbidden, http.StatusOK},
		{"reader", reader.token, http.StatusForbidden, http.StatusNotFound},
		{"stranger", stranger.token, http.StatusNotFound, http.StatusNotFound},
		{"anonymous", "", http.StatusSeeOther, http.StatusNotFound},
	} {
		for _, path := range []string{"modes", "paths"} {
			if rr := e.postSettings(path, tt.token, off); rr.Code != tt.write {
				t.Errorf("%s: POST %s = %d, want %d", tt.name, path, rr.Code, tt.write)
			}
		}
		if rr := browserRequest(e.h, http.MethodGet, e.r.path+"/security/rules", tt.token, nil, false); rr.Code != tt.page {
			t.Errorf("%s: rules page = %d, want %d", tt.name, rr.Code, tt.page)
		}
	}

	req := httptest.NewRequest(http.MethodPost, e.r.path+"/settings/secret-scanning/modes", strings.NewReader(off.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+e.r.owner.token)
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Errorf("the owner's bearer token: %d, want 403", rr.Code)
	}
	if got := e.awsSetting(t).Mode; got != secretscan.Block {
		t.Errorf("a refused request changed the mode to %s", got)
	}

	if rr := e.postSettings("modes", e.r.owner.token, off); rr.Code != http.StatusSeeOther {
		t.Fatalf("owner: %d %s", rr.Code, rr.Body)
	}
	if got := e.awsSetting(t).Mode; got != secretscan.Off {
		t.Errorf("mode = %s, want off", got)
	}
	awaitAudit(t, db, model.AuditActionSecretScanMode, e.r.id)
}

func TestSecretRules_RequiredByTheInstance(t *testing.T) {
	e := newPushEnv(t, testutil.OpenFreshTestDB(t), nil)
	owner := e.r.owner.token
	setSecretMode(t, e.svcs, service.InstanceSecretRules, secretscan.Alert, true)

	body := browserRequest(e.h, http.MethodGet, e.r.path+"/settings", owner, nil, false).Body.String()
	_, sel, _ := strings.Cut(body, `name="mode_aws_access_key_id"`)
	sel, _, _ = strings.Cut(sel, "</select>")
	if !strings.Contains(body, "Required by the instance admin") || !strings.Contains(sel, `value="block"`) || strings.Contains(sel, `value="off"`) {
		t.Errorf("options = %s", sel)
	}
	for value, want := range map[string]int{"off": http.StatusUnprocessableEntity, "require_alert": http.StatusUnprocessableEntity, "nope": http.StatusBadRequest, "block": http.StatusSeeOther} {
		if rr := e.postSettings("modes", owner, url.Values{"mode_aws_access_key_id": {value}}); rr.Code != want {
			t.Errorf("%s: %d, want %d", value, rr.Code, want)
		}
	}
	setSecretMode(t, e.svcs, service.InstanceSecretRules, secretscan.Block, true)
	body = browserRequest(e.h, http.MethodGet, e.r.path+"/settings", owner, nil, false).Body.String()
	if strings.Contains(body, `name="mode_aws_access_key_id"`) {
		t.Error("a rule with one mode left is still a dropdown")
	}
}

func TestSecretRules_PathsForm(t *testing.T) {
	e := newPushEnv(t, testutil.OpenTestDB(t), nil)
	owner := e.r.owner.token
	bad := url.Values{"alert": {"docs/**\r\n/etc"}}
	if rr := e.postSettings("paths", owner, bad); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad glob: %d, want 422", rr.Code)
	}
	rr := browserRequest(e.h, http.MethodPost, e.r.path+"/settings/secret-scanning/paths", owner, bad, true)
	if rr.Header().Get("HX-Retarget") != "#secret-paths-error" || !strings.Contains(rr.Body.String(), "/etc never matches") {
		t.Errorf("htmx bad glob: retarget %q, body %q", rr.Header().Get("HX-Retarget"), rr.Body)
	}
	if rr := e.postSettings("paths", owner, url.Values{"alert": {"docs/**\r\n"}, "off": {"vendor/**"}}); rr.Code != http.StatusSeeOther {
		t.Fatalf("good globs: %d %s", rr.Code, rr.Body)
	}
	s, err := e.svcs.SecretRule.Settings(context.Background(), e.r.id)
	if err != nil || len(s.OwnPaths) != 2 || s.OwnPaths[0].Glob != "docs/**" || s.UsesInstancePaths {
		t.Errorf("settings = %+v, err = %v", s, err)
	}
}

func TestAdminSecretScanning(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	e := newPushEnv(t, db, nil)
	suffix := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, suffix)
	admin := makeSuperadminJWT(t, adminID, "testadmin_"+suffix)
	const page = "/admin/secret-scanning"
	require := url.Values{"mode_aws_access_key_id": {"require_block"}}
	post := func(path, token string, form url.Values) int {
		return browserRequest(e.h, http.MethodPost, page+path, token, form, false).Code
	}

	for _, path := range []string{"/modes", "/paths"} {
		if got := post(path, e.r.owner.token, require); got != http.StatusForbidden {
			t.Errorf("POST %s as a repository owner = %d, want 403", path, got)
		}
	}
	if rr := browserRequest(e.h, http.MethodGet, page, e.r.owner.token, nil, false); rr.Code != http.StatusForbidden {
		t.Errorf("page as a repository owner = %d, want 403", rr.Code)
	}

	setSecretMode(t, e.svcs, e.r.id, secretscan.Off, false)
	if got := post("/modes", admin, url.Values{"mode_aws_access_key_id": {"require_off"}}); got != http.StatusUnprocessableEntity {
		t.Errorf("a required off = %d, want 422", got)
	}
	if got := post("/modes", admin, require); got != http.StatusSeeOther {
		t.Fatalf("require block = %d", got)
	}
	if got := e.awsSetting(t); got.Mode != secretscan.Block || got.Floor != secretscan.Block {
		t.Errorf("the repository's setting = %+v, want a required block", got)
	}
	rr := browserRequest(e.h, http.MethodGet, page, admin, nil, false)
	assertContains(t, rr.Body.String(), `value="require_block" selected`)
	assertContains(t, rr.Body.String(), "of 1 repository checked")

	if got := post("/paths", admin, url.Values{"off": {"vendor/**"}}); got != http.StatusSeeOther {
		t.Fatalf("paths = %d", got)
	}
	s, err := e.svcs.SecretRule.Settings(context.Background(), e.r.id)
	if err != nil || len(s.InstancePaths) != 1 || s.InstancePaths[0].Glob != "vendor/**" {
		t.Errorf("the repository's instance paths = %+v, err = %v", s.InstancePaths, err)
	}
}

func TestScanSecretsAgain(t *testing.T) {
	db := testutil.OpenTestDB(t)
	e := newPushEnv(t, db, nil)
	member := func(role model.Role) signedInUser {
		u := seedSignedInUser(t, db)
		grantRepoRole(t, db, e.r.id, u.id, role)
		return u
	}
	scan := func(token string) int {
		return browserRequest(e.h, http.MethodPost, e.r.path+"/security/scan", token, nil, false).Code
	}
	state := func() string {
		s, err := e.svcs.SecretScan.HistoryScan(context.Background(), e.r.id)
		if err != nil {
			t.Fatal(err)
		}
		return s.State
	}
	testutil.Exec(t, db, `UPDATE repo_secret_scans SET state = 'done' WHERE repo_id = $1`, e.r.id)
	for name, token := range map[string]string{"writer": member(model.RoleWriter).token, "reader": member(model.RoleReader).token, "stranger": seedSignedInUser(t, db).token} {
		if code := scan(token); code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, code)
		}
	}
	req := httptest.NewRequest(http.MethodPost, e.r.path+"/security/scan", nil)
	req.Header.Set("Authorization", "Bearer "+e.r.owner.token)
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden || state() != "done" {
		t.Errorf("a bearer token: %d, state %q", rr.Code, state())
	}

	if code := scan(member(model.RoleAdmin).token); code != http.StatusSeeOther || state() != "pending" {
		t.Errorf("admin: %d, state %q", code, state())
	}
	awaitAudit(t, db, model.AuditActionSecretScanAgain, e.r.id)
	if code := scan(e.r.owner.token); code != http.StatusSeeOther {
		t.Errorf("second press: %d", code)
	}
	var entries int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_id = $2`, model.AuditActionSecretScanAgain, e.r.id).Scan(&entries); err != nil || entries != 1 {
		t.Errorf("%d audit entries, err = %v", entries, err)
	}
}
