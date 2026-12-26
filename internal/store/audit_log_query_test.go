package store_test

import (
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestAuditLogStore_Query_HoldsBackWhatMayStillHaveGapsBelow(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	s := store.NewAuditLogStore(db)
	// 'old-late' got its ID after a recent entry, so a poller that returned it would skip the recent one.
	testutil.Exec(t, db, `INSERT INTO audit_log (actor_name, action, created_at) VALUES
		('a', 'login', NOW() - interval '1 minute'), ('b', 'logout', NOW() - interval '1 minute'),
		('recent', 'login', NOW()), ('old-late', 'login', NOW() - interval '1 minute')`)
	names := func(q model.AuditQuery) string {
		entries, err := s.Query(t.Context(), q, 10)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, e := range entries {
			got = append(got, e.ActorName)
		}
		return strings.Join(got, " ")
	}
	if got := names(model.AuditQuery{After: -1}); got != "a b" {
		t.Errorf("after = %q, want what is below the recent entry", got)
	}
	// The recent entry is another action, and still holds back what is above it.
	if got := names(model.AuditQuery{After: -1, Action: "logout"}); got != "b" {
		t.Errorf("after with a filter = %q", got)
	}
	if got := names(model.AuditQuery{}); got != "old-late recent b a" {
		t.Errorf("newest first = %q, want everything", got)
	}
	testutil.Exec(t, db, `UPDATE audit_log SET created_at = NOW() - interval '1 minute'`)
	if got := names(model.AuditQuery{After: 2}); got != "recent old-late" {
		t.Errorf("after 2 once settled = %q", got)
	}
}
