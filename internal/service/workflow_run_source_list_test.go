package service_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestSourcesFor_MarksWhatAForkChanges(t *testing.T) {
	e := newCIEnv(t, nil)
	tools := e.ownedRepo(e.owner)
	e.commit(tools, "main", map[string]string{"action.yml": echoAction})
	action := func(name string) map[string]string {
		return map[string]string{".cloudzilla/actions/" + name + "/action.yml": actionThatRuns("sh $GITHUB_ACTION_PATH/x.sh"), ".cloudzilla/actions/" + name + "/x.sh": "echo 1"}
	}
	e.commit(e.repo, "main", action("same"))
	e.commit(e.repo, "main", action("scripted"))
	e.commit(e.repo, "main", map[string]string{ciPath: "on: pull_request\njobs:\n  test:\n    runs-on: linux\n    steps:\n" +
		"      - uses: ./.cloudzilla/actions/same\n      - uses: ./.cloudzilla/actions/scripted\n      - uses: " + tools.OwnerName + "/" + tools.Name + "@main\n"})
	forker := e.user()
	fork, err := e.svcs.Repo.Fork(testCtx, e.repo.OwnerName, e.repo.Name, forker.id, forker.name, service.ForkOptions{})
	e.must(err)
	e.must(e.svcs.Code.CreateBranch(testCtx, fork.OwnerName, fork.Name, "fix", "main"))
	e.commit(fork, "fix", map[string]string{".cloudzilla/actions/scripted/x.sh": "echo 2"})
	_, err = e.svcs.Pull.CreateFromHead(testCtx, e.repo.OwnerName, e.repo.Name, fork.OwnerName+"/"+fork.Name, forker.id, "Fix", "", "fix", "main", false, nil)
	e.must(err)

	run := e.waitRun(1, "settled", settled)
	list, err := e.svcs.WorkflowRun.SourcesFor(testCtx, e.repo, &run, &forker.id)
	e.must(err)
	if len(list.Sources) != 3 || list.WorkflowChanged || list.Sources[0].Changed || !list.Sources[1].Changed || list.Sources[2].Changed || list.Sources[2].Repo == nil {
		t.Errorf("list = %+v, run %s %q", list, run.Status, run.Error)
	}
	e.setPrivate(tools, true)
	if list, err = e.svcs.WorkflowRun.SourcesFor(testCtx, e.repo, &run, &forker.id); err != nil || list.Sources[2].Repo != nil || list.Sources[2].Written == "" {
		t.Errorf("a private source for someone who can't read it: %+v, %v", list, err)
	}
}
