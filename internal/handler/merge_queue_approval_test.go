package handler_test

import (
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/router"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// newApprovalFixture has a Workflow for the queue, and heads of the given branches that need an approval before it runs.
func newApprovalFixture(t *testing.T, branches ...string) *queueFixture {
	t.Helper()
	f := newQueueFixture(t)
	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "http://localhost:8080"},
		Auth:   config.AuthConfig{JWTSecret: testJWTSecret, JWTExpiry: 24 * time.Hour, CookieName: testCookieName},
		Git:    config.GitConfig{ReposRoot: f.root},
		CI:     config.DefaultCI(),
	}
	var err error
	if f.api, err = router.New(service.New(store.New(f.db), cfg), cfg, fstest.MapFS{}); err != nil {
		t.Fatal(err)
	}
	f.commit(t, "main", ".cloudzilla/workflows/queue.yml", "on: merge_group\njobs:\n  test:\n    runs-on: linux\n    steps:\n      - run: make test\n")
	for _, b := range []string{"a", "b", "c"} {
		f.status(t, b)
	}
	for _, b := range branches {
		testutil.Exec(t, f.db, `INSERT INTO maintainer_commits (repo_id, sha) VALUES ($1, $2)`, f.id, branchHash(t, f.git, b).String())
	}
	t.Cleanup(func() { testutil.WaitForBackground(t) })
	return f
}

func TestMergeQueue_ARequestApprovesOnlyTheCommitsItNames(t *testing.T) {
	f := newApprovalFixture(t, "a")
	a, b := branchHash(t, f.git, "a").String(), branchHash(t, f.git, "b").String()
	path := "/api/v1/repos" + f.path + "/pulls/2/queue"
	for _, tc := range []struct {
		names, body string
		want        int
	}{
		{"no commit", `{}`, http.StatusUnprocessableEntity},
		{"the top one", `{"head_sha":"` + b + `"}`, http.StatusUnprocessableEntity},
		{"both", `{"head_sha":"` + b + `","stack_head_shas":["` + a + `"]}`, http.StatusCreated},
	} {
		rr := requestAPIBody(f.api, http.MethodPost, path, f.owner.token, tc.body)
		if rr.Code != tc.want || rr.Code != http.StatusCreated && !strings.Contains(rr.Body.String(), "must approve a Run") {
			t.Errorf("naming %s: %d %s", tc.names, rr.Code, rr.Body)
		}
	}
}

func TestMergeQueue_NamingTheHeadIsEnoughWhereNothingNeedsAnApproval(t *testing.T) {
	f := newApprovalFixture(t)
	rr := requestAPIBody(f.api, http.MethodPost, "/api/v1/repos"+f.path+"/pulls/2/queue", f.owner.token, `{"head_sha":"`+branchHash(t, f.git, "b").String()+`"}`)
	if rr.Code != http.StatusCreated {
		t.Errorf("got %d %s", rr.Code, rr.Body)
	}
}
