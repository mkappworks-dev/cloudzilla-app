package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestAutoMergeHeadMigration_TurnsOffOnlyThoseFromForks(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "heidi")
	var repo int64
	if err := d.QueryRow(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'heidi', 'app') RETURNING id`, owner).Scan(&repo); err != nil {
		t.Fatal(err)
	}
	for number, pull := range map[int][2]string{1: {"", "open"}, 2: {"ana/app", "open"}, 3: {"ana/app", "closed"}} {
		testutil.Exec(t, d, `INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch, head_repo_label, auto_merge_enabled, auto_merge_strategy, auto_merge_by)
			VALUES ($1, $2, $3, 'T', $5, 'fix', 'main', $4, TRUE, 'squash', $3)`, repo, number, owner, pull[0], pull[1])
	}
	testutil.Exec(t, d, `ALTER TABLE pull_requests DROP COLUMN auto_merge_head_sha`)
	testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version = '226_auto_merge_head'`)
	if err := db.Migrate(d); err != nil {
		t.Fatal(err)
	}
	for number, want := range map[int]struct {
		on           bool
		events, told int
	}{1: {on: true}, 2: {events: 1, told: 1}, 3: {events: 1}} {
		var on bool
		var events, told int
		if err := d.QueryRow(`SELECT auto_merge_enabled, (SELECT COUNT(*) FROM pull_events WHERE pull_id = p.id AND event_type = 'auto_merge_disabled' AND detail = 'upgraded'),
			(SELECT COUNT(*) FROM notifications WHERE user_id = $3 AND subject_url = '/heidi/app/pulls/' || p.number)
			FROM pull_requests p WHERE repo_id = $1 AND number = $2`, repo, number, owner).Scan(&on, &events, &told); err != nil {
			t.Fatal(err)
		}
		if on != want.on || events != want.events || told != want.told {
			t.Errorf("#%d: on = %v, events = %d, notifications = %d; want %+v", number, on, events, told, want)
		}
	}
}
