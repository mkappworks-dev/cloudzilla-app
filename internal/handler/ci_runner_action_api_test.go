package handler_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runner"
	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/runnerapi"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func archiveNames(t *testing.T, r io.Reader) string {
	t.Helper()
	gz, err := gzip.NewReader(r)
	if err != nil {
		t.Fatal(err)
	}
	names := ""
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		names += h.Name + " "
	}
}

func TestRunnerAction_ServesOnlyTheJobsOwnActions(t *testing.T) {
	e := newRunnerEnv(t)
	token := e.registerRunner(t, nil)
	spec := e.claim(t, token)
	path := func(job int64, index any) string { return jobPath(job, fmt.Sprintf("actions/%v", index)) }
	wantCode(t, e.call(t, "POST", path(spec.JobID, 1), spec.Token, nil), http.StatusNotFound)
	testutil.Exec(t, e.db, `UPDATE workflow_jobs SET actions = $2 WHERE id = $1`, spec.JobID,
		fmt.Sprintf(`[{"repo_id": %d, "owner": "o", "repo": "r", "sha": %q}, {"repo_id": 0, "owner": "gone", "repo": "r", "sha": %q}, {"host": "x.test", "owner": "o", "repo": "r", "sha": %q}]`,
			e.r.id, e.sha, e.sha, e.sha))

	rr := e.call(t, "POST", path(spec.JobID, 1), spec.Token, nil)
	wantCode(t, rr, http.StatusOK)
	if got := archiveNames(t, bytes.NewReader(rr.Body.Bytes())); !strings.Contains(got, ".cloudzilla/workflows/ci.yml ") {
		t.Errorf("files %q", got)
	}
	for index, want := range map[any]int{0: 404, 4: 404, -1: 404, "x": 400, 2: 403, 3: 403} {
		if rr := e.call(t, "POST", path(spec.JobID, index), spec.Token, nil); rr.Code != want {
			t.Errorf("index %v = %d %s, want %d", index, rr.Code, rr.Body, want)
		}
	}
	wantCode(t, e.call(t, "POST", path(spec.JobID, 1), token, nil), http.StatusUnauthorized)
	wantCode(t, e.call(t, "POST", path(spec.JobID+1, 1), spec.Token, nil), http.StatusForbidden)

	srv := httptest.NewServer(e.h)
	defer srv.Close()
	_, err := (&runner.Client{Server: srv.URL}).Action(t.Context(), spec.JobID, spec.Token, 3)
	if err == nil || err.Error() != "x.test/o/r is not in ci.allowed_action_sources, which an administrator sets" {
		t.Errorf("the runner says %v", err)
	}

	if err := e.svcs.WorkflowRun.FinishJob(t.Context(), spec.JobID, model.CIStatusSuccess, ""); err != nil {
		t.Fatal(err)
	}
	wantCode(t, e.call(t, "POST", path(spec.JobID, 1), spec.Token, nil), http.StatusUnauthorized)
}

func TestRunnerClaim_AnOlderRunnerLeavesAJobThatAddsToPath(t *testing.T) {
	e := newRunnerEnv(t)
	token := e.registerRunner(t, nil)
	testutil.Exec(t, e.db, `UPDATE workflow_jobs SET runner_protocol = 3 WHERE run_id = $1`, e.run(t).ID)
	claim := func(protocol int) int {
		return e.call(t, http.MethodPost, "/api/runner/claim", token, runnerapi.ClaimRequest{Protocol: protocol}).Code
	}
	if code := claim(2); code != http.StatusNoContent {
		t.Errorf("protocol 2 claimed the job: %d", code)
	}
	if code := claim(3); code != http.StatusOK {
		t.Errorf("protocol 3: %d", code)
	}
}
