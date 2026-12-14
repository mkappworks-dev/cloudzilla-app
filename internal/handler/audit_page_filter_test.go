package handler_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestAuditLogPage_FiltersByActorAndDates(t *testing.T) {
	db := testutil.OpenTestDB(t)
	h := newAPIRouter(t, db)
	sfx := testutil.UniqueSuffix(t)
	adminID := testutil.SeedSuperadmin(t, db, sfx)
	token := makeIssueJWT(t, adminID, "testadmin_"+sfx)
	early, late := "auditfilter_"+sfx+"_a", "auditfilter_"+sfx+"_b"
	t.Cleanup(func() { testutil.Exec(t, db, `DELETE FROM audit_log WHERE actor_name IN ($1, $2)`, early, late) })
	testutil.Exec(t, db, `INSERT INTO audit_log (actor_name, action, created_at) VALUES
		($1, 'login', '2026-12-02 10:00:00+00'), ($2, 'login', '2026-12-09 10:00:00+00')`, early, late)

	rr := adminRequest(t, h, http.MethodGet, "/admin/audit-log?actor=auditfilter_"+sfx+"&from=2026-12-05&to=2026-12-10", token, nil)
	body := rr.Body.String()
	if rr.Code != http.StatusOK || !strings.Contains(body, late) || strings.Contains(body, early) {
		t.Errorf("filtered page: %d, has late %v, has early %v", rr.Code, strings.Contains(body, late), strings.Contains(body, early))
	}
	if rr := adminRequest(t, h, http.MethodGet, "/admin/audit-log?from=not-a-date", token, nil); rr.Code != http.StatusOK {
		t.Errorf("bad date: %d, want 200", rr.Code)
	}
}
