package store_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestAuditLogStore_FilterActorNameAndDates(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	testutil.Exec(t, db, `INSERT INTO audit_log (actor_name, action, created_at) VALUES
		('Alice',   'login', '2026-12-01 23:59:00+00'),
		('alice_2', 'login', '2026-12-02 00:00:00+00'),
		('albert',  'login', '2026-12-02 12:00:00+00'),
		('alice%',  'login', '2026-12-03 08:00:00+00'),
		('bob',     'login', '2026-12-04 00:00:00+00')`)
	s := store.NewAuditLogStore(db)
	day := func(d string) time.Time {
		v, err := time.Parse(time.DateOnly, d)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	for _, tc := range []struct {
		name   string
		filter model.AuditFilter
		want   []string
	}{
		{"actor prefix ignores case", model.AuditFilter{ActorName: "ALI", Sort: "actor"}, []string{"Alice", "alice%", "alice_2"}},
		{"wildcards are literal", model.AuditFilter{ActorName: "alice%"}, []string{"alice%"}},
		{"from is inclusive", model.AuditFilter{From: day("2026-12-02"), Sort: "time"}, []string{"alice_2", "albert", "alice%", "bob"}},
		{"to includes its whole day", model.AuditFilter{To: day("2026-12-02"), Sort: "time"}, []string{"Alice", "alice_2", "albert"}},
		{"range and actor", model.AuditFilter{From: day("2026-12-02"), To: day("2026-12-03"), ActorName: "al", Sort: "time"}, []string{"alice_2", "albert", "alice%"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries, err := s.List(context.Background(), tc.filter, 1, 10)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, e := range entries {
				got = append(got, e.ActorName)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("List = %v, want %v", got, tc.want)
			}
			if n, err := s.Count(context.Background(), tc.filter); err != nil || n != len(tc.want) {
				t.Errorf("Count = %d, %v; want %d", n, err, len(tc.want))
			}
		})
	}
}

func TestAuditLogStore_List_LinksOnlyWhatExists(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	actorID := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))
	var username string
	if err := db.QueryRow(`SELECT username FROM users WHERE id = $1`, actorID).Scan(&username); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `INSERT INTO audit_log (actor_id, actor_name, action, target_type, target_id, target_name, created_at) VALUES
		($1,   'old-name', 'user.update', 'user', $1,  'old-name', now() - interval '3 minutes'),
		(NULL, 'gone',     'user.update', 'user', 999, 'gone',     now() - interval '2 minutes'),
		($1,   'x',        'pull.merge',  'pull', $1,  'o/r#1',    now() - interval '1 minute')`, actorID)
	s := store.NewAuditLogStore(db)

	entries, err := s.List(context.Background(), model.AuditFilter{Sort: "time"}, 1, 10)
	if err != nil || len(entries) != 3 {
		t.Fatalf("List = %d entries, %v", len(entries), err)
	}
	if e := entries[0]; e.ActorUsername != username || e.TargetPath != "/"+username {
		t.Errorf("existing user: actor %q, target %q; want %q", e.ActorUsername, e.TargetPath, username)
	}
	if e := entries[1]; e.ActorUsername != "" || e.TargetPath != "" {
		t.Errorf("deleted user: actor %q, target %q; want none", e.ActorUsername, e.TargetPath)
	}
	if e := entries[2]; e.TargetPath != "" {
		t.Errorf("unlinked kind: target %q; want none", e.TargetPath)
	}
}
