package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestWorkflowToken_Push(t *testing.T) {
	e := newCIPushEnv(t)
	setup := testutil.NewPushClient(t, e.r.git)
	jobSHA := setup.Commit(e.r.mainTip, map[string]string{".cloudzilla/workflows/ci.yml": pushedWorkflow}, "add ci")
	e.push(t, setup, &packp.Command{Name: mainRef, Old: e.r.mainTip, New: jobSHA})

	token, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{
		RepoID: e.r.id, SHA: jobSHA.String(), Permissions: map[string]string{"contents": "write"},
	})
	bot := e.r
	bot.owner.token = token
	push := func(ref plumbing.ReferenceName, old, parent plumbing.Hash, files map[string]string) (string, plumbing.Hash) {
		t.Helper()
		c := testutil.NewPushClient(t, e.r.git)
		sha := c.Commit(parent, files, "by a job")
		return receivePackOf(t, e.h, bot, c.Pack(), &packp.Command{Name: ref, Old: old, New: sha})[ref], sha
	}
	edited := map[string]string{".cloudzilla/workflows/ci.yml": pushedWorkflow + "# edited\n"}
	added := map[string]string{".cloudzilla/workflows/extra.yml": pushedWorkflow}
	const refusal = "can't add, change or remove workflow and action files"

	const branch = plumbing.ReferenceName("refs/heads/bot")
	status, tip := push(branch, plumbing.ZeroHash, jobSHA, map[string]string{"dist.txt": "built\n"})
	if status != "ok" {
		t.Fatalf("a plain push to a new branch: %q", status)
	}
	for name, tt := range map[string]struct {
		ref    plumbing.ReferenceName
		old    plumbing.Hash
		parent plumbing.Hash
		files  map[string]string
	}{
		"edit on a new branch":      {"refs/heads/evil", plumbing.ZeroHash, jobSHA, edited},
		"add on an existing branch": {branch, tip, tip, added},
		"a tag":                     {"refs/tags/v1", plumbing.ZeroHash, jobSHA, edited},
		"a local action's script":   {branch, tip, tip, map[string]string{".cloudzilla/actions/setup/run.sh": "x\n"}},
		"a published action":        {branch, tip, tip, map[string]string{"tools/setup/action.yaml": "x\n"}},
		"an action at the root":     {branch, tip, tip, map[string]string{"action.yml": "x\n"}},
		"a branch without them":     {"refs/heads/old", plumbing.ZeroHash, e.r.mainTip, map[string]string{"x.txt": "x\n"}},
	} {
		if status, _ := push(tt.ref, tt.old, tt.parent, tt.files); !strings.Contains(status, refusal) {
			t.Errorf("%s: %q, want a refusal", name, status)
		}
	}
	if status, _ := push(branch, tip, tip, map[string]string{"dist.txt": "built again\n"}); status != "ok" {
		t.Errorf("a plain push to an existing branch: %q", status)
	}

	testutil.Exec(t, e.db, `INSERT INTO branch_protections (repo_id, pattern, require_pull_request, allow_admin_bypass) VALUES ($1, 'main', TRUE, TRUE)`, e.r.id)
	if status, _ := push(mainRef, jobSHA, jobSHA, map[string]string{"dist.txt": "x\n"}); !strings.Contains(status, "pull request required") {
		t.Errorf("push to a protected branch: %q", status)
	}

	testutil.Exec(t, e.db, `UPDATE workflow_jobs SET status = 'cancelled' WHERE run_id IN (SELECT id FROM workflow_runs WHERE repo_id = $1)`, e.r.id)
	c := testutil.NewPushClient(t, e.r.git)
	sha := c.Commit(tip, map[string]string{"late.txt": "x\n"}, "late")
	if rr := postPack(t, e.h, bot, true, c.Pack(), &packp.Command{Name: branch, Old: tip, New: sha}); rr.Code != http.StatusUnauthorized {
		t.Errorf("push after the job ended = %d", rr.Code)
	}
}

func TestWorkflowToken_RefsMadeThroughTheAPI(t *testing.T) {
	e := newCIPushEnv(t)
	const dispatchable = "on: workflow_dispatch\njobs:\n  test:\n    runs-on: linux\n    steps:\n      - run: echo ok\n"
	c := testutil.NewPushClient(t, e.r.git)
	jobSHA := c.Commit(e.r.mainTip, map[string]string{".cloudzilla/workflows/ci.yml": dispatchable}, "add ci")
	evil := c.Commit(jobSHA, map[string]string{".cloudzilla/workflows/ci.yml": dispatchable + "# edited\n"}, "from a fork")
	e.push(t, c, &packp.Command{Name: mainRef, Old: e.r.mainTip, New: jobSHA}, &packp.Command{Name: "refs/heads/theirs", New: evil})
	for _, name := range []plumbing.ReferenceName{"refs/pull/7/head", "refs/heads/refs/pull/7/head", plumbing.NewBranchReferenceName(evil.String())} {
		if err := e.r.git.Storer.SetReference(plumbing.NewHashReference(name, evil)); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.r.git.Storer.RemoveReference("refs/heads/theirs"); err != nil {
		t.Fatal(err)
	}
	token, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{
		RepoID: e.r.id, SHA: jobSHA.String(), Permissions: map[string]string{"contents": "write", "actions": "write"},
	})
	post := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/repos/"+e.r.owner.name+"/"+e.r.name+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		if strings.HasPrefix(path, "/tags") {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rr := httptest.NewRecorder()
		e.h.ServeHTTP(rr, req)
		return rr
	}
	for _, tt := range []struct {
		path, body string
		code       int
		says       string
	}{
		{"/tags", "name=v1&from=main", http.StatusCreated, ""},
		{"/tags", "name=evil&from=" + evil.String(), http.StatusUnprocessableEntity, "can't add, change or remove workflow and action files"},
		{"/releases", `{"tag_name":"v2","target":"main"}`, http.StatusCreated, ""},
		{"/releases", `{"tag_name":"evil","target":"refs/pull/7/head"}`, http.StatusUnprocessableEntity, "can't add, change or remove workflow and action files"},
		{"/actions/dispatch", `{"workflow":"ci.yml","ref":"main"}`, http.StatusCreated, ""},
		{"/actions/dispatch", `{"workflow":"ci.yml","ref":"v1"}`, http.StatusCreated, ""},
		{"/actions/dispatch", `{"workflow":"ci.yml","ref":"refs/pull/7/head"}`, http.StatusUnprocessableEntity, "only dispatch a branch or a tag"},
		{"/actions/dispatch", `{"workflow":"ci.yml","ref":"` + evil.String() + `"}`, http.StatusUnprocessableEntity, "only dispatch a branch or a tag"},
		{"/actions/dispatch", `{"workflow":"ci.yml","ref":"` + evil.String() + `-x"}`, http.StatusUnprocessableEntity, "unknown branch or tag"},
	} {
		if rr := post(tt.path, tt.body); rr.Code != tt.code || !strings.Contains(rr.Body.String(), tt.says) {
			t.Errorf("%s %s = %d %s, want %d %q", tt.path, tt.body, rr.Code, rr.Body, tt.code, tt.says)
		}
	}
}
