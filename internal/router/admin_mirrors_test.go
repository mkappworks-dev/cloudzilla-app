package router_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestAdminMirrors_ListsMirrorsForSuperadminsOnly(t *testing.T) {
	e := newR2Env(t)
	adminID := testutil.SeedSuperadmin(t, e.db, testutil.UniqueSuffix(t))
	admin := superadminJWT(t, adminID, "root_"+strconv.FormatInt(adminID, 10))
	lastErr := "upstream said no " + testutil.UniqueSuffix(t)
	testutil.Exec(t, e.db, `INSERT INTO repo_mirrors (repo_id, remote_url, interval_seconds, next_sync_at, last_sync_at, last_error, consecutive_failures)
		VALUES ($1, 'https://example.com/up.git', 3600, NOW() + interval '1 hour', NOW(), $2, 4)`, e.repo.ID, lastErr)

	for _, tok := range []string{e.owner.token, e.admin.token} {
		if rr := e.form(t, http.MethodGet, "/admin/mirrors", tok, nil, false); rr.Code != http.StatusForbidden {
			t.Errorf("non-superadmin = %d, want 403", rr.Code)
		}
	}
	rr := e.form(t, http.MethodGet, "/admin/mirrors", admin, nil, false)
	body := rr.Body.String()
	if rr.Code != http.StatusOK {
		t.Fatalf("superadmin = %d", rr.Code)
	}
	for _, want := range []string{
		`href="/` + e.owner.name + `/proj/settings#mirror"`,
		"https://example.com/up.git",
		lastErr,
		"Failing",
		`href="/admin/mirrors" aria-current="page"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page is missing %q", want)
		}
	}
}
