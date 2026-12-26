package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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
		{http.MethodPost, "/api/v1/user/passkeys/confirm-options"},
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

type passkeyAttempt struct {
	options []byte
	nonce   *http.Cookie
}

func (e passkeyEnv) beginSignIn(t *testing.T) passkeyAttempt {
	t.Helper()
	rr := e.post("/api/v1/auth/passkey/options", "", url.Values{}, false)
	wantStatus(t, rr, http.StatusOK)
	for _, c := range rr.Result().Cookies() {
		if c.Name == "cz_passkey" {
			if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/auth/passkey" {
				t.Errorf("nonce cookie = %s", c)
			}
			return passkeyAttempt{options: rr.Body.Bytes(), nonce: c}
		}
	}
	t.Fatal("no nonce cookie")
	return passkeyAttempt{}
}

func (e passkeyEnv) finishSignIn(answer, next string, nonce *http.Cookie) *httptest.ResponseRecorder {
	req := browserRequest(http.MethodPost, "/auth/passkey", "", url.Values{"passkey": {answer}, "next": {next}})
	if nonce != nil {
		req.AddCookie(nonce)
	}
	return serve(e.h, req)
}

func (e passkeyEnv) signIn(t *testing.T, next string) *httptest.ResponseRecorder {
	t.Helper()
	a := e.beginSignIn(t)
	return e.finishSignIn(string(e.device.Get(t, a.options)), next, a.nonce)
}

func wantSession(t *testing.T, rr *httptest.ResponseRecorder, location string) {
	t.Helper()
	if _, ok := cookieValue(rr, "cz_token"); !ok || rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != location {
		t.Errorf("not signed in to %s: %d %q; body: %.300s", location, rr.Code, rr.Header().Get("Location"), rr.Body)
	}
}

func wantRefusedSignIn(t *testing.T, rr *httptest.ResponseRecorder, message string) {
	t.Helper()
	wantStatus(t, rr, http.StatusOK)
	bodyHas(t, rr, message)
	if _, ok := cookieValue(rr, "cz_token"); ok {
		t.Error("a refused sign-in got a session")
	}
}

const passkeyRefused = "That passkey didn&#39;t work here"

func TestPasskeySignIn_SkipsTheCodeAndIsAudited(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	e.addPasskey(t)
	wantSession(t, e.signIn(t, "/settings?a=1#x"), "/settings?a=1#x")
	waitForAudit(t, e.db, e.userID, model.AuditActionLogin, 1)
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM audit_log WHERE actor_id = $1 AND action = 'login' AND metadata->>'method' = 'passkey'`, e.userID); n != 1 {
		t.Errorf("%d login entries name the passkey", n)
	}
	for _, next := range []string{"", "https://evil.example", "//evil.example", `/\evil.example`} {
		wantSession(t, e.signIn(t, next), "/")
	}
}

func TestPasskeySignIn_WorksDuringALockout(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	e.addPasskey(t)
	e.lockOut(t)
	wantSession(t, e.signIn(t, ""), "/")
}

func TestPasskeySignIn_SuspendedIsToldOnlyAfterThePasskeyVerified(t *testing.T) {
	e := newPasskeyEnv(t)
	e.addPasskey(t)
	testutil.Exec(t, e.db, `UPDATE users SET suspended_at = NOW() WHERE id = $1`, e.userID)
	wantRefusedSignIn(t, e.signIn(t, ""), "This account is suspended")
	e.device.SignWithAnotherKey = true
	rr := e.signIn(t, "")
	wantRefusedSignIn(t, rr, passkeyRefused)
	if strings.Contains(rr.Body.String(), "suspended") {
		t.Error("an unverified passkey learnt that the account is suspended")
	}
}

func TestPasskeySignIn_AllowLogin(t *testing.T) {
	e := newPasskeyEnv(t)
	e.addPasskey(t)
	if err := e.svc.SiteSetting.Set(t.Context(), "allow_login", "false"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testutil.Exec(t, e.db, `DELETE FROM site_settings WHERE key = 'allow_login'`) })
	testutil.Exec(t, e.db, `UPDATE users SET is_invited = FALSE WHERE id = $1`, e.userID)
	wantRefusedSignIn(t, e.signIn(t, ""), "Login is currently disabled")
	for _, column := range []string{"is_invited", "is_superadmin"} {
		testutil.Exec(t, e.db, `UPDATE users SET is_invited = FALSE, is_superadmin = FALSE WHERE id = $1`, e.userID)
		testutil.Exec(t, e.db, `UPDATE users SET `+column+` = TRUE WHERE id = $1`, e.userID)
		wantSession(t, e.signIn(t, ""), "/")
	}
}

func TestPasskeySignIn_DirectoryAccountsUseTheirProvider(t *testing.T) {
	e := newPasskeyEnv(t)
	e.addPasskey(t)
	for _, provider := range []string{"ldap", "saml"} {
		testutil.Exec(t, e.db, `UPDATE users SET sso_provider = $2, sso_id = $3 WHERE id = $1`, e.userID, provider, "passkey-"+e.username)
		wantRefusedSignIn(t, e.signIn(t, ""), "This account signs in with "+strings.ToUpper(provider)+".")
	}
	testutil.Exec(t, e.db, `UPDATE users SET sso_provider = NULL, sso_id = NULL, oauth_provider = 'google', oauth_id = $2 WHERE id = $1`, e.userID, "passkey-"+e.username)
	wantSession(t, e.signIn(t, ""), "/")
}

func TestPasskeySignIn_AnswersOnlyTheBrowserThatAsked(t *testing.T) {
	e := newPasskeyEnv(t)
	e.addPasskey(t)
	mine, other := e.beginSignIn(t), e.beginSignIn(t)
	answer := string(e.device.Get(t, mine.options))
	wantRefusedSignIn(t, e.finishSignIn(answer, "/settings", other.nonce), passkeyRefused)
	wantRefusedSignIn(t, e.finishSignIn(answer, "", mine.nonce), passkeyRefused)

	fresh := e.beginSignIn(t)
	wantRefusedSignIn(t, e.finishSignIn(string(e.device.Get(t, fresh.options)), "", nil), passkeyRefused)
	wantRefusedSignIn(t, e.finishSignIn("", "", nil), passkeyRefused)

	again := e.beginSignIn(t)
	answer = string(e.device.Get(t, again.options))
	wantSession(t, e.finishSignIn(answer, "", again.nonce), "/")
	wantRefusedSignIn(t, e.finishSignIn(answer, "", again.nonce), passkeyRefused)
}

func TestPasskeySignIn_AfterTheHostnameChangedAndBack(t *testing.T) {
	e := newPasskeyEnv(t)
	id := e.addPasskey(t)
	testutil.Exec(t, e.db, `UPDATE passkeys SET rp_id = 'git.old.example' WHERE id = $1`, id)
	wantRefusedSignIn(t, e.signIn(t, ""), passkeyRefused)
	testutil.Exec(t, e.db, `UPDATE passkeys SET rp_id = 'localhost' WHERE id = $1`, id)
	wantSession(t, e.signIn(t, ""), "/")
}

func TestPasskeySignIn_ButtonKeepsNextAndTheRouteIsLimited(t *testing.T) {
	e := newPasskeyEnv(t)
	rr := serve(e.h, browserRequest(http.MethodGet, "/login?next=/settings", "", nil))
	for _, want := range []string{`action="/auth/passkey"`, `data-passkey-use="/api/v1/auth/passkey/options"`, `href="http://localhost/login?next=%2Fsettings"`} {
		bodyHas(t, rr, want)
	}
	bodyHas(t, e.finishSignIn("", "/settings", nil), `action="/auth/passkey"`)
	req := browserRequest(http.MethodPost, "/api/v1/auth/passkey/options", "", url.Values{})
	req.Header.Del("X-CSRF-Token")
	wantStatus(t, serve(e.h, req), http.StatusForbidden)
	last := 0
	for range 61 {
		last = e.post("/api/v1/auth/passkey/options", "", url.Values{}, false).Code
	}
	if last != http.StatusTooManyRequests {
		t.Errorf("the 61st request = %d, want 429", last)
	}
	if rr := e.finishSignIn("", "", nil); rr.Code != http.StatusTooManyRequests {
		t.Errorf("signing in has a budget of its own: %d", rr.Code)
	}
}

func (e passkeyEnv) secondFactorAnswer(t *testing.T, pending *http.Cookie) string {
	t.Helper()
	req := browserRequest(http.MethodPost, "/api/v1/auth/passkey/2fa-options", "", url.Values{})
	req.AddCookie(pending)
	rr := serve(e.h, req)
	wantStatus(t, rr, http.StatusOK)
	return string(e.device.Get(t, rr.Body.Bytes()))
}

func (e passkeyEnv) lockOut(t *testing.T) {
	t.Helper()
	for range 6 {
		_ = e.svc.Reauth.CheckSecondFactor(t.Context(), e.userID, "000000", "")
	}
	if err := e.svc.Reauth.CheckSecondFactor(t.Context(), e.userID, "000000", ""); !errors.Is(err, service.ErrReauthThrottled) {
		t.Fatalf("not locked: %v", err)
	}
}

func TestPasskeySecondFactor_AnswersInPlaceOfACode(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	page := func() *httptest.ResponseRecorder {
		req := browserRequest(http.MethodGet, "/auth/2fa", "", nil)
		req.AddCookie(e.pending(t))
		return serve(e.h, req)
	}
	if strings.Contains(page().Body.String(), "data-passkey-use") {
		t.Error("an account without a passkey is offered one")
	}
	e.addPasskey(t)
	bodyHas(t, page(), `data-passkey-use="/api/v1/auth/passkey/2fa-options"`)

	// A directory account signs in with its provider first and may answer the prompt with a passkey.
	testutil.Exec(t, e.db, `UPDATE users SET sso_provider = 'ldap', sso_id = $2 WHERE id = $1`, e.userID, "passkey-"+e.username)
	e.lockOut(t)
	pending := e.pending(t)
	rr := e.verify(url.Values{"code": {"000000"}}, pending)
	bodyHas(t, rr, "or use a passkey now")
	answer := e.secondFactorAnswer(t, pending)
	wantSession(t, e.verify(url.Values{"passkey": {answer}, "next": {"/settings"}}, pending), "/settings")
	waitForAudit(t, e.db, e.userID, model.AuditActionLogin, 1)
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM audit_log WHERE actor_id = $1 AND action = 'login' AND metadata->>'second_factor' = 'passkey'`, e.userID); n != 1 {
		t.Errorf("%d login entries name the passkey", n)
	}
	rr = e.verify(url.Values{"passkey": {answer}}, pending)
	bodyHas(t, rr, "wasn&#39;t accepted")
	if _, ok := cookieValue(rr, "cz_token"); ok {
		t.Error("an answer worked twice")
	}
}

func TestPasskeySecondFactor_RefusesOtherAccountsAndStrangers(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	e.addPasskey(t)
	other := passkeyEnv{totpEnv: newTOTPEnv(t), device: testutil.NewAuthenticator(passkeyOrigin)}
	testutil.EnableTOTP(t, other.db, other.userID)
	other.addPasskey(t)

	other.device.IgnoreAllowedOnes = true
	wantRefusedCheck := func(rr *httptest.ResponseRecorder) {
		t.Helper()
		bodyHas(t, rr, "wasn&#39;t accepted")
		if _, ok := cookieValue(rr, "cz_token"); ok {
			t.Error("a refused check got a session")
		}
	}
	mine := passkeyEnv{totpEnv: e.totpEnv, device: other.device}
	wantRefusedCheck(e.verify(url.Values{"passkey": {mine.secondFactorAnswer(t, e.pending(t))}}, e.pending(t)))
	theirs := other.secondFactorAnswer(t, other.pending(t))
	wantRefusedCheck(e.verify(url.Values{"passkey": {theirs}}, e.pending(t)))
	signIn := e.beginSignIn(t)
	wantRefusedCheck(e.verify(url.Values{"passkey": {string(e.device.Get(t, signIn.options))}}, e.pending(t)))

	wantStatus(t, e.post("/api/v1/auth/passkey/2fa-options", e.session, url.Values{}, false), http.StatusUnauthorized)
}

func TestPasskeySecondFactor_CompletesAPendingGoogleLink(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	e.addPasskey(t)
	testutil.Exec(t, e.db, `UPDATE users SET email_verified_at = NOW() WHERE id = $1`, e.userID)
	token, err := e.svc.TOTP.GeneratePendingToken(e.userID, testJWTSecret, &service.OAuthLink{UserID: e.userID, Email: e.email, Provider: "google", ID: "g_" + e.username})
	if err != nil {
		t.Fatal(err)
	}
	pending := &http.Cookie{Name: "cz_totp_pending", Value: token}
	wantSession(t, e.verify(url.Values{"passkey": {e.secondFactorAnswer(t, pending)}}, pending), "/")
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM users WHERE id = $1 AND oauth_provider = 'google'`, e.userID); n != 1 {
		t.Error("the Google account wasn't linked")
	}
}

func TestPasskeyReset_StandsInForTheCode(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	e.addPasskey(t)
	other := passkeyEnv{totpEnv: newTOTPEnv(t), device: testutil.NewAuthenticator(passkeyOrigin)}
	other.addPasskey(t)
	other.device.IgnoreAllowedOnes = true
	link, err := e.svc.PasswordReset.IssueLink(t.Context(), e.userID, model.PasswordResetByAdmin)
	if err != nil {
		t.Fatal(err)
	}
	token := link[strings.LastIndex(link, "/")+1:]
	answer := func(device *testutil.Authenticator) string {
		rr := e.post("/api/v1/auth/passkey/reset-options", "", url.Values{"token": {token}}, false)
		wantStatus(t, rr, http.StatusOK)
		return string(device.Get(t, rr.Body.Bytes()))
	}
	reset := func(confirm, passkey string) *httptest.ResponseRecorder {
		return e.post(resetPath(token), "", url.Values{"password": {"another-password"}, "confirm": {confirm}, "code": {""}, "passkey": {passkey}}, false)
	}
	bodyHas(t, serve(e.h, browserRequest(http.MethodGet, resetPath(token), "", nil)), `data-passkey-use="/api/v1/auth/passkey/reset-options"`)
	e.lockOut(t)

	bodyHas(t, reset("different", answer(e.device)), "The passwords don&#39;t match")
	bodyHas(t, reset("another-password", answer(other.device)), "wasn&#39;t accepted")
	pending := e.pending(t)
	bodyHas(t, reset("another-password", e.secondFactorAnswer(t, pending)), "wasn&#39;t accepted")

	good := answer(e.device)
	if rr := reset("another-password", good); rr.Header().Get("Location") != "/login?reset=done" {
		t.Fatalf("reset with a passkey: %d %.300s", rr.Code, rr.Body)
	}
	wantStatus(t, reset("another-password", good), http.StatusBadRequest)
	wantStatus(t, e.post("/api/v1/auth/passkey/reset-options", "", url.Values{"token": {token}}, false), http.StatusForbidden)
	if e.passkeys(t) != 1 {
		t.Error("the reset removed the passkey")
	}
}

func (e passkeyEnv) confirmAnswer(t *testing.T) string {
	t.Helper()
	rr := e.post("/api/v1/user/passkeys/confirm-options", e.session, url.Values{}, false)
	wantStatus(t, rr, http.StatusOK)
	return string(e.device.Get(t, rr.Body.Bytes()))
}

func (e passkeyEnv) confirm(answer string) error {
	_, err := e.svc.Reauth.Confirm(context.Background(), e.userID, service.Confirmation{Passkey: answer})
	return err
}

func (e passkeyEnv) attempts(t *testing.T) int {
	t.Helper()
	return countRows(t, e.db, `SELECT COALESCE(reauth_failures, 0) FROM users WHERE id = $1`, e.userID)
}

func TestPasskeyConfirm_StandsAloneAndIgnoresTheLockout(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	e.addPasskey(t)
	good := e.confirmAnswer(t)
	if err := e.confirm(good); err != nil {
		t.Fatalf("a fresh passkey: %v", err)
	}
	if err := e.confirm(good); !errors.Is(err, service.ErrReauthFailed) {
		t.Errorf("the same answer again: %v", err)
	}
	signIn := e.beginSignIn(t)
	if err := e.confirm(string(e.device.Get(t, signIn.options))); !errors.Is(err, service.ErrReauthFailed) {
		t.Errorf("a sign-in challenge: %v", err)
	}
	if err := e.confirm(e.secondFactorAnswer(t, e.pending(t))); !errors.Is(err, service.ErrReauthFailed) {
		t.Errorf("a two-factor challenge: %v", err)
	}
	if n := e.attempts(t); n != 0 {
		t.Errorf("refused passkeys counted %d attempts", n)
	}
	e.lockOut(t)
	before := e.attempts(t)
	if err := e.confirm(e.confirmAnswer(t)); err != nil {
		t.Errorf("during a lockout: %v", err)
	}
	if n := e.attempts(t); n != before {
		t.Errorf("a passkey moved the count from %d to %d", before, n)
	}
	page := serve(e.h, browserRequest(http.MethodGet, "/settings", e.session, nil))
	bodyHas(t, page, "You can still use a passkey.")
	bodyHas(t, page, "data-identity-passkey")
}

func TestPasskeyConfirm_CannotReplaceThePassword(t *testing.T) {
	e := newPasskeyEnv(t)
	e.addPasskey(t)
	if _, err := e.svc.Reauth.ConfirmWithPassword(t.Context(), e.userID, service.Confirmation{Passkey: e.confirmAnswer(t)}); !errors.Is(err, service.ErrReauthFailed) {
		t.Errorf("confirm with password: %v", err)
	}
	rr := e.post("/settings/password", e.session, url.Values{"passkey": {e.confirmAnswer(t)}, "new_password": {"another-password"}, "new_password_confirm": {"another-password"}}, false)
	if got := rr.Header().Get("Location"); got != "/settings?password_error=reauth_failed#password" {
		t.Errorf("password change went to %q", got)
	}
}

func TestPasskeyConfirm_JSONAndFormBodies(t *testing.T) {
	e := newPasskeyEnv(t)
	e.addPasskey(t)
	_, key := testutil.NewSigningKey(t)
	add := func(answer string) *httptest.ResponseRecorder {
		body, err := json.Marshal(map[string]string{"title": "laptop", "public_key": key, "passkey": answer})
		if err != nil {
			t.Fatal(err)
		}
		req := browserRequest(http.MethodPost, "/api/v1/user/keys/", e.session, nil)
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
		req.Header.Set("Content-Type", "application/json")
		return serve(e.h, req)
	}
	rr := add("{}")
	wantStatus(t, rr, http.StatusForbidden)
	bodyHas(t, rr, "That passkey wasn't accepted")
	wantStatus(t, add(e.confirmAnswer(t)), http.StatusCreated)

	rr = e.post("/api/v1/user/passkeys/options", e.session, url.Values{"passkey": {e.confirmAnswer(t)}}, true)
	bodyHas(t, rr, "challenge")
}

func TestPasskeyConfirm_IsEnoughForAnAccountWithNothingElse(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.Exec(t, e.db, `UPDATE users SET password_hash = '', email = '' WHERE id = $1`, e.userID)
	if err := e.confirm(""); !errors.Is(err, service.ErrReauthUnavailable) {
		t.Fatalf("with no factor at all: %v", err)
	}
	e.addPasskey(t)
	if err := e.confirm(""); !errors.Is(err, service.ErrReauthFailed) {
		t.Errorf("without an answer: %v", err)
	}
	if err := e.confirm(e.confirmAnswer(t)); err != nil {
		t.Errorf("with its passkey: %v", err)
	}
	bodyHas(t, serve(e.h, browserRequest(http.MethodGet, "/settings", e.session, nil)), "This action needs a passkey.")
}

func TestPasskeyConfirm_TurnsTwoFactorOff(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	e.addPasskey(t)
	e.post("/api/v1/user/totp/disable", e.session, url.Values{"passkey": {"{}"}, "code": {testutil.TOTPCode(t, testutil.TestTOTPSecret)}}, false)
	if !e.enabled(t) {
		t.Fatal("a wrong passkey turned two-factor off")
	}
	e.post("/api/v1/user/totp/disable", e.session, url.Values{"passkey": {e.confirmAnswer(t)}}, false)
	if e.enabled(t) {
		t.Error("two-factor is still on")
	}
	if e.passkeys(t) != 1 {
		t.Error("turning two-factor off removed the passkey")
	}
}

func TestPasskeyConfirm_CannotReplaceALiveAuthenticator(t *testing.T) {
	e := newPasskeyEnv(t)
	testutil.EnableTOTP(t, e.db, e.userID)
	e.addPasskey(t)
	other := "KRSXG5CTMVRXEZLU"
	rr := e.post("/api/v1/user/totp/enable", e.session, url.Values{"secret": {other}, "code": {testutil.TOTPCode(t, other)}, "passkey": {e.confirmAnswer(t)}}, false)
	if got := profileError(t, rr); got != "totp_already_on" {
		t.Errorf("profile_error = %q", got)
	}
	if n := countRows(t, e.db, `SELECT COUNT(*) FROM users WHERE id = $1 AND totp_secret = $2`, e.userID, testutil.TestTOTPSecret); n != 1 {
		t.Error("the authenticator in use was replaced")
	}
}

func TestPasskeyConfirm_ApprovesADeviceLogin(t *testing.T) {
	e := newPasskeyEnv(t)
	e.addPasskey(t)
	f := startDeviceGrant(t, e.h, e.svc, e.db, e.userID, e.username, "mk-laptop", "repo:read")
	c := f.cookie(t)
	req := browserRequest(http.MethodGet, "/login/device/confirm", e.session, nil)
	req.AddCookie(c)
	bodyHas(t, serve(e.h, req), `data-passkey-use="/api/v1/user/passkeys/confirm-options"`)
	rr := f.approve(c, url.Values{"passkey": {"{}"}, "scope": {"repo:read"}})
	wantStatus(t, rr, http.StatusForbidden)
	bodyHas(t, rr, "That passkey wasn&#39;t accepted")
	wantStatus(t, f.approve(c, url.Values{"passkey": {e.confirmAnswer(t)}, "scope": {"repo:read"}}), http.StatusOK)
	if s := f.status(t); s != "approved" {
		t.Errorf("the login is %s", s)
	}
}

func TestPasskeyAdmin_RemoveLeavesEverythingElse(t *testing.T) {
	smtp, box := testutil.FakeSMTP(t)
	h, svc, db := newVerificationRouter(t, smtp)
	suffix := testutil.UniqueSuffix(t)
	id, email := testutil.SeedUserWithPassword(t, db, suffix, totpTestPassword)
	username := "testpw_" + suffix
	e := passkeyEnv{totpEnv: totpEnv{h: h, svc: svc, db: db, userID: id, email: email, username: username, session: makeJWT(t, id, username)},
		device: testutil.NewAuthenticator(passkeyOrigin)}
	testutil.EnableTOTP(t, db, id)
	testutil.Exec(t, db, `UPDATE users SET totp_backup_codes = '{a,b}' WHERE id = $1`, id)
	adminID := testutil.SeedSuperadmin(t, db, suffix)
	testutil.SetPassword(t, db, adminID, "admin-password")
	admin := superadminJWT(t, adminID, "testadmin_"+suffix)
	page := func() string {
		return serve(h, browserRequest(http.MethodGet, "/admin/users/"+username, admin, nil)).Body.String()
	}
	act := func(action, password string) *httptest.ResponseRecorder {
		return serve(h, browserRequest(http.MethodPost, "/api/v1/admin/users/"+username+"/"+action, admin, url.Values{"password": {password}}))
	}

	if strings.Contains(page(), "/remove-passkeys") {
		t.Error("the action is offered for an account without passkeys")
	}
	wantStatus(t, act("remove-passkeys", "admin-password"), http.StatusConflict)
	e.addPasskey(t)
	if mail := box.NextTo(t, email); !strings.Contains(mail.Data, "was added") {
		t.Fatalf("mail = %q", mail.Data)
	}
	if !strings.Contains(page(), "/remove-passkeys") {
		t.Error("the action isn't offered")
	}
	wantStatus(t, act("remove-passkeys", "wrong"), http.StatusForbidden)
	wantStatus(t, serve(h, browserRequest(http.MethodPost, "/api/v1/admin/users/"+username+"/remove-passkeys", e.session, url.Values{"password": {totpTestPassword}})), http.StatusForbidden)
	if e.passkeys(t) != 1 {
		t.Fatal("a refused request removed the passkey")
	}

	wantStatus(t, act("remove-passkeys", "admin-password"), http.StatusSeeOther)
	if e.passkeys(t) != 0 {
		t.Error("the passkey is still there")
	}
	if mail := box.NextTo(t, email); !strings.Contains(mail.Data, "An administrator removed every passkey") {
		t.Errorf("notice = %q", mail.Data)
	}
	waitForAudit(t, db, adminID, model.AuditActionAdminUserPasskeysRemove, 1)
	if n := countRows(t, db, `SELECT COUNT(*) FROM users WHERE id = $1 AND totp_enabled AND totp_secret <> '' AND totp_backup_codes = '{a,b}'`, id); n != 1 {
		t.Error("removing passkeys changed two-factor authentication")
	}
	wantStatus(t, serve(h, browserRequest(http.MethodGet, "/settings", e.session, nil)), http.StatusOK)

	e.device = testutil.NewAuthenticator(passkeyOrigin)
	e.addPasskey(t)
	wantStatus(t, act("reset-2fa", "admin-password"), http.StatusSeeOther)
	if e.passkeys(t) != 1 || e.enabled(t) {
		t.Error("resetting two-factor has to turn it off and leave the passkey")
	}
	wantStatus(t, act("revoke-credentials", "admin-password"), http.StatusSeeOther)
	if e.passkeys(t) != 0 {
		t.Error("revoking tokens and keys left the passkey")
	}
}

func TestPasskeyAdmin_SettingsWarnAboutOldHostnames(t *testing.T) {
	e := newPasskeyEnv(t)
	id := e.addPasskey(t)
	suffix := testutil.UniqueSuffix(t)
	admin := superadminJWT(t, testutil.SeedSuperadmin(t, e.db, suffix), "testadmin_"+suffix)
	host := "old-" + strings.ReplaceAll(suffix, "_", "-") + ".example"
	page := func() string {
		return serve(e.h, browserRequest(http.MethodGet, "/admin/settings", admin, nil)).Body.String()
	}
	if strings.Contains(page(), host) {
		t.Fatal("warned before the hostname changed")
	}
	testutil.Exec(t, e.db, `UPDATE passkeys SET rp_id = $2 WHERE id = $1`, id, host)
	if body := page(); !strings.Contains(body, host) || !strings.Contains(body, "If the change was a mistake") {
		t.Error("no warning about passkeys for the old hostname")
	}
}
