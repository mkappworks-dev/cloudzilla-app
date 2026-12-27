package service_test

import (
	"fmt"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const skippedPaths = "Skipped: no matching paths"

func pathsWorkflow(event, filter string) string {
	return "on:\n  " + event + ":\n    " + filter + "\njobs:\n  test:\n    runs-on: linux\n    steps:\n      - run: make test\n"
}

func (e *ciEnv) move(ref string, old, sha plumbing.Hash) {
	e.t.Helper()
	e.svcs.WorkflowRun.OnPush(testCtx, e.repo, e.owner.id, []*packp.Command{{Name: plumbing.ReferenceName(ref), Old: old, New: sha}})
}

// CommitFile writes one file a commit, too slow for thousands.
func (e *ciEnv) commitMany(parent plumbing.Hash, files map[string]string) plumbing.Hash {
	e.t.Helper()
	dir, err := service.RepoDir(e.root, e.repo.OwnerName, e.repo.Name+".git")
	if err != nil {
		e.t.Fatal(err)
	}
	bare, err := gogit.PlainOpen(dir)
	if err != nil {
		e.t.Fatal(err)
	}
	st := memory.NewStorage()
	copyObjects(e.t, bare.Storer, st)
	sha := testutil.NewPushClientOn(e.t, bare, st).Commit(parent, files, "many")
	copyObjects(e.t, st, bare.Storer)
	return sha
}

func copyObjects(t *testing.T, from, to storer.EncodedObjectStorer) {
	t.Helper()
	iter, err := from.IterEncodedObjects(plumbing.AnyObject)
	if err != nil {
		t.Fatal(err)
	}
	if err := iter.ForEach(func(o plumbing.EncodedObject) error {
		_, err := to.SetEncodedObject(o)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *ciEnv) wantSkipped(sha plumbing.Hash, context string) {
	e.t.Helper()
	cs, ok := e.status(sha.String(), context)
	if !ok || cs.State != model.CommitStatusSuccess || cs.Description != skippedPaths || cs.RunID != nil || cs.TargetURL != "" {
		e.t.Errorf("status %s = %+v (found %v), want a skipped success with no run", context, cs, ok)
	}
}

func TestPathFilter_PushRunsOnlyWhenAChangedFileMatches(t *testing.T) {
	e := newCIEnv(t, nil)
	first := e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("push", "paths: ['api/**']")})
	docs := e.commit(e.repo, "main", map[string]string{"docs/a.md": "a"})
	e.move("refs/heads/main", first, docs)
	if n := len(e.runs()); n != 0 {
		t.Fatalf("a docs-only push made %d runs", n)
	}
	e.wantSkipped(docs, "ci/test")

	api := e.commit(e.repo, "main", map[string]string{"api/a.go": "a"})
	last := e.commit(e.repo, "main", map[string]string{"docs/b.md": "b"})
	e.move("refs/heads/main", docs, last)
	if run := e.onlyRun(); run.SHA != last.String() {
		t.Errorf("run at %s, want the tip %s", run.SHA, last)
	}

	e.move("refs/heads/main", last, api)
	if n := len(e.runs()); n != 1 {
		t.Errorf("a force-push back over a docs-only commit made a run (%d in all)", n)
	}
}

func TestPathFilter_NewBranchComparesWithTheDefaultBranch(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("push", "paths: ['api/**']")})
	e.commit(e.repo, "main", map[string]string{"api/a.go": "a"})
	for _, b := range []string{"docs", "api"} {
		if err := e.svcs.Code.CreateBranch(testCtx, service.FullViewOf(e.repo.OwnerName, e.repo.Name), b, "main"); err != nil {
			t.Fatal(err)
		}
	}
	e.commit(e.repo, "main", map[string]string{"api/later.go": "a"})
	docs := e.commit(e.repo, "docs", map[string]string{"docs/a.md": "a"})
	api := e.commit(e.repo, "api", map[string]string{"api/b.go": "b"})

	e.pushBranch("docs", docs, e.owner.id)
	e.pushBranch("api", api, e.owner.id)

	if run := e.onlyRun(); run.SHA != api.String() {
		t.Errorf("run at %s, want only the api branch's %s", run.SHA, api)
	}
	e.wantSkipped(docs, "ci/test")
}

func TestPathFilter_FirstPushOfTheDefaultBranchRuns(t *testing.T) {
	e := newCIEnv(t, nil)
	sha := e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("push", "paths: ['api/**']")})
	e.pushBranch("main", sha, e.owner.id)
	e.onlyRun()
}

func TestPathFilter_UnreadableOldTipRuns(t *testing.T) {
	e := newCIEnv(t, nil)
	sha := e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("push", "paths: ['api/**']")})
	e.move("refs/heads/main", plumbing.NewHash("1111111111111111111111111111111111111111"), sha)
	e.onlyRun()
}

func TestPathFilter_TagIgnoresIt(t *testing.T) {
	e := newCIEnv(t, nil)
	first := e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("push", "paths: ['api/**']")})
	docs := e.commit(e.repo, "main", map[string]string{"docs/a.md": "a"})
	e.move("refs/tags/v1", first, docs)
	e.onlyRun()
}

// The push skips and the pull request does not: the success must never reach the check, not even before its Run exists.
func TestPathFilter_PushSkipNeverPassesAnOpenPullRequestsCheck(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{ciPath: "on:\n  push:\n    paths: ['api/**']\n  pull_request:\n    paths: ['api/**']\n" +
		"jobs:\n  test:\n    runs-on: linux\n    steps:\n      - run: make test\n"})
	if err := e.svcs.Code.CreateBranch(testCtx, service.FullViewOf(e.repo.OwnerName, e.repo.Name), "api", "main"); err != nil {
		t.Fatal(err)
	}
	first := e.commit(e.repo, "api", map[string]string{"api/a.go": "a"})
	docs := e.commit(e.repo, "api", map[string]string{"docs/a.md": "a"})
	e.exec(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
		VALUES ($1, 100, $2, 't', 'open', 'api', 'main')`, e.repo.ID, e.owner.id)
	e.move("refs/heads/api", first, docs)

	run := e.onlyRun()
	cs, _ := e.status(docs.String(), "ci/test")
	if cs.State != model.CommitStatusPending || cs.RunID == nil || *cs.RunID != run.ID {
		t.Errorf("status = %+v, want the pending one of run %d", cs, run.ID)
	}
	if !cs.CreatedAt.Equal(cs.UpdatedAt) {
		t.Error("the check held another status first")
	}
}

func TestPathFilter_PullRequestSeesEveryFileItChanges(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("pull_request", "paths: ['api/**']")})
	for _, b := range []string{"api", "docs"} {
		if err := e.svcs.Code.CreateBranch(testCtx, service.FullViewOf(e.repo.OwnerName, e.repo.Name), b, "main"); err != nil {
			t.Fatal(err)
		}
	}
	e.commit(e.repo, "api", map[string]string{"api/a.go": "a"})
	api := e.commit(e.repo, "api", map[string]string{"docs/later.md": "b"})
	docs := e.commit(e.repo, "docs", map[string]string{"docs/a.md": "a"})
	e.commit(e.repo, "main", map[string]string{"api/main.go": "a"})

	for i, h := range []struct {
		branch string
		sha    plumbing.Hash
	}{{"api", api}, {"docs", docs}} {
		var id int64
		if err := e.db.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
			VALUES ($1, $2, $3, 't', 'open', $4, 'main') RETURNING id`, e.repo.ID, 100+i, e.owner.id, h.branch).Scan(&id); err != nil {
			t.Fatal(err)
		}
		e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, nil,
			&model.PullRequest{ID: id, Number: 100 + i, HeadBranch: h.branch, BaseBranch: "main", HeadSHA: h.sha.String()}, "synchronize", e.owner.id)
	}

	if run := e.onlyRun(); run.SHA != api.String() {
		t.Errorf("run at %s, want the api pull request's %s", run.SHA, api)
	}
	e.wantSkipped(docs, "ci/test")
}

func TestPathFilter_PastTheFileLimitRuns(t *testing.T) {
	e := newCIEnv(t, nil)
	first := e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("push", "paths: ['api/**']")})
	files := map[string]string{}
	for i := range 3001 {
		files[fmt.Sprintf("docs/%d.md", i)] = "x"
	}
	many := e.commitMany(first, files)
	e.move("refs/heads/main", first, many)
	e.onlyRun()
}

func TestPathFilter_SkippedRequiredCheckPasses(t *testing.T) {
	e := newCIEnv(t, nil)
	first := e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("push", "paths-ignore: ['docs/**']")})
	docs := e.commit(e.repo, "main", map[string]string{"docs/a.md": "a"})
	bp := &model.BranchProtection{RepoID: e.repo.ID, Pattern: "main", RequireStatusChecks: model.StringSlice{"ci/test"}}
	if err := e.svcs.BranchProtection.Create(testCtx, bp); err != nil {
		t.Fatal(err)
	}
	e.move("refs/heads/main", first, docs)
	if err := e.svcs.BranchProtection.CheckMerge(testCtx, e.repo.ID, &model.PullRequest{ID: -1, BaseBranch: "main"}, docs.String(), service.MergeBy{}); err != nil {
		t.Errorf("merge with a skipped required check: %v", err)
	}
}

// a.yml sorts before ci.yml and z.yml after it, so the owner runs on both sides of the skip.
func TestPathFilter_LeavesAContextAnotherRunOwns(t *testing.T) {
	for _, owner := range []string{"a.yml", "z.yml"} {
		t.Run(owner, func(t *testing.T) {
			e := newCIEnv(t, nil)
			e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("push", "paths: ['api/**']")})
			first := e.commit(e.repo, "main", map[string]string{service.WorkflowDir + "/" + owner: "on: push\njobs:\n  test:\n    runs-on: linux\n    steps:\n      - run: make\n"})
			docs := e.commit(e.repo, "main", map[string]string{"docs/a.md": "a"})
			e.move("refs/heads/main", first, docs)
			run := e.onlyRun()
			cs, _ := e.status(docs.String(), "ci/test")
			if cs.State != model.CommitStatusPending || cs.RunID == nil || *cs.RunID != run.ID {
				t.Errorf("status = %+v, want the pending one of run %d", cs, run.ID)
			}
		})
	}
}

func TestPathFilter_ForkCannotFilterItsOwnWorkflowAway(t *testing.T) {
	e := newForkCIEnv(t)
	e.waitForRuns(1)
	sneaky := e.commit(e.fork, "fix-x", map[string]string{ciPath: pathsWorkflow("pull_request", "paths: ['never/**']")})

	e.svcs.WorkflowRun.OnPush(testCtx, e.fork, e.forker.id, []*packp.Command{{Name: plumbing.NewBranchReferenceName("fix-x"), New: sneaky}})

	run := e.runs()[0]
	if run.SHA != sneaky.String() || run.Status != model.CIStatusWaiting {
		t.Errorf("latest run = %+v, want one waiting for approval at %s", run, sneaky)
	}
	if cs, _ := e.status(sneaky.String(), "ci/test"); cs.State != model.CommitStatusPending {
		t.Errorf("status = %+v, want pending", cs)
	}
}

func TestPathFilter_ForkCannotHideAChangedAction(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("pull_request", "paths: ['api/**']")})
	forker := e.user()
	fork, err := e.svcs.Repo.Fork(testCtx, e.repo.OwnerName, e.repo.Name, forker.id, forker.name, service.ForkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	head := e.commit(fork, "main", map[string]string{service.ActionDir + "/x/run.sh": "steal"})
	same, err := e.svcs.Code.SameWorkflowsAsBranch(testCtx, service.FullView(e.repo), "main", service.FullView(fork), head.String())
	if err != nil || same {
		t.Errorf("same = %t, %v; want a changed action script to count", same, err)
	}
}

func TestPathFilter_ForkCannotUseAFilterTheBaseBranchDropped(t *testing.T) {
	for _, dropped := range []bool{true, false} {
		t.Run(fmt.Sprintf("dropped %t", dropped), func(t *testing.T) {
			e := newCIEnv(t, nil)
			e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("pull_request", "paths: ['api/**']")})
			forker := e.user()
			fork, err := e.svcs.Repo.Fork(testCtx, e.repo.OwnerName, e.repo.Name, forker.id, forker.name, service.ForkOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if err := e.svcs.Code.CreateBranch(testCtx, service.FullViewOf(fork.OwnerName, fork.Name), "fix-x", "main"); err != nil {
				t.Fatal(err)
			}
			head := e.commit(fork, "fix-x", map[string]string{"docs/a.md": "a"})
			if dropped {
				e.commit(e.repo, "main", map[string]string{ciPath: pathsWorkflow("pull_request", "types: [opened, synchronize]")})
			}
			var id int64
			if err := e.db.QueryRow(`INSERT INTO pull_requests (repo_id, number, author_id, title, state, head_branch, base_branch)
				VALUES ($1, 100, $2, 't', 'open', 'fix-x', 'main') RETURNING id`, e.repo.ID, forker.id).Scan(&id); err != nil {
				t.Fatal(err)
			}

			e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, fork,
				&model.PullRequest{ID: id, Number: 100, HeadBranch: "fix-x", BaseBranch: "main", HeadSHA: head.String()}, "synchronize", forker.id)

			if !dropped {
				e.wantSkipped(head, "ci/test")
				return
			}
			if run := e.onlyRun(); run.Status != model.CIStatusWaiting {
				t.Errorf("run = %+v, want one waiting for approval", run)
			}
		})
	}
}
