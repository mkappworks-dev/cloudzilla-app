package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestWorkflowToken_MergeKeepsWorkflowFiles(t *testing.T) {
	e := newCIPushEnv(t)
	t.Cleanup(func() {
		if err := concurrency.Wait(context.Background()); err != nil {
			t.Error(err)
		}
	})
	const ci = ".cloudzilla/workflows/ci.yml"
	c := testutil.NewPushClient(t, e.r.git)
	main := c.Commit(e.r.mainTip, map[string]string{ci: pushedWorkflow}, "add ci")
	heads := map[string]plumbing.Hash{
		"plain":  c.Commit(main, map[string]string{"a.txt": "a\n"}, "plain"),
		"edits":  c.Commit(main, map[string]string{ci: pushedWorkflow + "# edited\n"}, "edit ci"),
		"action": c.Commit(main, map[string]string{".cloudzilla/actions/x/run.sh": "x\n"}, "add an action"),
		"behind": c.Commit(e.r.mainTip, map[string]string{"b.txt": "b\n"}, "branched before ci"),
	}
	heads["stacked"] = c.Commit(heads["edits"], map[string]string{"c.txt": "c\n"}, "on top")
	cmds := []*packp.Command{{Name: mainRef, Old: e.r.mainTip, New: main}}
	for name, sha := range heads {
		cmds = append(cmds, &packp.Command{Name: plumbing.NewBranchReferenceName(name), New: sha})
	}
	e.push(t, c, cmds...)
	if err := e.r.git.Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, mainRef)); err != nil {
		t.Fatal(err)
	}

	api := func(token, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/repos/"+e.r.owner.name+"/"+e.r.name+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		e.h.ServeHTTP(rr, req)
		return rr
	}
	pulls := map[string]int{}
	for _, p := range [][2]string{{"plain", "main"}, {"edits", "main"}, {"action", "main"}, {"behind", "main"}, {"stacked", "edits"}} {
		rr := api(e.r.owner.token, "POST", "/pulls", fmt.Sprintf(`{"title":%q,"head_branch":%q,"base_branch":%q}`, p[0], p[0], p[1]))
		var pr struct {
			Number int `json:"number"`
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &pr); err != nil || pr.Number == 0 {
			t.Fatalf("open %s = %d %s", p[0], rr.Code, rr.Body)
		}
		pulls[p[0]] = pr.Number
	}
	bot, _ := testutil.SeedWorkflowToken(t, e.db, testutil.WorkflowJobSeed{
		RepoID: e.r.id, SHA: main.String(), Permissions: map[string]string{"contents": "write", "pull-requests": "write"},
	})
	merge := func(token, name, strategy string) *httptest.ResponseRecorder {
		return api(token, "PATCH", fmt.Sprintf("/pulls/%d", pulls[name]), `{"state":"merged","merge_strategy":"`+strategy+`"}`)
	}

	const refusal = "can't merge a change to workflow and action files"
	for _, name := range []string{"edits", "action", "stacked"} {
		for _, strategy := range []string{"merge", "squash", "rebase"} {
			if rr := merge(bot, name, strategy); rr.Code != http.StatusUnprocessableEntity || !strings.Contains(rr.Body.String(), refusal) {
				t.Errorf("%s by %s = %d %s", name, strategy, rr.Code, rr.Body)
			}
		}
	}
	if tip, _ := e.r.git.Reference(mainRef, true); tip.Hash() != main {
		t.Fatalf("main moved to %s", tip.Hash())
	}
	if rr := api(bot, "PATCH", fmt.Sprintf("/pulls/%d", pulls["plain"]), `{"auto_merge":"enable","auto_merge_strategy":"merge"}`); rr.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(rr.Body.String(), "can't turn on auto-merge") {
		t.Errorf("auto-merge = %d %s", rr.Code, rr.Body)
	}
	for _, name := range []string{"plain", "behind"} {
		if rr := merge(bot, name, "merge"); rr.Code != http.StatusOK {
			t.Errorf("%s = %d %s", name, rr.Code, rr.Body)
		}
	}
	if rr := merge(e.r.owner.token, "edits", "merge"); rr.Code != http.StatusOK {
		t.Errorf("a person's merge = %d %s", rr.Code, rr.Body)
	}
}
