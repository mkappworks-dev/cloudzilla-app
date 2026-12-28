package handler_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const usingWorkflow = "on: push\njobs:\n  call:\n    uses: ./.cloudzilla/workflows/called.yml\n  test:\n    runs-on: linux\n    steps:\n" +
	"      - {name: Tools, uses: ./.cloudzilla/actions/tools}\n"

// Its second Run has a local action, a called Workflow and a calling Job.
func newUsesEnv(t *testing.T) (*actionsEnv, string) {
	t.Helper()
	e := newActionsEnv(t)
	c := testutil.NewPushClient(t, e.r.git)
	old := plumbing.NewHash(e.sha)
	tip := c.Commit(old, map[string]string{
		".cloudzilla/actions/tools/action.yml": "runs:\n  using: composite\n  steps:\n    - {name: Install, run: ./install.sh, shell: sh}\n",
		".cloudzilla/workflows/called.yml":     "on: workflow_call\njobs:\n  lint:\n    runs-on: linux\n    steps: [{run: make lint}]\n",
		".cloudzilla/workflows/ci.yml":         usingWorkflow,
	}, "use actions")
	e.push(t, c, &packp.Command{Name: mainRef, Old: old, New: tip})
	return e, e.base() + "/runs/2"
}

func TestActionsRun_GroupsCalledJobsAndListsSources(t *testing.T) {
	e, run := newUsesEnv(t)
	page := e.get(t, run, e.reader.token, http.StatusOK)
	mustContain(t, page, "Jobs of the workflow that call calls", `title="lint"`, "Actions and workflows",
		"./.cloudzilla/actions/tools</a>", "./.cloudzilla/workflows/called.yml</a>", "/blob/")
	mustNotContain(t, page, `title="call / lint"`, "Fetching actions", "Changed here")

	testutil.Exec(t, e.db, `UPDATE workflow_jobs j SET status = 'success', started_at = NOW(), finished_at = NOW() FROM workflow_runs r WHERE r.id = j.run_id AND r.repo_id = $1`, e.r.id)
	var id string
	if err := e.db.QueryRow(`SELECT j.id FROM workflow_jobs j JOIN workflow_runs r ON r.id = j.run_id WHERE r.repo_id = $1 AND r.number = 2 AND j.name = 'test'`, e.r.id).Scan(&id); err != nil {
		t.Fatal(err)
	}
	mustContain(t, e.get(t, run+"?job="+id, e.reader.token, http.StatusOK), "Tools › </span>", "Install")
}

func TestActionsRun_SourceOfAPrivateRepositoryHasNoLink(t *testing.T) {
	e, run := newUsesEnv(t)
	var hidden int64
	if err := e.db.QueryRow(`INSERT INTO repositories (owner_id, name, private, default_branch) VALUES ($1, 'renamed-since', TRUE, 'main') RETURNING id`, e.r.owner.id).Scan(&hidden); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, e.db, `INSERT INTO workflow_run_sources (run_id, parent, written, host, owner, repo, sha, ref, file, content, same_owner, repo_id)
		SELECT id, '', 'old-name/tools@v1', '', 'secret-owner', 'secret-name', $2, 'v1', 'action.yml', 'runs: {steps: [{uses: ./nested}]}', TRUE, $3 FROM workflow_runs WHERE repo_id = $1 AND number = 2`,
		e.r.id, e.sha, hidden)
	testutil.Exec(t, e.db, `INSERT INTO workflow_run_sources (run_id, parent, written, host, owner, repo, sha, ref, file, content, same_owner)
		SELECT id, 'secret-owner/secret-name@' || $2, './nested', '', 'secret-owner', 'secret-name', $2, '', 'nested/action.yml', '', TRUE FROM workflow_runs WHERE repo_id = $1 AND number = 2`,
		e.r.id, e.sha)
	page := e.get(t, run, e.reader.token, http.StatusOK)
	mustContain(t, page, "old-name/tools@v1</span>", "used by")
	mustNotContain(t, page, "secret-owner", "secret-name", "renamed-since")
	mustContain(t, e.get(t, run, e.r.owner.token, http.StatusOK), "old-name/tools@v1</a>")
}

func TestActionsRun_FetchingAndFailedSources(t *testing.T) {
	e, run := newUsesEnv(t)
	testutil.Exec(t, e.db, `DELETE FROM workflow_jobs WHERE run_id IN (SELECT id FROM workflow_runs WHERE repo_id = $1 AND number = 2)`, e.r.id)
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET fetching_since = NOW() WHERE repo_id = $1 AND number = 2`, e.r.id)
	mustContain(t, e.get(t, run, e.reader.token, http.StatusOK), "Fetching actions", `hx-get="`+run+`?fetching=1"`)
	if rr := e.req(http.MethodGet, run+"?fetching=1", e.reader.token, nil); rr.Code != http.StatusNoContent || rr.Header().Get("HX-Refresh") != "" {
		t.Errorf("while fetching: %d %v", rr.Code, rr.Header())
	}

	testutil.Exec(t, e.db, `UPDATE workflow_runs SET fetching_since = NULL, status = 'failure', error = $2 WHERE repo_id = $1 AND number = 2`, e.r.id,
		".cloudzilla/workflows/ci.yml: x.test/o/r@1234567: the host did not answer")
	if rr := e.req(http.MethodGet, run+"?fetching=1", e.reader.token, nil); rr.Header().Get("HX-Refresh") != "true" {
		t.Errorf("after fetching: %d %v", rr.Code, rr.Header())
	}
	page := e.get(t, run, e.writer.token, http.StatusOK)
	mustContain(t, page, "Its actions could not be loaded", "the host did not answer", ">Re-run</button>", "Actions not loaded")
	mustNotContain(t, page, "Invalid workflow")
	mustContain(t, e.get(t, e.base(), e.writer.token, http.StatusOK), "Actions not loaded", "The actions of ci.yml couldn't be loaded on main")

	repo, err := e.svcs.Repo.GetByID(context.Background(), e.r.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.WorkflowRun.Rerun(context.Background(), repo, 2, e.writer.id, false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the jobs of the re-run", func() bool {
		return strings.Contains(e.get(t, run, e.writer.token, http.StatusOK), "Jobs of the workflow that call calls")
	})
}

func TestActionsRun_WithdrawnAccessSaysWhy(t *testing.T) {
	e, run := newUsesEnv(t)
	testutil.Exec(t, e.db, `UPDATE workflow_jobs SET status = 'failure', message = 'acme/tools@1234567: gone' WHERE name = 'test' AND run_id IN (SELECT id FROM workflow_runs WHERE repo_id = $1)`, e.r.id)
	mustContain(t, e.get(t, run, e.reader.token, http.StatusOK), "Failed before it started", "acme/tools@1234567: gone")
}

func TestActionsRun_ApprovalListsWhatRuns(t *testing.T) {
	e, run := newUsesEnv(t)
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET status = 'waiting', no_secrets = TRUE WHERE repo_id = $1 AND number = 2`, e.r.id)
	page := e.get(t, run, e.writer.token, http.StatusOK)
	mustContain(t, page, "It also runs", `aria-label="Actions and workflows to read"`, "./.cloudzilla/actions/tools</a>")
	mustNotContain(t, page, `id="sources-heading"`)
}

func TestActionsRun_ANestedActionIsUsedByTheWorkflowThatNamesIt(t *testing.T) {
	e, run := newUsesEnv(t)
	testutil.Exec(t, e.db, `INSERT INTO workflow_run_sources (run_id, parent, written, host, owner, repo, sha, ref, file, content, same_owner)
		SELECT r.id, s.parent, s.written, '', 'acme', 'ci', $2, '', s.file, s.content::bytea, TRUE FROM workflow_runs r, (VALUES
			(1, '', 'acme/ci/w.yml@v1', 'w.yml', 'jobs: {a: {steps: [{uses: ./nested}, {uses: acme/ci/full@v1}]}}'),
			(2, 'acme/ci@' || $2, './nested', 'nested/action.yml', ''),
			(3, 'acme/ci@' || $2, 'acme/ci/full@v1', 'full/action.yml', '')) AS s (n, parent, written, file, content)
		WHERE r.repo_id = $1 AND r.number = 2 ORDER BY s.n`, e.r.id, e.sha)
	const used = `used by <span class="font-mono">`
	check := func(view string) {
		t.Helper()
		page := e.get(t, run, e.writer.token, http.StatusOK)
		mustContain(t, page, view)
		if all, right := strings.Count(page, used), strings.Count(page, used+"acme/ci/w.yml@v1<"); all != 2 || right != 2 {
			t.Errorf("%s: %d of %d rows name the workflow, want 2 of 2", view, right, all)
		}
	}
	check(`id="sources-heading"`)
	testutil.Exec(t, e.db, `UPDATE workflow_runs SET status = 'waiting', no_secrets = TRUE WHERE repo_id = $1 AND number = 2`, e.r.id)
	check("It also runs")
}
