package service_test

// Requires TEST_DATABASE_DSN and skips otherwise.

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func notifsOf(t *testing.T, db *sql.DB, userID int64, typ model.NotificationType) []model.Notification {
	t.Helper()
	rows, err := db.Query(`SELECT subject_id, subject_url, subject_title FROM notifications WHERE user_id = $1 AND type = $2`, userID, string(typ))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []model.Notification
	for rows.Next() {
		var n model.Notification
		if err := rows.Scan(&n.SubjectID, &n.SubjectURL, &n.SubjectTitle); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func waitForNotifs(t *testing.T, db *sql.DB, userID int64, typ model.NotificationType, n int) []model.Notification {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got := notifsOf(t, db, userID, typ)
		if len(got) >= n || time.Now().After(deadline) {
			return got
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRunFailed_NotifiesThePusherAndOptedInWatchers(t *testing.T) {
	e := newCIEnv(t, nil)
	pusher, optedIn, plainWatcher := e.user(), e.user(), e.user()
	ctx := context.Background()
	for _, u := range []ciUser{optedIn, plainWatcher} {
		if err := e.svcs.Watch.Watch(ctx, e.repo.OwnerName, e.repo.Name, u.id, model.WatchLevelWatching); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.db.Exec(`UPDATE users SET notify_run_failures = TRUE WHERE id = $1`, optedIn.id); err != nil {
		t.Fatal(err)
	}
	sha := e.commit(e.repo, "main", map[string]string{ciPath: ciWorkflow})
	e.pushBranch("main", sha, pusher.id)
	run := e.onlyRun()

	e.finish(run, "test", model.CIStatusFailure)
	e.finish(run, "lint", model.CIStatusSuccess)
	e.finish(run, "cleanup", model.CIStatusSuccess)

	got := waitForNotifs(t, e.db, pusher.id, model.NotifRunFailed, 1)
	if len(got) != 1 || got[0].SubjectID != int64(run.Number) || got[0].SubjectTitle != "CI on main" {
		t.Fatalf("pusher's run_failed notifications = %+v, want one for run %d titled \"CI on main\"", got, run.Number)
	}
	if got := waitForNotifs(t, e.db, optedIn.id, model.NotifRunFailed, 1); len(got) != 1 {
		t.Errorf("opted-in watcher got %d run_failed notifications, want 1", len(got))
	}
	if got := notifsOf(t, e.db, plainWatcher.id, model.NotifRunFailed); len(got) != 0 {
		t.Errorf("a watcher who didn't opt in got %d run_failed notifications", len(got))
	}
}

func TestRunFailed_SuccessNotifiesNoOne(t *testing.T) {
	e := newCIEnv(t, nil)
	sha := e.commit(e.repo, "main", map[string]string{ciPath: ciWorkflow})
	e.pushBranch("main", sha, e.owner.id)
	run := e.onlyRun()
	for _, j := range []string{"test", "lint", "deploy"} {
		e.finish(run, j, model.CIStatusSuccess)
	}
	if r := e.run(run.Number); r.Status != model.CIStatusSuccess {
		t.Fatalf("run = %q, want success", r.Status)
	}
	time.Sleep(200 * time.Millisecond)
	if got := notifsOf(t, e.db, e.owner.id, model.NotifRunFailed); len(got) != 0 {
		t.Errorf("a passing run sent %d run_failed notifications", len(got))
	}
}

func TestMirrorRun_NotifiesAdminsOnceWhenAHealthyMirrorStartsFailing(t *testing.T) {
	e := newMirrorEnvOn(t, testutil.OpenFreshTestDB(t), true, 1)
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	e.addMirror(t, e.repoID, gone.URL+"/source.git", time.Now().Add(-time.Minute))
	e.runLoop(t)

	waitFor(t, "the first failure", func() bool { return e.getMirror(t, e.repoID).ConsecutiveFailures == 1 })
	if err := e.svc.Mirror.SyncNow(context.Background(), e.repoID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the second failure", func() bool { return e.getMirror(t, e.repoID).ConsecutiveFailures == 2 })

	got := notifsOf(t, e.db, e.ownerID, model.NotifMirrorFailed)
	if len(got) != 1 {
		t.Fatalf("owner got %d mirror_failed notifications over two failures, want 1", len(got))
	}
	if got[0].SubjectTitle != e.getMirror(t, e.repoID).LastError {
		t.Errorf("notification title %q, want the sync error %q", got[0].SubjectTitle, e.getMirror(t, e.repoID).LastError)
	}
}
