package service_test

import (
	"errors"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// armedForkEnv is a pull request from a fork with auto-merge on, whose check hasn't passed yet.
type armedForkEnv struct{ *forkCIEnv }

func newArmedForkEnv(t *testing.T) *armedForkEnv {
	t.Helper()
	e := &armedForkEnv{newForkCIEnv(t)}
	e.waitForRuns(1)
	e.exec(`INSERT INTO branch_protections (repo_id, pattern, require_status_checks) VALUES ($1, 'main', '{ci/test}')`, e.repo.ID)
	if err := e.arm(e.forkSHA.String()); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *armedForkEnv) arm(seen string) error {
	return e.svcs.Pull.EnableAutoMerge(testCtx, e.repo.OwnerName, e.repo.Name, e.pull.Number, e.owner.id, "squash", nil, seen)
}

func (e *armedForkEnv) commitFork(file string) service.RefUpdate {
	e.t.Helper()
	old := e.svcs.Code.RefHash(testCtx, service.FullView(e.fork), "refs/heads/fix-x")
	return service.RefUpdate{Branch: "fix-x", Old: plumbing.NewHash(old), New: e.commit(e.fork, "fix-x", map[string]string{file: file})}
}

func (e *armedForkEnv) pushed(by ciUser, upd service.RefUpdate) {
	e.t.Helper()
	e.svcs.Push.AfterWebCommit(testCtx, e.fork, service.CloseActor{UserID: by.id, Username: by.name}, upd)
	testutil.WaitForBackground(e.t)
}

func (e *armedForkEnv) checksPass(sha string) {
	e.t.Helper()
	e.passed(sha)
	e.svcs.Merge.ChecksChanged(e.repo.OwnerName, e.repo.Name, sha, false)
	testutil.WaitForBackground(e.t)
}

func (e *armedForkEnv) now() *model.PullRequest {
	e.t.Helper()
	pr, err := e.svcs.Pull.GetByID(testCtx, e.pull.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	return pr
}

func (e *armedForkEnv) wantOff(detail string) {
	e.t.Helper()
	if pr := e.now(); pr.AutoMergeEnabled || pr.State != model.PRStateOpen {
		e.t.Errorf("auto-merge on = %v, state = %s; want it off and open", pr.AutoMergeEnabled, pr.State)
	}
	evs, err := e.svcs.PullEvent.ListByPull(testCtx, e.pull.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	var details []string
	for _, ev := range evs {
		if ev.Type == model.PullEventAutoMergeDisabled {
			details = append(details, ev.Detail)
		}
	}
	if len(details) != 1 || details[0] != detail {
		e.t.Errorf("events = %q, want one %q", details, detail)
	}
	var told int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE user_id = $1 AND type = 'auto_merge_disabled'`, e.owner.id).Scan(&told); err != nil || told != 1 {
		e.t.Errorf("notifications = %d, %v; want one", told, err)
	}
}

func TestAutoMerge_APushWithoutWriteAccessTurnsItOff(t *testing.T) {
	e := newArmedForkEnv(t)
	upd := e.commitFork("later.txt")
	e.pushed(e.forker, upd)
	e.wantOff(model.AutoMergeOffNewCommits)
	e.checksPass(upd.New.String())
	e.wantOff(model.AutoMergeOffNewCommits)
}

func TestAutoMerge_AWritersPushToAForkKeepsItOn(t *testing.T) {
	e := newArmedForkEnv(t)
	first, second := e.commitFork("one.txt"), e.commitFork("two.txt")
	e.pushed(e.owner, first)
	if !e.now().AutoMergeEnabled {
		t.Fatal("off after the first of two pushes")
	}
	e.pushed(e.owner, second)
	e.checksPass(second.New.String())
	if pr := e.now(); pr.State != model.PRStateMerged {
		t.Errorf("state = %s, auto-merge on = %v; want it merged", pr.State, pr.AutoMergeEnabled)
	}
}

func TestAutoMerge_AWritersPushVouchesForNoCommitBelowIt(t *testing.T) {
	e := newArmedForkEnv(t)
	theirs, ours := e.commitFork("theirs.txt"), e.commitFork("ours.txt")
	e.pushed(e.owner, ours)
	e.pushed(e.forker, theirs)
	e.wantOff(model.AutoMergeOffNewCommits)
}

func TestAutoMerge_CommitsPushedWhileItWasClosedTurnItOff(t *testing.T) {
	e := newArmedForkEnv(t)
	set := func(state model.PRState) {
		if _, err := e.svcs.Pull.SetState(testCtx, e.repo.OwnerName, e.repo.Name, e.pull.Number, state, e.owner.id); err != nil {
			t.Fatal(err)
		}
		testutil.WaitForBackground(t)
	}
	set(model.PRStateClosed)
	e.pushed(e.forker, e.commitFork("later.txt"))
	set(model.PRStateOpen)
	e.wantOff(model.AutoMergeOffNewCommits)
}

func TestAutoMerge_MergesOnlyTheCommitItWasTurnedOnFor(t *testing.T) {
	e := newArmedForkEnv(t)
	// As when the server stops between moving the head and turning auto-merge off.
	upd := e.commitFork("later.txt")
	tip, err := e.svcs.Code.CopyPullHead(testCtx, e.fork, "fix-x", e.repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.Code.SetPullHeadRef(testCtx, service.FullView(e.repo), e.pull.Number, tip); err != nil {
		t.Fatal(err)
	}
	e.checksPass(upd.New.String())
	if pr := e.now(); !pr.AutoMergeEnabled || pr.State != model.PRStateOpen {
		t.Errorf("before the head is recorded: on = %v, state = %s", pr.AutoMergeEnabled, pr.State)
	}
	e.exec(`UPDATE pull_requests SET head_sha = $2 WHERE id = $1`, e.pull.ID, tip.String())
	e.checksPass(upd.New.String())
	e.wantOff(model.AutoMergeOffNewCommits)
}

func TestAutoMerge_TheQueueTakesOnlyTheCommitItWasTurnedOnFor(t *testing.T) {
	for _, writer := range []bool{true, false} {
		e := newArmedForkEnv(t)
		e.exec(`UPDATE branch_protections SET merge_queue = TRUE WHERE repo_id = $1`, e.repo.ID)
		e.commit(e.repo, "main", map[string]string{"later.txt": "later"})
		upd, by := e.commitFork("b.txt"), e.forker
		if writer {
			by = e.owner
		}
		e.pushed(by, upd)
		e.checksPass(upd.New.String())
		if joined := e.entryOf(e.pull) != nil; joined != writer {
			t.Errorf("pushed by a writer = %v: queued = %v", writer, joined)
		}
	}
}

func TestAutoMerge_IsTurnedOnForTheCommitThatThePageShowed(t *testing.T) {
	e := newArmedForkEnv(t)
	e.pushed(e.forker, e.commitFork("later.txt"))
	if err := e.arm(e.forkSHA.String()); err == nil || e.now().AutoMergeEnabled {
		t.Errorf("err = %v, on = %v; want a refusal", err, e.now().AutoMergeEnabled)
	}
	if err := e.arm(""); !errors.Is(err, service.ErrHeadUnseen) || e.now().AutoMergeEnabled {
		t.Errorf("without a commit: err = %v, on = %v; want ErrHeadUnseen", err, e.now().AutoMergeEnabled)
	}
	if err := e.arm(e.now().HeadSHA); err != nil || !e.now().AutoMergeEnabled {
		t.Errorf("err = %v, on = %v", err, e.now().AutoMergeEnabled)
	}
}
