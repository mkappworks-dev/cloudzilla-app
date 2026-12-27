package service_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const nightlyPath = service.WorkflowDir + "/nightly.yml"

func scheduleWorkflow(crons ...string) string {
	return "on:\n  schedule:\n    - cron: '" + strings.Join(crons, "'\n    - cron: '") +
		"'\njobs:\n  test:\n    runs-on: linux\n    steps:\n      - run: make\n"
}

type cronEnv struct {
	*ciEnv
	now time.Time
}

func newCronEnv(t *testing.T) *cronEnv {
	e := &cronEnv{ciEnv: newCIEnv(t, nil), now: time.Now()}
	e.svcs.WorkflowRun.WithClock(func() time.Time { return e.now })
	return e
}

func (e *cronEnv) pushFiles(branch string, files map[string]string) plumbing.Hash {
	e.t.Helper()
	sha := e.commit(e.repo, branch, files)
	e.pushBranch(branch, sha, e.owner.id)
	return sha
}

func (e *cronEnv) tick(after time.Duration) {
	e.t.Helper()
	e.now = e.now.Add(after)
	if err := e.svcs.WorkflowRun.StartDueSchedules(testCtx); err != nil {
		e.t.Fatal(err)
	}
}

func (e *cronEnv) wantRuns(n int) {
	e.t.Helper()
	if got := len(e.runs()); got != n {
		e.t.Fatalf("%d runs, want %d", got, n)
	}
}

func queryStrings(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func schedules(t *testing.T, db *sql.DB, repoID int64) []string {
	t.Helper()
	return queryStrings(t, db, `SELECT workflow_path || ' ' || cron FROM workflow_schedules WHERE repo_id = $1 ORDER BY 1`, repoID)
}

func TestSchedule_SyncFollowsTheDefaultBranch(t *testing.T) {
	e := newCronEnv(t)
	want := func(what string, rows ...string) {
		t.Helper()
		if got := schedules(t, e.db, e.repo.ID); !slices.Equal(got, rows) {
			t.Errorf("%s: schedules %q, want %q", what, got, rows)
		}
	}
	const nightly, weekly = nightlyPath + " 0 3 * * *", service.WorkflowDir + "/weekly.yml 0 4 * * MON"

	e.pushFiles("main", map[string]string{nightlyPath: scheduleWorkflow("0 3 * * *")})
	e.pushFiles("main", map[string]string{service.WorkflowDir + "/weekly.yml": scheduleWorkflow("0 4 * * MON")})
	want("push to the default branch", nightly, weekly)

	if err := e.svcs.Code.CreateBranch(testCtx, service.FullViewOf(e.repo.OwnerName, e.repo.Name), "dev", "main"); err != nil {
		t.Fatal(err)
	}
	e.pushFiles("dev", map[string]string{nightlyPath: scheduleWorkflow("0 9 * * *")})
	want("push to another branch", nightly, weekly)

	next := func() []string {
		return queryStrings(t, e.db, `SELECT next_run_at::text FROM workflow_schedules WHERE repo_id = $1 AND cron = '0 4 * * MON'`, e.repo.ID)
	}
	before := next()
	e.now = e.now.Add(8 * 24 * time.Hour)
	e.pushFiles("main", map[string]string{nightlyPath: "on: {schedule: nope}\n"})
	want("a broken file", weekly)
	if after := next(); !slices.Equal(after, before) {
		t.Errorf("a schedule that stays moved from %s to %s", before, after)
	}

	if err := e.svcs.Repo.UpdateGeneral(testCtx, e.repo.ID, e.owner.id, "", "", "dev"); err != nil {
		t.Fatal(err)
	}
	want("a new default branch", nightlyPath+" 0 9 * * *", weekly)
}

func TestSchedule_AMissedHourStartsOneRun(t *testing.T) {
	e := newCronEnv(t)
	e.pushFiles("main", map[string]string{nightlyPath: scheduleWorkflow("*/10 * * * *")})
	tip := e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	e.tick(0)
	e.wantRuns(0)

	e.tick(time.Hour)
	e.tick(time.Second)

	run := e.onlyRun()
	if run.Event != model.RunEventSchedule || run.Ref != "refs/heads/main" || run.SHA != tip.String() || run.TriggerUserID != nil || run.Status != model.CIStatusQueued {
		t.Errorf("run = %+v, want a queued scheduled run of main's tip with no user", run)
	}
	if cs, _ := e.status(tip.String(), "ci/test"); cs.State != model.CommitStatusPending {
		t.Errorf("status = %+v, want pending", cs)
	}
}

func TestSchedule_FiveMinuteFloor(t *testing.T) {
	e := newCronEnv(t)
	e.pushFiles("main", map[string]string{nightlyPath: scheduleWorkflow("* * * * *", "*/1 * * * *")})
	e.tick(time.Minute)
	e.wantRuns(1)
	e.tick(time.Minute)
	e.wantRuns(1)
	startedAgo := func(d time.Duration) {
		e.exec(`UPDATE workflow_runs SET created_at = $2 WHERE repo_id = $1`, e.repo.ID, e.now.Add(time.Minute-d))
		e.tick(time.Minute)
	}
	startedAgo(4*time.Minute + 20*time.Second)
	e.wantRuns(1)
	startedAgo(4*time.Minute + 40*time.Second)
	e.wantRuns(2)
}

func TestSchedule_ReplacingAQueuedRunOfTheSameCommitKeepsItsStatuses(t *testing.T) {
	e := newCronEnv(t)
	sha := e.pushFiles("main", map[string]string{nightlyPath: "on:\n  push:\n  schedule:\n    - cron: '0 * * * *'\njobs:\n" +
		"  test:\n    runs-on: linux\n    steps:\n      - run: make\n" +
		"  deploy:\n    if: github.event_name == 'push'\n    runs-on: linux\n    steps:\n      - run: make\n"})
	e.tick(time.Hour)
	e.tick(time.Hour)
	runs := e.runs()
	if len(runs) != 3 || runs[1].Status != model.CIStatusCancelled || runs[2].Event != model.RunEventPush || runs[2].Status != model.CIStatusQueued {
		t.Fatalf("runs = %+v, want the newer scheduled run to replace the older one and leave the push run queued", runs)
	}
	latest := runs[0]
	for _, c := range []string{"ci/test", "ci/deploy"} {
		cs, _ := e.status(sha.String(), c)
		if cs.RunID == nil || *cs.RunID != latest.ID || cs.State == model.CommitStatusError {
			t.Errorf("%s = %+v, want the scheduled run's own status", c, cs)
		}
	}
}

func TestSchedule_AFailedStartIsRetriedForAnHour(t *testing.T) {
	for name, tc := range map[string]struct {
		down time.Duration
		runs int
	}{"back within the hour": {3 * time.Minute, 1}, "back later": {2 * time.Hour, 0}} {
		t.Run(name, func(t *testing.T) {
			e := newCronEnv(t)
			e.pushFiles("main", map[string]string{nightlyPath: scheduleWorkflow("0 0 1 1 *")})
			due := e.now
			e.exec(`UPDATE workflow_schedules SET next_run_at = $2 WHERE repo_id = $1`, e.repo.ID, due)
			dir, err := service.RepoDir(e.root, e.repo.OwnerName, e.repo.Name+".git")
			if err != nil {
				t.Fatal(err)
			}
			ref := filepath.Join(dir, "refs", "heads", "main")
			good, err := os.ReadFile(ref)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(ref, []byte(strings.Repeat("1", 40)+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			e.tick(0)
			e.tick(tc.down)
			if err := os.WriteFile(ref, good, 0o600); err != nil {
				t.Fatal(err)
			}
			e.tick(3 * time.Minute)
			e.wantRuns(tc.runs)
		})
	}
}

func TestSchedule_AnUnreadableCronDoesNotBlockTheOthers(t *testing.T) {
	e := newCronEnv(t)
	e.pushFiles("main", map[string]string{nightlyPath: scheduleWorkflow("0 * * * *")})
	e.exec(`INSERT INTO workflow_schedules (repo_id, workflow_path, cron, next_run_at) VALUES ($1, 'x.yml', '@daily', $2)`, e.repo.ID, e.now.Add(-time.Hour))
	e.tick(time.Hour)
	e.wantRuns(1)
}

func TestSchedule_ArchivedAndCIOffStartNothingAndResume(t *testing.T) {
	for name, column := range map[string][2]string{"archived": {"is_archived = true", "is_archived = false"}, "CI off": {"ci_enabled = false", "ci_enabled = true"}} {
		t.Run(name, func(t *testing.T) {
			e := newCronEnv(t)
			e.pushFiles("main", map[string]string{nightlyPath: scheduleWorkflow("0 * * * *")})
			e.exec(`UPDATE repositories SET `+column[0]+` WHERE id = $1`, e.repo.ID)
			e.tick(2 * time.Hour)
			e.wantRuns(0)
			e.exec(`UPDATE repositories SET `+column[1]+` WHERE id = $1`, e.repo.ID)
			e.tick(0)
			e.wantRuns(0)
			e.tick(time.Hour)
			e.wantRuns(1)
		})
	}
}

func TestSchedule_ABrokenTipStartsNothing(t *testing.T) {
	e := newCronEnv(t)
	e.pushFiles("main", map[string]string{nightlyPath: scheduleWorkflow("0 * * * *")})
	e.commit(e.repo, "main", map[string]string{nightlyPath: "on: {schedule: nope}\n"})
	e.tick(time.Hour)
	e.wantRuns(0)
}

func TestSchedule_APushLeavesAQueuedScheduledRun(t *testing.T) {
	e := newCronEnv(t)
	e.pushFiles("main", map[string]string{nightlyPath: "on:\n  push:\n    branches: [main]\n    paths: ['api/**']\n" + strings.TrimPrefix(scheduleWorkflow("0 * * * *"), "on:\n")})
	e.exec(`DELETE FROM workflow_runs WHERE repo_id = $1`, e.repo.ID)
	e.tick(time.Hour)
	e.pushFiles("main", map[string]string{"api/a.go": "a"})
	e.wantRuns(2)
	for _, r := range e.runs() {
		if r.Status != model.CIStatusQueued {
			t.Errorf("%s run is %s, want queued", r.Event, r.Status)
		}
	}
}

func TestSchedule_MirrorStartsNothing(t *testing.T) {
	e := newCronEnv(t)
	e.pushFiles("main", map[string]string{nightlyPath: scheduleWorkflow("0 * * * *")})
	e.exec(`INSERT INTO repo_mirrors (repo_id, remote_url, interval_seconds, next_sync_at) VALUES ($1, 'https://example.test/up.git', 3600, NOW())`, e.repo.ID)
	e.tick(time.Hour)
	e.wantRuns(0)
	e.exec(`DELETE FROM repo_mirrors WHERE repo_id = $1`, e.repo.ID)
	e.tick(time.Hour)
	e.wantRuns(1)
}

func TestSchedule_MirrorSyncFollowsUpstream(t *testing.T) {
	e := newMirrorEnv(t, true)
	dir := t.TempDir()
	upstream, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	st := memory.NewStorage()
	c := testutil.NewPushClientOn(t, upstream, st)
	main := c.Commit(plumbing.ZeroHash, map[string]string{nightlyPath: scheduleWorkflow("0 3 * * *")}, "nightly")
	dev := c.Commit(plumbing.ZeroHash, map[string]string{nightlyPath: scheduleWorkflow("0 9 * * *")}, "dev")
	copyObjects(t, st, upstream.Storer)
	setRef(t, upstream.Storer, "refs/heads/main", main)
	setRef(t, upstream.Storer, "refs/heads/dev", dev)
	m := e.mirror(t, testutil.ServeGitHTTP(t, dir, "", ""), nil)

	for _, tc := range []struct{ head, cron string }{{"main", "0 3 * * *"}, {"dev", "0 9 * * *"}} {
		if err := upstream.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName(tc.head))); err != nil {
			t.Fatal(err)
		}
		if err := e.svc.Mirror.Sync(testCtx, m); err != nil {
			t.Fatal(err)
		}
		if got, want := schedules(t, e.db, e.repoID), []string{nightlyPath + " " + tc.cron}; !slices.Equal(got, want) {
			t.Errorf("default branch %s: schedules %q, want %q", tc.head, got, want)
		}
	}
}
