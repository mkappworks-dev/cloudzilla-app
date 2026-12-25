package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

const runsURL = "/api/v1/repos/ada/demo/actions/runs"

func runJSON(number int, status, more string) string {
	return fmt.Sprintf(`{"number":%d,"workflow_path":".cloudzilla/workflows/ci.yml","workflow_name":"CI","event":"push","ref":"main","sha":"0123456789abcdef","status":%q,"attempt":1,"created_at":"2026-12-25T10:00:00Z"%s}`,
		number, status, more)
}

func jobsJSON(jobs ...string) string { return `,"jobs":[` + strings.Join(jobs, ",") + `]` }

const (
	passedJob = `{"id":11,"name":"test","status":"success","started_at":"2026-12-25T10:00:00Z","finished_at":"2026-12-25T10:01:05Z"}`
	failedJob = `{"id":12,"name":"lint","status":"failure","message":"exit code 1","started_at":"2026-12-25T10:00:00Z","finished_at":"2026-12-25T10:00:09Z"}`
	heldJob   = `{"id":13,"name":"deploy","status":"waiting","message":"Waiting for review: production","environment":"production"}`
	nextJob   = `{"id":14,"name":"announce","status":"waiting"}`
)

func TestRunList_PagesUpToTheLimitAndPassesFilters(t *testing.T) {
	var queries []string
	h := newRepoHarness(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET " + runsURL: func(w http.ResponseWriter, r *http.Request) {
			queries = append(queries, r.URL.RawQuery)
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			var runs []string
			// Run 151 is on both pages, as when one is created between the two requests.
			for n := 250 - (page-1)*99; n > 250-(page-1)*99-100; n-- {
				runs = append(runs, runJSON(n, "success", ""))
			}
			_, _ = fmt.Fprintf(w, `{"runs":[%s],"has_more":true}`, strings.Join(runs, ","))
		},
	})
	if err := h.run("run", "list", "-R", "ada/demo", "--limit", "150", "--workflow", "ci.yml", "--branch", "a/b", "--status", "success", "--event", "manual"); err != nil {
		t.Fatal(err)
	}
	var got []struct{ Number int }
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || len(got) != 150 {
		t.Fatalf("%d runs (%v)", len(got), err)
	}
	for i, r := range got {
		if r.Number != 250-i {
			t.Fatalf("run %d is #%d, want #%d", i, r.Number, 250-i)
		}
	}
	want := "branch=a%2Fb&event=manual&page=2&per_page=100&status=success&workflow=.cloudzilla%2Fworkflows%2Fci.yml"
	if len(queries) != 2 || queries[1] != want {
		t.Errorf("queries = %q", queries)
	}
	if err := h.run("run", "list", "-R", "ada/demo", "--limit", "0"); err == nil {
		t.Error("--limit 0 was accepted")
	}
}

func TestRunList_NamesAHeldJobOfARunningRun(t *testing.T) {
	h := newRepoHarness(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET " + runsURL:        reply(200, `{"runs":[`+runJSON(3, "running", "")+`],"has_more":false}`),
		"GET " + runsURL + "/3": reply(200, runJSON(3, "running", jobsJSON(passedJob, heldJob))),
	})
	h.app.stdoutTTY = true
	if err := h.run("run", "list", "-R", "ada/demo"); err != nil {
		t.Fatal(err)
	}
	if out := h.out.String(); !strings.Contains(out, "#3: deploy: Waiting for review: production\nDecide in a browser: ") {
		t.Errorf("output:\n%s", out)
	}
}

func TestRunView_JobNarrowsTheJSON(t *testing.T) {
	h := newRepoHarness(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET " + runsURL + "/3": reply(200, runJSON(3, "running", jobsJSON(passedJob, heldJob))),
	})
	if err := h.run("run", "view", "3", "-R", "ada/demo", "--job", "deploy"); err != nil {
		t.Fatal(err)
	}
	var got struct{ ID int }
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || got.ID != 13 {
		t.Errorf("err = %v, output = %s", err, h.out)
	}
}

func TestRunList_NamesWhatAWaitingRunWaitsFor(t *testing.T) {
	h := newRepoHarness(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET " + runsURL: reply(200, `{"runs":[`+runJSON(3, "waiting", `,"waiting_for":"environment"`)+`,`+runJSON(2, "waiting", `,"waiting_for":"fork_approval"`)+`,`+runJSON(1, "success", "")+`],"has_more":false}`),
	})
	h.app.stdoutTTY = true
	if err := h.run("run", "list", "-R", "ada/demo"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	for _, want := range []string{
		"#1      success",
		"#3: waiting at an environment\nDecide in a browser: " + h.api.URL + "/ada/demo/actions/runs/3\n",
		"#2: needs a writer's approval, because the pull request comes from a fork\nDecide in a browser: " + h.api.URL + "/ada/demo/actions/runs/2\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "runs/1\n") {
		t.Errorf("a finished run waits:\n%s", out)
	}
}

func TestRunView_ShowsAHeldJobWhileOthersRun(t *testing.T) {
	h := newRepoHarness(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET " + runsURL + "/128": reply(200, runJSON(128, "running", jobsJSON(passedJob, failedJob, heldJob, nextJob))),
	})
	h.app.stdoutTTY = true
	if err := h.run("run", "view", "#128", "-R", "ada/demo"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	for _, want := range []string{
		"#128 CI\nrunning · push on main at 0123456\n" + h.api.URL + "/ada/demo/actions/runs/128\n",
		"test      success  1m5s", "lint      failure  9s", "exit code 1",
		"\ndeploy: Waiting for review: production\nDecide in a browser: " + h.api.URL + "/ada/demo/actions/runs/128\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "announce: ") {
		t.Errorf("a job that waits for another one is shown as held:\n%s", out)
	}
	if err := h.run("run", "view", "128", "-R", "ada/demo", "--job", "nope"); err == nil || !strings.Contains(err.Error(), `no job "nope"; it has: test, lint, deploy, announce`) {
		t.Errorf("err = %v", err)
	}
	if err := h.run("run", "view", "x", "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), "not a run number") {
		t.Errorf("err = %v", err)
	}
}

// logRoute serves a log of total lines the way the server pages it.
func logRoute(total int, line func(n int) string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		lines := []string{}
		for n := offset; n < min(total, offset+min(limit, 5000)); n++ {
			lines = append(lines, line(n))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"offset": offset, "next_offset": offset + len(lines), "total_lines": total, "lines": lines})
	}
}

func TestRunView_LogsArePlainTextInAPipe(t *testing.T) {
	h := newRepoHarness(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET " + runsURL + "/128":              reply(200, runJSON(128, "failure", jobsJSON(passedJob, failedJob))),
		"GET " + runsURL + "/128/jobs/11/logs": logRoute(12001, func(n int) string { return "line " + strconv.Itoa(n) }),
		"GET " + runsURL + "/128/jobs/12/logs": logRoute(2, func(n int) string { return "\x1b[31m10%\r\x1b[31mbad " + strconv.Itoa(n) + "\x1b[0m\r" }),
	})
	if err := h.run("run", "view", "128", "-R", "ada/demo", "--log-failed"); err != nil {
		t.Fatal(err)
	}
	if got := h.out.String(); got != "bad 0\nbad 1\n" {
		t.Errorf("--log-failed = %q", got)
	}
	if err := h.run("run", "view", "128", "-R", "ada/demo", "--log", "--job", "11"); err != nil {
		t.Fatal(err)
	}
	if got := h.out.String(); strings.Count(got, "\n") != 12001 || !strings.HasSuffix(got, "line 11999\nline 12000\n") {
		t.Errorf("--log has %d lines, ending %q", strings.Count(got, "\n"), got[max(len(got)-30, 0):])
	}
	if err := h.run("run", "view", "128", "-R", "ada/demo", "--log"); err != nil {
		t.Fatal(err)
	}
	if got := h.out.String(); !strings.HasPrefix(got, "==> test (success) <==\nline 0\n") || !strings.Contains(got, "\n\n==> lint (failure) <==\nbad 0\n") {
		t.Errorf("--log = %q…", got[:60])
	}
	if err := h.run("run", "view", "128", "-R", "ada/demo", "--log-failed", "--json"); err != nil {
		t.Fatal(err)
	}
	var logs []jobLog
	if err := json.Unmarshal(h.out.Bytes(), &logs); err != nil || len(logs) != 1 || logs[0].Name != "lint" || len(logs[0].Lines) != 2 || !strings.HasPrefix(logs[0].Lines[0], "\x1b[31m") {
		t.Errorf("JSON = %s (%v)", h.out, err)
	}
}

func TestRunView_SaysWhenALogIsNoLongerStored(t *testing.T) {
	h := newRepoHarness(t, map[string]func(http.ResponseWriter, *http.Request){
		"GET " + runsURL + "/128":              reply(200, runJSON(128, "success", jobsJSON(passedJob))),
		"GET " + runsURL + "/128/jobs/11/logs": reply(200, `{"offset":0,"next_offset":0,"total_lines":40,"lines":[]}`),
	})
	if err := h.run("run", "view", "128", "-R", "ada/demo", "--log"); err == nil || !strings.Contains(err.Error(), "no longer keeps those from 1 on") {
		t.Errorf("err = %v", err)
	}
	if err := h.run("run", "view", "128", "-R", "ada/demo", "--log-failed"); err != nil || h.out.Len() != 0 || !strings.Contains(h.errOut.String(), "No logs") {
		t.Errorf("no failed job: %q %q (%v)", h.out, h.errOut, err)
	}
}

func TestRunRerunAndCancel(t *testing.T) {
	routes := map[string]func(http.ResponseWriter, *http.Request){
		"POST " + runsURL + "/128/rerun":  reply(200, strings.Replace(runJSON(128, "queued", ""), `"attempt":1`, `"attempt":2`, 1)),
		"POST " + runsURL + "/128/cancel": reply(200, runJSON(128, "cancelled", "")),
		"POST " + runsURL + "/129/cancel": reply(409, `{"error":"run has already finished"}`),
		"POST " + runsURL + "/130/rerun": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="repo:write"`)
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":"insufficient_scope"}`)
		},
	}
	h := newRepoHarness(t, routes)
	h.app.stdoutTTY = true
	if err := h.run("run", "rerun", "128", "-R", "ada/demo", "--failed"); err != nil {
		t.Fatal(err)
	}
	if got := h.bodies[0]; got != `{"failed_only":true}` {
		t.Errorf("body = %s", got)
	}
	if got := h.out.String(); !strings.Contains(got, "attempt 2") || !strings.Contains(got, "`cz run watch 128 -R ada/demo`") {
		t.Errorf("out = %s", got)
	}
	if err := h.run("run", "cancel", "128", "-R", "ada/demo"); err != nil || h.out.String() != "Cancelled #128\n" {
		t.Errorf("cancel: %q (%v)", h.out, err)
	}
	if err := h.run("run", "cancel", "129", "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), "run has already finished") {
		t.Errorf("err = %v", err)
	}
	if err := h.run("run", "rerun", "130", "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), `lacks scope "repo:write"`) {
		t.Errorf("err = %v", err)
	}
}
