package db_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestEventSubjectsMigration_TiesOldEventsToTheirCommentAndDropsTheRest(t *testing.T) {
	d := testutil.OpenFreshTestDB(t)
	owner := seedNamedUser(t, d, "frank")
	other := seedNamedUser(t, d, "grace")
	scan := func(q string, args ...any) (id int64) {
		t.Helper()
		if err := d.QueryRow(q, args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	repo := scan(`INSERT INTO repositories (owner_id, owner_name, name) VALUES ($1, 'frank', 'app') RETURNING id`, owner)
	issue := scan(`INSERT INTO issues (repo_id, number, author_id, title) VALUES ($1, 1, $2, 'i') RETURNING id`, repo, owner)
	pull := scan(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch) VALUES ($1, 2, $2, 'p', 'open', 'f', 'main') RETURNING id`, repo, owner)

	comment := func(column string, subject, author int64, body string, secondsAgo int, deleted bool) int64 {
		t.Helper()
		return scan(`INSERT INTO comments (repo_id, `+column+`, author_id, body, created_at, deleted_at)
			VALUES ($1, $2, $3, $4, NOW() - make_interval(secs => $5), CASE WHEN $6 THEN NOW() END) RETURNING id`,
			repo, subject, author, body, secondsAgo, deleted)
	}
	event := func(typ, payload string, actor int64, secondsAgo int) int64 {
		t.Helper()
		return scan(`INSERT INTO events (actor_id, repo_id, event_type, payload, created_at)
			VALUES ($1, $2, $3, $4::jsonb, NOW() - make_interval(secs => $5)) RETURNING id`, actor, repo, typ, payload, secondsAgo)
	}

	testutil.Exec(t, d, `ALTER TABLE events DROP COLUMN issue_id, DROP COLUMN comment_id`)

	const onIssue, onPull = `{"number":1,"kind":"issue","body":"old text"}`, `{"number":2,"kind":"pull","body":"old text"}`
	edited := comment("issue_id", issue, owner, "new text", 1000, false)
	next := comment("issue_id", issue, owner, "right after", 995, false)
	onThePull := comment("pull_id", pull, owner, "p", 1000, false)
	comment("pull_id", pull, owner, "", 500, true)
	testutil.Exec(t, d, `INSERT INTO comments (repo_id, pull_id, author_id, body, created_at, review_state)
		VALUES ($1, $2, $3, 'a review summary', NOW() - INTERVAL '1001 seconds', 'commented')`, repo, pull, owner)
	twinA, twinB := comment("issue_id", issue, owner, "twin a", 700, false), comment("issue_id", issue, owner, "twin b", 700, false)
	spread := comment("issue_id", issue, owner, "moved in time", 0, false)
	comment("issue_id", issue, other, "somebody else's", 300, false)
	kept := map[int64]int64{
		event("comment", onIssue, owner, 999):                                                  edited,
		event("comment", onIssue, owner, 994):                                                  next,
		event("comment", onPull, owner, 1000):                                                  onThePull,
		event("comment", `{"number":1,"kind":"issue","body":"twin b"}`, owner, 699):            twinB,
		event("comment", `{"number":1,"kind":"issue","body":"twin a"}`, owner, 698):            twinA,
		event("comment", `{"number":1,"kind":"issue","body":"moved in time"}`, owner, 1000000): spread,
	}
	gone := map[string]int64{
		"a comment deleted for good": event("comment", onIssue, owner, 300),
		"an emptied comment":         event("comment", onPull, owner, 499),
		"an issue that is not there": event("issue_opened", `{"number":9,"title":"x"}`, owner, 10),
	}
	opened := event("issue_opened", `{"number":1,"title":"i"}`, owner, 2000)
	pushed := event("push", `{"branch":"main"}`, owner, 2000)

	for range 2 {
		testutil.Exec(t, d, `DELETE FROM schema_migrations WHERE version = '218_event_subjects'`)
		if err := db.Migrate(d); err != nil {
			t.Fatalf("migrate: %v", err)
		}
		for id, want := range kept {
			if got := scan(`SELECT COALESCE(MAX(comment_id), 0) FROM events WHERE id = $1`, id); got != want {
				t.Errorf("event %d: comment = %d, want %d", id, got, want)
			}
		}
		for what, id := range gone {
			if n := scan(`SELECT COUNT(*) FROM events WHERE id = $1`, id); n != 0 {
				t.Errorf("the event of %s was kept", what)
			}
		}
		if got := scan(`SELECT COALESCE(MAX(issue_id), 0) FROM events WHERE id = $1`, opened); got != issue {
			t.Errorf("opened event: issue = %d, want %d", got, issue)
		}
		if n := scan(`SELECT COUNT(*) FROM events WHERE id = $1`, pushed); n != 1 {
			t.Error("the push event was dropped")
		}
		if n := scan(`SELECT COUNT(*) FROM events WHERE payload ? 'body'`); n != 0 {
			t.Errorf("%d events still hold comment text", n)
		}
	}
}
