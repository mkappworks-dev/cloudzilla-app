package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const poolDeadline = 10 * time.Second

// Its own database, because the claims test locks a whole table.
func newPoolEnv(t *testing.T) *ciEnv {
	t.Helper()
	db := testutil.OpenFreshTestDB(t)
	root := t.TempDir()
	cfg := &config.Config{Server: config.ServerConfig{BaseURL: "http://cz.test"}, Git: config.GitConfig{ReposRoot: root}, CI: config.DefaultCI(),
		Security: config.SecurityConfig{SecretKey: "0123456789abcdef0123456789abcdef-key"}}
	e := &ciEnv{t: t, db: db, svcs: service.New(store.New(db), cfg), root: root}
	e.repo, e.owner = e.newRepo()
	return e
}

func (e *ciEnv) poolRunner(name string) *model.CIRunner {
	e.t.Helper()
	reg, err := e.svcs.CIRunner.CreateRegistrationToken(testCtx, nil, e.owner.id)
	if err != nil {
		e.t.Fatal(err)
	}
	r, _, err := e.svcs.CIRunner.Register(testCtx, reg, name, []string{"linux"}, "test")
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func TestWorkflowRun_ManyClaimsOnASmallPool(t *testing.T) {
	const pool, claims = 3, 9
	e := newPoolEnv(t)
	if err := e.svcs.CISecret.Save(testCtx, e.repo, e.owner.id, "KEY", "value"); err != nil {
		t.Fatal(err)
	}
	wf := "on: push\njobs:\n"
	for i := range claims {
		wf += fmt.Sprintf("  j%d:\n    runs-on: linux\n    steps:\n      - run: x\n", i)
	}
	e.pushBranch("main", e.commit(e.repo, "main", map[string]string{ciPath: wf}), e.owner.id)
	runners := make([]*model.CIRunner, claims)
	for i := range runners {
		runners[i] = e.poolRunner(fmt.Sprintf("r%d", i))
	}

	// The claims stop at this lock with their transactions open, so when it goes the whole pool is held at once.
	lock, err := e.db.BeginTx(testCtx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback() //nolint:errcheck
	if _, err := lock.Exec(`LOCK TABLE workflow_runs IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	e.db.SetMaxOpenConns(pool + 1)

	ctx, cancel := context.WithTimeout(testCtx, poolDeadline)
	defer cancel()
	type result struct {
		spec *runnerapi.JobSpec
		err  error
	}
	results := make(chan result, claims)
	for _, r := range runners {
		go func() {
			spec, err := e.svcs.CIRunner.Claim(ctx, r, runnerapi.ClaimRequest{Protocol: runnerapi.Protocol})
			results <- result{spec, err}
		}()
	}
	for waiting := 0; waiting < pool; time.Sleep(10 * time.Millisecond) {
		if err := lock.QueryRowContext(ctx, `SELECT COUNT(*) FROM pg_locks l JOIN pg_database d ON d.oid = l.database
			WHERE d.datname = current_database() AND l.relation = 'workflow_runs'::regclass AND NOT l.granted`).Scan(&waiting); err != nil {
			t.Fatalf("waiting for %d claims to hold a connection: %v", pool, err)
		}
	}
	e.db.SetMaxOpenConns(pool)
	if err := lock.Rollback(); err != nil {
		t.Fatal(err)
	}

	claimed := map[int64]bool{}
	for range claims {
		r := <-results
		if r.err != nil || r.spec == nil {
			t.Errorf("claim = %v (%v), want a job", r.spec, r.err)
			continue
		}
		claimed[r.spec.JobID] = true
		if r.spec.Secrets["KEY"] != "value" || len(r.spec.Steps) != 1 {
			t.Errorf("spec of job %d has secrets %v and %d steps", r.spec.JobID, r.spec.Secrets, len(r.spec.Steps))
		}
	}
	if len(claimed) != claims {
		t.Errorf("%d different jobs claimed, want %d", len(claimed), claims)
	}
}

func TestWorkflowRun_TransactionsNeedOneConnection(t *testing.T) {
	e := newPoolEnv(t)
	svc := e.svcs.WorkflowRun
	if _, err := e.svcs.CIEnvironment.Create(testCtx, e.repo, e.owner.id, "production"); err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.CIEnvironment.Update(testCtx, e.repo, e.owner.id, "production", review, []string{e.owner.name}); err != nil {
		t.Fatal(err)
	}
	action := e.ownedRepo(e.owner)
	sha := e.commit(action, "main", map[string]string{"action.yml": echoAction})
	e.setPrivate(e.repo, true)
	e.setPrivate(action, true)
	e.exec(`UPDATE repositories SET share_ci_sources = true WHERE id = $1`, action.ID)
	wf := deployWorkflow + "      - uses: " + action.OwnerName + "/" + action.Name + "@" + sha.String() + "\n"
	e.pushBranch("main", e.commit(e.repo, "main", map[string]string{ciPath: wf}), e.owner.id)
	run := e.onlyRun()
	runner := e.poolRunner("r1")

	e.db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(testCtx, poolDeadline)
	defer cancel()
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	pass := func(job string) {
		t.Helper()
		spec, err := e.svcs.CIRunner.Claim(ctx, runner, runnerapi.ClaimRequest{Protocol: runnerapi.Protocol})
		must("claim "+job, err)
		if spec == nil || spec.Name != job {
			t.Fatalf("claimed %+v, want %s", spec, job)
		}
		must("finish "+job, e.svcs.CIRunner.Finish(ctx, runner, spec.JobID, runnerapi.FinishRequest{Result: string(model.CIStatusSuccess)}))
	}

	pass("build")
	must("review", svc.ReviewDeployment(ctx, e.repo, run.Number, e.owner.id,
		service.DeploymentDecisionInput{Environment: "production", Attempt: 1, Decision: model.DeploymentApproved}))
	pass("deploy")
	must("re-run", svc.Rerun(ctx, e.repo, run.Number, e.owner.id, false))
	pass("build")
	must("gate sweep", svc.SweepGates(ctx))
	must("cancel", svc.Cancel(ctx, e.repo, run.Number, e.owner.id))
	must("re-run", svc.Rerun(ctx, e.repo, run.Number, e.owner.id, false))
	if n, err := svc.SweepUnclaimed(ctx, time.Now().Add(25*time.Hour)); err != nil || n != 1 {
		t.Errorf("sweep cancelled %d (%v), want the queued build", n, err)
	}
}
