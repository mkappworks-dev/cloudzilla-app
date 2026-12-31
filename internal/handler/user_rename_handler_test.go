package handler_test

import (
	"database/sql"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type usernameEnv struct {
	db    *sql.DB
	h     http.Handler
	id    int64
	name  string
	sfx   string
	token string
}

func newUsernameEnv(t *testing.T) usernameEnv {
	t.Helper()
	db := testutil.OpenTestDB(t)
	sfx := testutil.UniqueSuffix(t)
	id := testutil.SeedUser(t, db, sfx)
	testutil.SetPassword(t, db, id, "the-password")
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM audit_log WHERE actor_id = $1`, id)
		testutil.Exec(t, db, `DELETE FROM user_aliases WHERE name LIKE '%' || $1`, sfx)
	})
	name := "testuser_" + sfx
	return usernameEnv{db: db, h: newAPIRouter(t, db), id: id, name: name, sfx: sfx, token: makeIssueJWT(t, id, name)}
}

func usernameOf(t *testing.T, db *sql.DB, id int64) string {
	t.Helper()
	var name string
	if err := db.QueryRow(`SELECT username FROM users WHERE id = $1`, id).Scan(&name); err != nil {
		t.Fatal(err)
	}
	return name
}

// The handler doesn't wait for the audit write.
func wantAuditRows(t *testing.T, db *sql.DB, actorID int64, action string, want int) {
	t.Helper()
	var n int
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE actor_id = $1 AND action = $2`, actorID, action).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n == want {
			return
		}
	}
	t.Errorf("audit rows for %s = %d, want %d", action, n, want)
}

func TestRenameUser_NeedsConfirmationAndIsAudited(t *testing.T) {
	e := newUsernameEnv(t)
	next := "next_" + e.sfx

	rr := adminRequest(t, e.h, http.MethodPost, "/api/v1/user/rename", e.token, url.Values{"username": {next}, "password": {"wrong"}})
	if rr.Code != http.StatusForbidden || usernameOf(t, e.db, e.id) != e.name {
		t.Fatalf("wrong password: %d, username %s", rr.Code, usernameOf(t, e.db, e.id))
	}
	rr = adminRequest(t, e.h, http.MethodPost, "/api/v1/user/rename", e.token, url.Values{"username": {next}, "password": {"the-password"}}, "HX-Request", "true")
	if rr.Code != http.StatusNoContent || rr.Header().Get("HX-Redirect") != "/settings#username" || usernameOf(t, e.db, e.id) != next {
		t.Fatalf("rename: %d %v, username %s", rr.Code, rr.Header(), usernameOf(t, e.db, e.id))
	}
	wantAuditRows(t, e.db, e.id, model.AuditActionUserRename, 1)
	page := adminRequest(t, e.h, http.MethodGet, "/settings", e.token, nil).Body.String()
	for _, want := range []string{"Former usernames", "/api/v1/user/held-names/" + e.name + "/release", "/api/v1/user/held-names/" + e.name + "/stop-redirect"} {
		if !strings.Contains(page, want) {
			t.Errorf("settings page lacks %q", want)
		}
	}
}

func TestRenameUser_RefusalsAreShownInTheForm(t *testing.T) {
	e := newUsernameEnv(t)
	testutil.SeedUser(t, e.db, "taken_"+e.sfx)
	for _, tc := range []struct{ name, username, want string }{
		{"taken", "testuser_taken_" + e.sfx, "That username is taken."},
		{"unchanged", e.name, "already the username"},
		{"reserved", "admin", "Usernames can use letters"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rr := adminRequest(t, e.h, http.MethodPost, "/api/v1/user/rename", e.token, url.Values{"username": {tc.username}, "password": {"the-password"}}, "HX-Request", "true")
			if rr.Header().Get("HX-Retarget") != "#username-form-error" || !strings.Contains(rr.Body.String(), tc.want) {
				t.Errorf("retarget %q, body %q, want %q", rr.Header().Get("HX-Retarget"), rr.Body.String(), tc.want)
			}
		})
	}
}

func TestFormerUsername_StopRedirectThenRelease(t *testing.T) {
	e := newUsernameEnv(t)
	next := "next_" + e.sfx
	password := url.Values{"password": {"the-password"}}
	adminRequest(t, e.h, http.MethodPost, "/api/v1/user/rename", e.token, url.Values{"username": {next}, "password": {"the-password"}})

	if rr := adminRequest(t, e.h, http.MethodPost, "/api/v1/user/held-names/"+e.name+"/stop-redirect", e.token, url.Values{}); rr.Code != http.StatusSeeOther {
		t.Fatalf("stop redirect: %d %s", rr.Code, rr.Body)
	}
	if rr := adminRequest(t, e.h, http.MethodGet, "/"+e.name, e.token, nil); rr.Code != http.StatusNotFound {
		t.Errorf("profile at the old name: %d, want 404", rr.Code)
	}
	release := "/api/v1/user/held-names/" + e.name + "/release"
	if rr := adminRequest(t, e.h, http.MethodPost, release, e.token, url.Values{}); rr.Code != http.StatusForbidden {
		t.Errorf("release without a password: %d, want 403", rr.Code)
	}

	otherID := testutil.SeedUser(t, e.db, "other_"+e.sfx)
	testutil.SetPassword(t, e.db, otherID, "the-password")
	other := makeIssueJWT(t, otherID, "testuser_other_"+e.sfx)
	if rr := adminRequest(t, e.h, http.MethodPost, release, other, password); rr.Code != http.StatusNotFound {
		t.Errorf("release of someone else's name: %d, want 404", rr.Code)
	}
	if rr := adminRequest(t, e.h, http.MethodPost, release, e.token, password); rr.Code != http.StatusSeeOther {
		t.Fatalf("release: %d %s", rr.Code, rr.Body)
	}
	testutil.Exec(t, e.db, `UPDATE users SET username = $1 WHERE id = $2`, e.name, otherID)
	for _, action := range []string{model.AuditActionNameRedirectStop, model.AuditActionNameRelease} {
		wantAuditRows(t, e.db, e.id, action, 1)
	}
}
