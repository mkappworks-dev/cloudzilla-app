package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestWorkflowRun(t *testing.T) {
	const dispatch = "POST /api/v1/repos/ada/demo/actions/dispatch"
	routes := map[string]func(http.ResponseWriter, *http.Request){
		"GET /api/v1/repos/ada/demo": reply(200, repoJSON),
		dispatch:                     reply(201, runJSON(9, "queued", "")),
	}
	h := newRepoHarness(t, routes)
	h.app.stdoutTTY = true
	if err := h.run("workflow", "run", ".cloudzilla/workflows/deploy.yml", "-R", "ada/demo", "-f", "version=007", "-f", "dry_run=true", "-f", "note=a=b", "-f", "empty="); err != nil {
		t.Fatal(err)
	}
	if got, want := h.bodies[1], `{"inputs":{"dry_run":"true","empty":"","note":"a=b","version":"007"},"ref":"main","workflow":"deploy.yml"}`; got != want {
		t.Errorf("body = %s, want %s", got, want)
	}
	if got := h.out.String(); !strings.HasPrefix(got, "Started #9 CI on main\n"+h.api.URL+"/ada/demo/actions/runs/9\n") || !strings.Contains(got, "`cz run watch 9 -R ada/demo`") {
		t.Errorf("out = %s", got)
	}

	if err := h.run("workflow", "run", "deploy.yml", "-R", "ada/demo", "--ref", "v1.2"); err != nil || !strings.Contains(h.bodies[len(h.bodies)-1], `"ref":"v1.2"`) || len(h.reqs) != 3 {
		t.Errorf("--ref: %v %v", h.reqs, err)
	}
	for _, bad := range [][]string{{"-f", "version"}, {"-f", "=1"}, {"-f", "a=1", "-f", "a=2"}} {
		if err := h.run(append([]string{"workflow", "run", "deploy.yml", "-R", "ada/demo"}, bad...)...); err == nil || len(h.reqs) != 3 {
			t.Errorf("%v: err = %v, requests %v", bad, err, h.reqs)
		}
	}

	for _, reason := range []string{"version is required; count must be a number", "you can only dispatch a branch or a tag, by its short name"} {
		routes[dispatch] = reply(422, `{"error":"`+reason+`","inputs":{"version":"version is required"}}`)
		if err := h.run("workflow", "run", "deploy.yml", "-R", "ada/demo"); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("err = %v, want %q", err, reason)
		}
	}
}
