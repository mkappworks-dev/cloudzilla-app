package handler_test

import (
	"database/sql"
	"net/http"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// deferredMirror adds a sync_on_push mirror whose next sync is a day away, so only a trigger can make it due.
func deferredMirror(t *testing.T, db *sql.DB, repoID int64) int64 {
	t.Helper()
	var id int64
	if err := db.QueryRow(
		`INSERT INTO push_mirrors (repo_id, remote_url, interval_seconds, next_sync_at)
		 VALUES ($1, 'https://example.invalid/backup.git', 3600, NOW() + INTERVAL '1 day') RETURNING id`, repoID,
	).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func mirrorIsDue(db *sql.DB, id int64) bool {
	var due bool
	_ = db.QueryRow(`SELECT next_sync_at < NOW() + INTERVAL '1 hour' FROM push_mirrors WHERE id = $1`, id).Scan(&due)
	return due
}

func TestPushMirror_RefChangesInTheBrowserMakeItDue(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body string
		want                     int
	}{
		{"branch delete", http.MethodDelete, "/branches?name=feature", "{}", http.StatusOK},
		{"branch create", http.MethodPost, "/branches?name=topic&from=main", "{}", http.StatusCreated},
		{"tag delete", http.MethodDelete, "/tags?name=v1", "{}", http.StatusOK},
		{"release creates its tag", http.MethodPost, "/releases", `{"tag_name":"v2","target":"main","name":"Two"}`, http.StatusCreated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := seedEditRepo(t)
			id := deferredMirror(t, r.db, r.id)

			rr := requestAPIBody(r.api, tc.method, "/api/v1/repos"+r.path+tc.path, r.owner.token, tc.body)
			if rr.Code != tc.want {
				t.Fatalf("%s = %d %s, want %d", tc.name, rr.Code, rr.Body.String(), tc.want)
			}
			eventually(t, "the mirror to become due", func() bool { return mirrorIsDue(r.db, id) })
		})
	}
}

func TestPushMirror_RefusedRefChangeLeavesItAlone(t *testing.T) {
	r := seedEditRepo(t)
	id := deferredMirror(t, r.db, r.id)

	rr := requestAPIBody(r.api, http.MethodDelete, "/api/v1/repos"+r.path+"/branches?name=main", r.owner.token, "{}")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("deleting the default branch = %d, want 400", rr.Code)
	}
	testutil.WaitForBackground(t)
	if mirrorIsDue(r.db, id) {
		t.Error("a refused delete made the mirror due")
	}
}
