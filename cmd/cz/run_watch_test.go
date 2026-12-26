package main

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// watchScript answers each poll with the next step and repeats the last one.
type watchScript struct {
	*repoHarness
	clock *testClock
	polls atomic.Int32
}

func newWatchScript(t *testing.T, steps ...func(http.ResponseWriter, *http.Request)) *watchScript {
	t.Helper()
	s := &watchScript{clock: &testClock{now: time.Date(2026, 12, 25, 10, 2, 0, 0, time.UTC)}}
	s.repoHarness = newRepoHarness(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET " + runsURL + "/128": func(w http.ResponseWriter, r *http.Request) {
			step := steps[min(int(s.polls.Add(1)), len(steps))-1]
			step(w, r)
		},
	})
	s.app.clock = s.clock
	s.app.stdoutTTY = true
	return s
}

func (s *watchScript) watch(args ...string) error {
	return s.run(append([]string{"run", "watch", "128", "-R", "ada/demo"}, args...)...)
}

func hangUp(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }

func limited(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Retry-After", "40")
	w.WriteHeader(http.StatusTooManyRequests)
}

const (
	runningJob  = `{"id":11,"name":"test","status":"running","started_at":"2026-12-25T10:00:00Z"}`
	timedJob    = `{"id":13,"name":"deploy","status":"waiting","message":"Waiting until 14:30 UTC","environment":"production"}`
	deployedJob = `{"id":13,"name":"deploy","status":"success","environment":"production","started_at":"2026-12-25T10:05:00Z","finished_at":"2026-12-25T10:05:30Z"}`
)

func step(status, more string) func(http.ResponseWriter, *http.Request) {
	return reply(200, runJSON(128, status, more))
}

func TestRunWatch_FollowsAHeldRunUntilItIsReleased(t *testing.T) {
	s := newWatchScript(t,
		step("queued", ""),
		step("running", jobsJSON(runningJob, heldJob)),
		step("running", jobsJSON(runningJob, heldJob)),
		step("waiting", `,"waiting_for":"environment"`+jobsJSON(passedJob, heldJob)),
		step("waiting", `,"waiting_for":"environment"`+jobsJSON(passedJob, timedJob)),
		step("success", jobsJSON(passedJob, deployedJob)),
	)
	if err := s.watch(); err != nil {
		t.Fatal(err)
	}
	url := s.api.URL + "/ada/demo/actions/runs/128\n"
	want := "Watching #128 CI\n" + url +
		"test  running\n" +
		"deploy  waiting: Waiting for review: production\nDecide in a browser: " + url +
		"test  success (1m5s)\n" +
		"deploy  waiting: Waiting until 14:30 UTC\nDecide in a browser: " + url +
		"deploy  success (30s)\n" +
		"#128 success\n"
	if got := s.out.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if want := []time.Duration{watchInterval, watchInterval, watchInterval, heldInterval, heldInterval}; !slices.Equal(s.clock.sleeps, want) {
		t.Errorf("pauses = %v, want %v", s.clock.sleeps, want)
	}
}

func TestRunWatch_ForkRunNeedsAnApproval(t *testing.T) {
	s := newWatchScript(t, step("waiting", `,"waiting_for":"fork_approval"`+jobsJSON(nextJob)), step("waiting", `,"waiting_for":"fork_approval"`+jobsJSON(nextJob)), step("cancelled", ""))
	err := s.watch()
	if err == nil || err.Error() != "run #128 was cancelled" || exitCode(err) != 1 {
		t.Errorf("err = %v", err)
	}
	if got := s.out.String(); strings.Count(got, "The run needs a writer's approval") != 1 || strings.Contains(got, "announce") {
		t.Errorf("out:\n%s", got)
	}
}

func TestRunWatch_ExitOnWait(t *testing.T) {
	s := newWatchScript(t, step("running", jobsJSON(runningJob, heldJob)), step("waiting", `,"waiting_for":"environment"`+jobsJSON(passedJob, heldJob)))
	err := s.watch("--exit-on-wait")
	if exitCode(err) != 2 || !strings.Contains(err.Error(), "deploy: Waiting for review: production") {
		t.Errorf("err = %v", err)
	}
	if s.polls.Load() != 2 {
		t.Errorf("%d polls; a held job must not end the watch while another one runs", s.polls.Load())
	}
}

func TestRunWatch_PipeGetsTheFinishedRunAsJSON(t *testing.T) {
	s := newWatchScript(t, step("running", jobsJSON(runningJob)), step("failure", `,"error":"no runner"`+jobsJSON(failedJob)))
	s.app.stdoutTTY = false
	err := s.watch()
	if err == nil || err.Error() != "run #128 failed" || exitCode(err) != 1 {
		t.Errorf("err = %v", err)
	}
	if got := s.out.String(); !strings.HasPrefix(got, `{"number":128`) || !strings.Contains(got, `"status":"failure"`) || strings.Count(got, "\n") != 1 {
		t.Errorf("stdout = %s", got)
	}
	if got := s.errOut.String(); !strings.Contains(got, "lint  failure: exit code 1 (9s)\nno runner\n#128 failure\n") {
		t.Errorf("stderr = %s", got)
	}
}

func TestRunWatch_SurvivesALimitAndDroppedConnections(t *testing.T) {
	s := newWatchScript(t, step("running", jobsJSON(runningJob)), limited, hangUp, reply(502, "<html>"), hangUp, hangUp, hangUp,
		step("running", jobsJSON(runningJob)), hangUp, step("success", jobsJSON(passedJob)))
	if err := s.watch(); err != nil {
		t.Fatal(err)
	}
	if s.clock.sleeps[1] != 40*time.Second {
		t.Errorf("pauses = %v, want the server's 40s after the 429", s.clock.sleeps)
	}

	s = newWatchScript(t, hangUp)
	if err := s.watch(); err == nil || !strings.Contains(err.Error(), "cannot reach") || s.polls.Load() != 1+watchRetries {
		t.Errorf("after %d polls: %v", s.polls.Load(), err)
	}
	s = newWatchScript(t, reply(404, `{"error":"not found"}`))
	if err := s.watch(); err == nil || !strings.Contains(err.Error(), "not found") || s.polls.Load() != 1 {
		t.Errorf("after %d polls: %v", s.polls.Load(), err)
	}
}

func TestRunWatch_FollowsARerun(t *testing.T) {
	again := func(status, more string) func(http.ResponseWriter, *http.Request) {
		return reply(200, strings.Replace(runJSON(128, status, more), `"attempt":1`, `"attempt":2`, 1))
	}
	s := newWatchScript(t, step("running", jobsJSON(failedJob, runningJob)), again("running", jobsJSON(strings.Replace(runningJob, "11", "21", 1))), again("success", jobsJSON(strings.Replace(passedJob, "11", "21", 1))))
	if err := s.watch(); err != nil {
		t.Fatal(err)
	}
	if got := s.out.String(); !strings.HasSuffix(got, "Attempt 2\ntest  running\ntest  success (1m5s)\n#128 success\n") {
		t.Errorf("out:\n%s", got)
	}
}

func TestRunWatch_InterruptLeavesTheRunAlone(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	s := newWatchScript(t, func(w http.ResponseWriter, r *http.Request) {
		cancel()
		step("running", "")(w, r)
	})
	err := s.runCtx(ctx, "run", "watch", "128", "-R", "ada/demo")
	if err == nil || err.Error() != "stopped watching; run #128 goes on" || exitCode(err) != exitInterrupted {
		t.Errorf("err = %v", err)
	}
	if s.polls.Load() != 1 || len(s.reqs) != 1 {
		t.Errorf("requests = %v", s.reqs)
	}
}
