package handler_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func newUserForm(username, email, password string) url.Values {
	return url.Values{"username": {username}, "email": {email}, "name": {"New Person"}, "password": {password}}
}

func TestAdminCreateUser(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAPIRouter(t, db)
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	testutil.SetPassword(t, db, adminID, "admin-password")
	testutil.SeedUser(t, db, "taken_"+sfx)
	token := makeIssueJWT(t, adminID, "testadmin_"+sfx)
	username, email := "new_"+sfx, "new_"+sfx+"@test.invalid"
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM audit_log WHERE actor_id = $1`, adminID)
		testutil.Exec(t, db, `DELETE FROM repositories WHERE owner_id IN (SELECT id FROM users WHERE username LIKE $1)`, "%_"+sfx)
		testutil.Exec(t, db, `DELETE FROM users WHERE username IN ($1, $2)`, username, "json_"+sfx)
	})
	created := func(name string) int {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE username = $1`, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	post := func(form url.Values) (int, string, http.Header) {
		t.Helper()
		rr := adminRequest(t, h, http.MethodPost, "/api/admin/users", token, form, "HX-Request", "true")
		return rr.Code, rr.Body.String(), rr.Header()
	}

	page := adminRequest(t, h, http.MethodGet, "/admin/users", token, nil)
	if !strings.Contains(page.Body.String(), ">Create account<") || !strings.Contains(page.Body.String(), `hx-post="/api/admin/users"`) {
		t.Fatal("users page lacks the New user button and dialog")
	}

	if code, _, hdr := post(newUserForm(username, email, "")); code < 400 && hdr.Get("HX-Retarget") == "" {
		t.Errorf("no confirmation: %d, want a refusal", code)
	}
	if code, _, hdr := post(newUserForm(username, email, "wrong")); code < 400 && hdr.Get("HX-Retarget") == "" {
		t.Errorf("wrong password: %d, want a refusal", code)
	}
	if created(username) != 0 {
		t.Fatal("an unconfirmed request created the account")
	}

	for name, form := range map[string]url.Values{
		"taken username": newUserForm("TestUser_Taken_"+sfx, "other_"+sfx+"@test.invalid", "admin-password"),
		"taken email":    newUserForm("other_"+sfx, strings.ToUpper("testuser_taken_"+sfx+"@test.invalid"), "admin-password"),
		"bad username":   newUserForm("has space", "other_"+sfx+"@test.invalid", "admin-password"),
	} {
		// Not retargeted: the identity dialog would move the message under its password field.
		code, body, hdr := post(form)
		if code != http.StatusOK || hdr.Get("HX-Retarget") != "" || !strings.Contains(body, `aria-invalid="true"`) || !strings.Contains(body, `name="username"`) || resetLinkToken.MatchString(body) {
			t.Errorf("%s: %d, want the form back with an inline error: %s", name, code, body)
		}
		if created("other_"+sfx) != 0 {
			t.Errorf("%s created an account", name)
		}
	}
	if _, body, _ := post(newUserForm("TestUser_Taken_"+sfx, "x_"+sfx+"@test.invalid", "admin-password")); !strings.Contains(body, "already taken") {
		t.Errorf("taken username: message missing: %s", body)
	}
	if _, body, _ := post(newUserForm("other_"+sfx, "testuser_taken_"+sfx+"@test.invalid", "admin-password")); !strings.Contains(body, "already has an account") {
		t.Errorf("taken email: message missing: %s", body)
	}

	code, body, hdr := post(newUserForm(username, email, "admin-password"))
	if code != http.StatusOK || !strings.Contains(body, "@"+username+" created") || !strings.Contains(body, ">Copy<") || !strings.Contains(body, "24 hours") {
		t.Fatalf("create: %d %s", code, body)
	}
	if hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", hdr.Get("Cache-Control"))
	}
	m := resetLinkToken.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("create: no reset link in %s", body)
	}
	var userID int64
	var invited bool
	var name string
	if err := db.QueryRow(`SELECT id, is_invited, name FROM users WHERE username = $1`, username).Scan(&userID, &invited, &name); err != nil {
		t.Fatal(err)
	}
	if !invited || name != "New Person" {
		t.Errorf("created account: invited %v, name %q", invited, name)
	}

	// Written before the response, so there's nothing to wait for.
	var targetType, targetName, metadata string
	if err := db.QueryRow(`SELECT target_type, target_name, metadata FROM audit_log WHERE actor_id = $1 AND action = $2 AND target_id = $3`,
		adminID, model.AuditActionAdminUserCreate, userID).Scan(&targetType, &targetName, &metadata); err != nil {
		t.Fatalf("audit row: %v", err)
	}
	if targetType != model.AuditTargetUser || targetName != username || strings.Contains(metadata, m[1]) {
		t.Errorf("audit = %s %s %s; want the new user as target and no token", targetType, targetName, metadata)
	}

	var clear int
	if err := db.QueryRow(`SELECT COUNT(*) FROM password_reset_tokens WHERE user_id = $1 AND token_hash = $2`, userID, m[1]).Scan(&clear); err != nil || clear != 0 {
		t.Errorf("the link is stored in clear (%d rows, %v)", clear, err)
	}
	for _, path := range []string{"/admin/users", "/admin/users/" + username} {
		if page := adminRequest(t, h, http.MethodGet, path, token, nil); strings.Contains(page.Body.String(), m[1]) {
			t.Errorf("%s shows the link again", path)
		}
	}
	if rr := resetPage(h, m[1]); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), username) {
		t.Errorf("reset page for the new account: %d", rr.Code)
	}

	// Without htmx it's a JSON API.
	rr := adminRequest(t, h, http.MethodPost, "/api/admin/users", token, newUserForm("json_"+sfx, "json_"+sfx+"@test.invalid", "admin-password"))
	var out struct {
		Username string `json:"username"`
		Link     string `json:"link"`
	}
	if rr.Code != http.StatusCreated || json.Unmarshal(rr.Body.Bytes(), &out) != nil || out.Username != "json_"+sfx || !resetLinkToken.MatchString(out.Link) {
		t.Errorf("JSON create: %d %s", rr.Code, rr.Body.String())
	}
	rr = adminRequest(t, h, http.MethodPost, "/api/admin/users", token, newUserForm("json_"+sfx, "json2_"+sfx+"@test.invalid", "admin-password"))
	if rr.Code != http.StatusConflict {
		t.Errorf("JSON create, taken username: %d, want 409", rr.Code)
	}
}

func TestAdminCreateUser_NonSuperadminForbidden(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAPIRouter(t, db)
	sfx := testutil.UniqueSuffix(t)
	userID, _ := testutil.SeedUserWithPassword(t, db, sfx, "user-password")
	token := makeIssueJWT(t, userID, "testpw_"+sfx)

	rr := adminRequest(t, h, http.MethodPost, "/api/admin/users", token, newUserForm("nope_"+sfx, "nope_"+sfx+"@test.invalid", "user-password"), "HX-Request", "true")
	if rr.Code != http.StatusForbidden {
		t.Errorf("non-superadmin: got %d, want 403", rr.Code)
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE username = $1`, "nope_"+sfx).Scan(&n); err != nil || n != 0 {
		t.Errorf("non-superadmin created %d accounts (%v)", n, err)
	}
}

// An admin-created account is invited, so it signs in while sign-in is limited to invited accounts.
func TestAdminCreateUser_SignsInWhileLoginIsOff(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	testutil.SetPassword(t, db, adminID, "admin-password")
	plainID := testutil.SeedUser(t, db, "plain_"+sfx)
	testutil.SetPassword(t, db, plainID, "plain-password")
	plainEmail := "testuser_plain_" + sfx + "@test.invalid"
	testutil.Exec(t, db, `INSERT INTO site_settings (key, value) VALUES ('allow_login', 'false')
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`)
	h := newAPIRouter(t, db)
	token := makeIssueJWT(t, adminID, "testadmin_"+sfx)

	rr := adminRequest(t, h, http.MethodPost, "/api/admin/users", token, newUserForm("made_"+sfx, "made_"+sfx+"@test.invalid", "admin-password"))
	var out struct {
		Link string `json:"link"`
	}
	if rr.Code != http.StatusCreated || json.Unmarshal(rr.Body.Bytes(), &out) != nil {
		t.Fatalf("create: %d %s", rr.Code, rr.Body.String())
	}
	resets := service.New(store.New(db), &config.Config{
		Auth: config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: time.Hour},
		Git:  config.GitConfig{ReposRoot: t.TempDir()},
	}).PasswordReset
	if _, _, err := resets.Reset(t.Context(), resetLinkToken.FindStringSubmatch(out.Link)[1], "chosen-password", ""); err != nil {
		t.Fatal(err)
	}

	login := func(email, password string) int {
		body, _ := json.Marshal(map[string]string{"email": email, "password": password})
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", "test-csrf")
		req.AddCookie(&http.Cookie{Name: "csrf_token", Value: "test-csrf"})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	if code := login(plainEmail, "plain-password"); code != http.StatusForbidden {
		t.Fatalf("a plain account signed in with login off: %d; the setting isn't in force", code)
	}
	if code := login("made_"+sfx+"@test.invalid", "chosen-password"); code != http.StatusOK {
		t.Errorf("admin-created account with login off: %d, want 200", code)
	}
}
