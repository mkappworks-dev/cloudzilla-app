package router_test

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestAdminRoutes_RefuseARegularUser(t *testing.T) {
	e := newAdminListEnv(t)
	param := regexp.MustCompile(`\{[^}]*\}`)
	seen := 0
	err := chi.Walk(e.h.(chi.Routes), func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !strings.HasPrefix(pattern, "/admin") && !strings.HasPrefix(pattern, "/api/v1/admin") {
			return nil
		}
		// Only clears the caller's own cookie.
		if pattern == "/admin/mode/leave" {
			return nil
		}
		seen++
		path := strings.TrimSuffix(param.ReplaceAllString(pattern, "1"), "*")
		// With the password, or the question for it would be what refuses.
		if rr := serve(e.h, browserRequest(method, path, e.owner, url.Values{"password": {adminPassword}})); rr.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d, want 403", method, pattern, rr.Code)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen < 50 {
		t.Errorf("only %d admin routes found", seen)
	}
}

func TestAdminPromoteUser_MakesASuperadmin(t *testing.T) {
	e := newAdminListEnv(t)
	isAdmin := func() int {
		return countRows(t, e.db, `SELECT COUNT(*) FROM users WHERE id = $1 AND is_superadmin`, e.ownerID)
	}
	path := "/api/v1/admin/users/" + e.ownerName + "/promote"
	e.post(e.admin, path, url.Values{"password": {"not the password"}})
	if isAdmin() != 0 {
		t.Fatal("promoted without the password")
	}
	if rr := e.post(e.admin, path, url.Values{"password": {adminPassword}}); rr.Code >= 400 {
		t.Fatalf("promote: %d %s", rr.Code, rr.Body)
	}
	if isAdmin() != 1 {
		t.Error("still a regular user")
	}
	e.auditMeta(t, e.adminID, model.AuditActionAdminUserPromote, e.ownerID)
}

func TestUpdateRecoveryContact_NeedsThePassword(t *testing.T) {
	e := newAdminListEnv(t)
	before := e.svc.SiteSetting.RecoveryContact(t.Context())
	t.Cleanup(func() { _ = e.svc.SiteSetting.SetRecoveryContact(context.Background(), before) })
	save := func(password, contact string) string {
		e.post(e.admin, "/api/v1/admin/recovery-contact", url.Values{"password": {password}, "contact": {contact}})
		return e.svc.SiteSetting.RecoveryContact(t.Context())
	}
	if got := save("not the password", "wrong@example.test"); got != before {
		t.Errorf("saved %q without the password", got)
	}
	if got := save(adminPassword, "help@example.test"); got != "help@example.test" {
		t.Errorf("contact = %q", got)
	}
	if got := save(adminPassword, "neither a mail nor a link"); got != "help@example.test" {
		t.Errorf("saved the invalid contact %q", got)
	}
}

func TestListUserRepos_ShowsPrivateOnesOnlyToTheirReaders(t *testing.T) {
	e := newAdminListEnv(t)
	e.repo(t, "open", false)
	e.repo(t, "closed", true)
	strangerID := testutil.SeedUser(t, e.db, testutil.UniqueSuffix(t))
	for who, tc := range map[string]struct {
		session string
		want    map[string]bool
	}{
		"the owner":  {e.owner, map[string]bool{"open": true, "closed": true}},
		"a stranger": {makeJWT(t, strangerID, "stranger"), map[string]bool{"open": true}},
		"signed out": {"", map[string]bool{"open": true}},
	} {
		got := map[string]bool{}
		for _, r := range decodeAs[[]model.Repository](t, serve(e.h, browserRequest(http.MethodGet, "/api/v1/users/"+e.ownerName+"/repos", tc.session, nil)), http.StatusOK) {
			got[r.Name] = true
		}
		if !maps.Equal(got, tc.want) {
			t.Errorf("%s sees %v, want %v", who, got, tc.want)
		}
	}
}

func TestUpdateKeyboardSettings_IsKept(t *testing.T) {
	e := newAdminListEnv(t)
	for _, on := range []bool{false, true} {
		form := url.Values{}
		if on {
			form.Set("keyboard_shortcuts", "on")
		}
		if rr := e.post(e.owner, "/settings/keyboard", form); rr.Code != http.StatusNoContent {
			t.Fatalf("save: %d %s", rr.Code, rr.Body)
		}
		u, err := e.svc.User.GetByID(t.Context(), e.ownerID)
		if err != nil || u.KeyboardShortcuts != on {
			t.Errorf("shortcuts on = %v, %v; want %v", u.KeyboardShortcuts, err, on)
		}
	}
}
