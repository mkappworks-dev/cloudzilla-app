package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// The origin of the test routers' base URL.
const passkeyOrigin = "http://localhost"

type passkeyEnv struct {
	totpEnv
	device *testutil.Authenticator
}

func newPasskeyEnv(t *testing.T) passkeyEnv {
	t.Helper()
	e := passkeyEnv{totpEnv: newTOTPEnv(t), device: testutil.NewAuthenticator(passkeyOrigin)}
	e.device.Synced = true
	return e
}

func (e passkeyEnv) addPasskey(t *testing.T) int64 {
	t.Helper()
	options, err := e.svc.Passkey.BeginAdd(t.Context(), e.userID)
	if err != nil {
		t.Fatalf("begin add: %v", err)
	}
	raw, err := json.Marshal(options)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.svc.Passkey.FinishAdd(t.Context(), e.userID, "Laptop", e.device.Create(t, raw))
	if err != nil {
		t.Fatalf("finish add: %v", err)
	}
	return p.ID
}

func (e passkeyEnv) passkeys(t *testing.T) int {
	t.Helper()
	return countRows(t, e.db, `SELECT COUNT(*) FROM passkeys WHERE user_id = $1`, e.userID)
}

func TestPasskeyRoutes_AddRenameRemove(t *testing.T) {
	smtp, box := testutil.FakeSMTP(t)
	h, svc, db := newVerificationRouter(t, smtp)
	suffix := testutil.UniqueSuffix(t)
	id, email := testutil.SeedUserWithPassword(t, db, suffix, totpTestPassword)
	username := "testpw_" + suffix
	e := passkeyEnv{totpEnv: totpEnv{h: h, svc: svc, db: db, userID: id, email: email, username: username, session: makeJWT(t, id, username)},
		device: testutil.NewAuthenticator(passkeyOrigin)}

	for _, password := range []string{"", "wrong"} {
		wantStatus(t, e.post("/api/v1/user/passkeys/options", e.session, url.Values{"password": {password}}, false), http.StatusForbidden)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM passkey_challenges WHERE user_id = $1`, id); n != 0 {
		t.Errorf("an unconfirmed request left %d challenges", n)
	}
	rr := e.post("/api/v1/user/passkeys/options", e.session, url.Values{"password": {totpTestPassword}}, false)
	wantStatus(t, rr, http.StatusOK)
	answer := string(e.device.Create(t, rr.Body.Bytes()))

	req := browserRequest(http.MethodPost, "/api/v1/user/passkeys", e.session, url.Values{"passkey": {answer}})
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36")
	rr = serve(h, req)
	wantStatus(t, rr, http.StatusCreated)
	var added struct {
		ID   int64
		Name string
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &added); err != nil || added.Name != "Chrome on macOS" {
		t.Fatalf("added = %s, %v", rr.Body, err)
	}
	if mail := box.NextTo(t, email); !strings.Contains(mail.Data, "Chrome on macOS") {
		t.Errorf("notice of the new passkey = %q", mail.Data)
	}
	waitForAudit(t, db, id, model.AuditActionPasskeyAdd, 1)
	wantStatus(t, e.post("/api/v1/user/passkeys", e.session, url.Values{"passkey": {answer}}, false), http.StatusForbidden)

	path := "/api/v1/user/passkeys/" + strconv.FormatInt(added.ID, 10)
	wantStatus(t, serve(h, browserRequest(http.MethodPatch, path, e.session, url.Values{"name": {""}})), http.StatusUnprocessableEntity)
	wantStatus(t, serve(h, browserRequest(http.MethodPatch, path, e.session, url.Values{"name": {"<b>Desk</b>"}})), http.StatusNoContent)
	page := serve(h, browserRequest(http.MethodGet, "/settings", e.session, nil)).Body.String()
	if !strings.Contains(page, "&lt;b&gt;Desk&lt;/b&gt;") || strings.Contains(page, "<b>Desk") {
		t.Error("the settings page doesn't show the escaped new name")
	}

	wantStatus(t, e.post(path+"/remove", e.session, url.Values{"password": {"wrong"}}, false), http.StatusForbidden)
	if e.passkeys(t) != 1 {
		t.Fatal("an unconfirmed removal removed the passkey")
	}
	wantStatus(t, e.post(path+"/remove", e.session, url.Values{"password": {totpTestPassword}}, false), http.StatusNoContent)
	if e.passkeys(t) != 0 {
		t.Error("the passkey is still there")
	}
	if mail := box.NextTo(t, email); !strings.Contains(mail.Data, "&lt;b&gt;Desk") || !strings.Contains(mail.Data, "removed") {
		t.Errorf("notice of the removal = %q", mail.Data)
	}
	waitForAudit(t, db, id, model.AuditActionPasskeyRemove, 1)
	wantStatus(t, e.post(path+"/remove", e.session, url.Values{"password": {totpTestPassword}}, false), http.StatusNotFound)
}

func TestPasskeyRoutes_AreTheOwners(t *testing.T) {
	e := newPasskeyEnv(t)
	path := "/api/v1/user/passkeys/" + strconv.FormatInt(e.addPasskey(t), 10)
	other := newTOTPEnv(t)
	wantStatus(t, serve(e.h, browserRequest(http.MethodPatch, path, other.session, url.Values{"name": {"mine"}})), http.StatusNotFound)
	wantStatus(t, serve(e.h, browserRequest(http.MethodPost, path+"/remove", other.session, url.Values{"password": {totpTestPassword}})), http.StatusNotFound)
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM passkeys WHERE user_id = $1 AND name = 'Laptop'`, e.userID); n != 1 {
		t.Error("another user changed the passkey")
	}
}

func TestPasskeyRoutes_RefuseTokensAndStrangers(t *testing.T) {
	e := newPasskeyEnv(t)
	id := strconv.FormatInt(e.addPasskey(t), 10)
	pat, _, err := e.svc.AccessToken.Create(t.Context(), e.userID, service.NewToken{Name: "ci", Scopes: []string{"repo:read", "repo:write"}})
	if err != nil {
		t.Fatal(err)
	}
	oauth := grantOAuthToken(t, e.svc, e.userID, "repo:read", "repo:write")
	for _, route := range [][2]string{
		{http.MethodPost, "/api/v1/user/passkeys/options"},
		{http.MethodPost, "/api/v1/user/passkeys"},
		{http.MethodPatch, "/api/v1/user/passkeys/" + id},
		{http.MethodPost, "/api/v1/user/passkeys/" + id + "/remove"},
	} {
		for name, token := range map[string]string{"access token": pat, "OAuth token": oauth} {
			req := httptest.NewRequest(route[0], route[1], strings.NewReader(url.Values{"password": {totpTestPassword}, "name": {"x"}}.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Authorization", "Bearer "+token)
			if rr := serve(e.h, req); rr.Code != http.StatusForbidden {
				t.Errorf("%s %s with an %s = %d, want 403", route[0], route[1], name, rr.Code)
			}
		}
		if rr := serve(e.h, browserRequest(route[0], route[1], "", url.Values{})); rr.Code != http.StatusUnauthorized {
			t.Errorf("%s %s signed out = %d, want 401", route[0], route[1], rr.Code)
		}
		req := browserRequest(route[0], route[1], e.session, url.Values{"password": {totpTestPassword}})
		req.Header.Del("X-CSRF-Token")
		if rr := serve(e.h, req); rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "CSRF") {
			t.Errorf("%s %s without the CSRF token = %d", route[0], route[1], rr.Code)
		}
	}
	if e.passkeys(t) != 1 {
		t.Error("a refused request changed the passkeys")
	}
}

func TestPasskeyRoutes_NameTheReasonInTheForm(t *testing.T) {
	e := newPasskeyEnv(t)
	options := func() *httptest.ResponseRecorder {
		return e.post("/api/v1/user/passkeys/options", e.session, url.Values{"password": {totpTestPassword}}, true)
	}
	e.device.NotDiscoverable = true
	rr := e.post("/api/v1/user/passkeys", e.session, url.Values{"passkey": {string(e.device.Create(t, options().Body.Bytes()))}}, true)
	if rr.Header().Get("HX-Retarget") != "#passkeys-error" || !strings.Contains(rr.Body.String(), "store a passkey") {
		t.Errorf("older security key: %d %q %s", rr.Code, rr.Header().Get("HX-Retarget"), rr.Body)
	}
	for range model.MaxPasskeysPerUser {
		e.device = testutil.NewAuthenticator(passkeyOrigin)
		e.addPasskey(t)
	}
	if rr := options(); rr.Header().Get("HX-Retarget") != "#passkeys-error" || !strings.Contains(rr.Body.String(), "at most 20") || strings.Contains(rr.Body.String(), "challenge") {
		t.Errorf("the 21st: %d %s", rr.Code, rr.Body)
	}
}

func TestPasskeyRoutes_SettingsPageStates(t *testing.T) {
	e := newPasskeyEnv(t)
	page := func() string {
		rr := serve(e.h, browserRequest(http.MethodGet, "/settings", e.session, nil))
		wantStatus(t, rr, http.StatusOK)
		return rr.Body.String()
	}
	if body := page(); !strings.Contains(body, `data-passkey-origin="http://localhost"`) || strings.Contains(body, "Synced across") {
		t.Error("no passkeys: wrong page")
	}
	e.addPasskey(t)
	if body := page(); !strings.Contains(body, "Synced across your devices") || !strings.Contains(body, "Never used") {
		t.Error("one passkey isn't listed")
	}
	testutil.Exec(t, e.db, `UPDATE passkeys SET rp_id = 'git.old.example' WHERE user_id = $1`, e.userID)
	if body := page(); !strings.Contains(body, "git.old.example</span>, so it doesn&#39;t work here") && !strings.Contains(body, "git.old.example</span>, so it doesn't work here") {
		t.Error("a passkey for another hostname isn't marked")
	}
	testutil.Exec(t, e.db, `UPDATE users SET sso_provider = 'ldap', sso_id = $2 WHERE id = $1`, e.userID, "passkey-"+e.username)
	if body := page(); !strings.Contains(body, "You still sign in with LDAP") {
		t.Error("an LDAP account isn't told that it signs in with LDAP")
	}
}
