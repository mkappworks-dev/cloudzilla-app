package handler_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestMerge_ShutdownWaitsForItsPushRun(t *testing.T) {
	e := newCIPushEnv(t)
	c := testutil.NewPushClient(t, e.r.git)
	head := c.Commit(e.r.featureTip, map[string]string{".cloudzilla/workflows/ci.yml": pushedWorkflow}, "add ci")
	e.push(t, c, &packp.Command{Name: plumbing.NewBranchReferenceName("feature"), Old: e.r.featureTip, New: head})
	seedOpenPull(t, e.db, e.r.seededRepo)
	testutil.WaitForBackground(t)
	before := len(e.runs(t))

	// The push Runs of a merge start with the repository's schedules, so they stop here.
	lock, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Rollback()
	if _, err := lock.Exec(`LOCK TABLE workflow_schedules IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	if rr := requestAPIBody(e.h, http.MethodPatch, "/api/v1/repos"+e.r.path+"/pulls/1", e.r.owner.token, `{"state":"merged","merge_strategy":"merge"}`); rr.Code != http.StatusOK {
		t.Fatalf("merge: %d %s", rr.Code, rr.Body)
	}

	short, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := concurrency.Wait(short); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Wait = %v while the push Runs are still to be made, want a deadline error", err)
	}

	if err := lock.Rollback(); err != nil {
		t.Fatal(err)
	}
	long, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := concurrency.Wait(long); err != nil {
		t.Fatal(err)
	}
	if n := len(e.runs(t)); n != before+1 {
		t.Errorf("%d Runs after Wait, want %d", n, before+1)
	}
}
