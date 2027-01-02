package service_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// oldPull skips what PullService checks, as a pull request from an older version did.
func (e *ciEnv) oldPull(repo *model.Repository, author ciUser, head string, sha plumbing.Hash) *model.PullRequest {
	e.t.Helper()
	pr := &model.PullRequest{RepoID: repo.ID, AuthorID: author.id, Title: "old", State: model.PRStateOpen, HeadBranch: head, HeadSHA: sha.String(), BaseBranch: "main"}
	if err := store.NewPullStore(e.db).Create(testCtx, pr); err != nil {
		e.t.Fatal(err)
	}
	return pr
}

func (e *ciEnv) removeRef(name string) {
	e.t.Helper()
	if err := e.git(e.repo).Storer.RemoveReference(plumbing.ReferenceName(name)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *ciEnv) runOf(pr *model.PullRequest) *model.WorkflowRun {
	e.t.Helper()
	testutil.WaitForBackground(e.t)
	for _, r := range e.runs() {
		if r.PullRequestID != nil && *r.PullRequestID == pr.ID {
			return &r
		}
	}
	return nil
}

func TestPullCreate_HeadAndBaseMustBeBranches(t *testing.T) {
	e := newForkCIEnv(t)
	sha := e.forkSHA.String()
	e.setRef(e.repo, "refs/tags/v1", e.forkSHA)
	e.setRef(e.repo, "refs/heads/refs/pull/1/head", e.forkSHA)
	e.setRef(e.repo, "refs/heads/"+sha, e.forkSHA)
	e.setRef(e.repo, "refs/heads/"+sha+"-x", e.forkSHA)
	e.setRef(e.repo, "refs/heads/own", e.forkSHA)
	e.setRef(e.repo, "refs/heads/secret", e.forkSHA)
	e.exec(`WITH l AS (INSERT INTO invite_lists (repo_id, created_by) VALUES ($1, $2) RETURNING id)
	        INSERT INTO private_branches (repo_id, name, list_id) SELECT $1, 'secret', id FROM l`, e.repo.ID, e.owner.id)
	e.exec(`UPDATE repositories SET private_refs_since = NOW() WHERE id = $1`, e.repo.ID)
	open := func(head, base string) error {
		_, err := e.svcs.Pull.Create(testCtx, e.repo.OwnerName, e.repo.Name, e.forker.id, "x", "", head, base, false, nil)
		return err
	}

	for _, strict := range []bool{true, false} {
		names := []string{"", "missing", "refs/pull/1/head", "refs/PULL/1/head", "refs/heads/own", "refs/tags/v1", "heads/own", "tags/v1", "v1",
			sha, sha + "-x", strings.ToUpper(sha), sha[:12], "HEAD", "../pull/1/head", "../heads/own", "./own", "own/", "own/sub", "own~0", "own^{commit}"}
		if strict {
			names = append(names, "secret")
		} else {
			e.exec(`DELETE FROM private_branches WHERE repo_id = $1`, e.repo.ID)
			e.exec(`UPDATE repositories SET private_refs_since = NULL WHERE id = $1`, e.repo.ID)
		}
		for _, name := range names {
			if err := open(name, "main"); err != service.ErrPullHeadBranchMissing { //nolint:errorlint // A wrapped one could tell a hidden branch from a missing one.
				t.Errorf("head %q (private branches %t) = %v", name, strict, err)
			}
			if err := open("own", name); err != service.ErrPullBaseBranchMissing { //nolint:errorlint // As above.
				t.Errorf("base %q (private branches %t) = %v", name, strict, err)
			}
		}
	}
	if err := open("own", "main"); err != nil {
		t.Errorf("a branch = %v", err)
	}
	testutil.WaitForBackground(t)
}

func TestPullRun_SecretsOnlyAtTheTipOfItsBranch(t *testing.T) {
	for name, tc := range map[string]struct {
		head    string
		prepare func(e *forkCIEnv)
		trusted bool
	}{
		"the tip":            {"own", func(*forkCIEnv) {}, true},
		"deleted in between": {"own", func(e *forkCIEnv) { e.removeRef("refs/heads/own") }, false},
		"moved in between":   {"own", func(e *forkCIEnv) { e.commit(e.repo, "own", map[string]string{"b.txt": "b"}) }, false},
		"deleted, and a tag has it": {"own", func(e *forkCIEnv) {
			e.removeRef("refs/heads/own")
			e.setRef(e.repo, "refs/tags/own", e.forkSHA)
		}, false},
		"a pull request's ref":         {"refs/pull/1/head", func(*forkCIEnv) {}, false},
		"a commit":                     {"", func(*forkCIEnv) {}, false},
		"a commit that names a branch": {"", func(e *forkCIEnv) { e.setRef(e.repo, "refs/heads/"+e.forkSHA.String(), e.forkSHA) }, false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newForkCIEnv(t)
			e.setRef(e.repo, "refs/heads/own", e.forkSHA)
			if tc.head == "" {
				tc.head = e.forkSHA.String()
			}
			pr := e.oldPull(e.repo, e.forker, tc.head, e.forkSHA)
			tc.prepare(e)

			e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, nil, pr, "opened", e.forker.id)

			run := e.runOf(pr)
			if run == nil {
				t.Fatal("no Run")
			}
			if run.NoSecrets == tc.trusted || (run.Status == model.CIStatusQueued) != tc.trusted {
				t.Errorf("run is %s, without secrets = %t; want trusted = %t", run.Status, run.NoSecrets, tc.trusted)
			}
		})
	}
}

func TestPullRun_APushedBranchKeepsItsSecrets(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	old := e.commit(e.repo, "own", map[string]string{ciPath: forkPullWorkflow})
	pr := e.oldPull(e.repo, e.owner, "own", old)
	next := e.commit(e.repo, "own", map[string]string{"b.txt": "b"})
	e.svcs.WorkflowRun.OnPush(testCtx, e.repo, e.owner.id, []*packp.Command{{Name: plumbing.NewBranchReferenceName("own"), Old: old, New: next}})
	if run := e.runOf(pr); run == nil || run.SHA != next.String() || run.NoSecrets || run.Status != model.CIStatusQueued {
		t.Errorf("run = %+v", run)
	}

	pr.HeadSHA = old.String()
	e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, nil, pr, "synchronize", e.owner.id)
	if n := len(e.runs()); n != 1 {
		t.Errorf("%d Runs, want none for a push that was overtaken", n)
	}
}

func TestPullRun_ReopeningRunsTheBranchAsItIsNow(t *testing.T) {
	e := newCIEnv(t, nil)
	e.commit(e.repo, "main", map[string]string{"a.txt": "a"})
	old := e.commit(e.repo, "own", map[string]string{ciPath: forkPullWorkflow})
	pr := e.oldPull(e.repo, e.owner, "own", old)
	set := func(state model.PRState) {
		if _, err := e.svcs.Pull.SetState(testCtx, e.repo.OwnerName, e.repo.Name, pr.Number, state, e.owner.id); err != nil {
			t.Fatal(err)
		}
	}
	set(model.PRStateClosed)
	next := e.commit(e.repo, "own", map[string]string{ciPath: strings.Replace(forkPullWorkflow, "on: pull_request", "on:\n  pull_request:\n    types: [reopened]", 1)})
	set(model.PRStateOpen)
	if run := e.runOf(pr); run == nil || run.SHA != next.String() || run.NoSecrets {
		t.Errorf("run = %+v, want one of %s with secrets", run, next)
	}
}

func TestPullRun_AnOlderOneWhoseHeadIsNoBranchStaysWithoutSecrets(t *testing.T) {
	for name, head := range map[string]func(e *forkCIEnv) string{
		"a pull request's ref": func(*forkCIEnv) string { return "refs/pull/1/head" },
		"no valid name":        func(*forkCIEnv) string { return "../pull/1/head" },
		"a commit":             func(e *forkCIEnv) string { return e.forkSHA.String() },
		"a commit and more":    func(e *forkCIEnv) string { return e.forkSHA.String() + "-x" },
	} {
		t.Run(name, func(t *testing.T) {
			e := newForkCIEnv(t)
			first := e.waitForRuns(1)[0]
			e.exec(`UPDATE workflow_runs SET status = 'cancelled' WHERE id = $1`, first.ID)
			pr := e.oldPull(e.repo, e.forker, head(e), e.forkSHA)
			e.svcs.WorkflowRun.OnPullRequest(testCtx, e.repo, nil, pr, "opened", e.forker.id)
			run := e.runOf(pr)
			e.exec(`UPDATE workflow_runs SET status = 'queued', no_secrets = FALSE WHERE id = $1`, run.ID)
			e.exec(`UPDATE workflow_jobs SET status = 'queued', queued_at = NOW() WHERE run_id = $1`, run.ID)

			if job, err := e.svcs.WorkflowRun.ClaimJob(testCtx, []string{"linux"}, nil); err != nil || job != nil {
				t.Errorf("a runner got %+v, %v", job, err)
			}

			e.exec(`UPDATE workflow_runs SET status = 'success' WHERE id = $1`, run.ID)
			e.exec(`UPDATE workflow_jobs SET status = 'success' WHERE run_id = $1`, run.ID)
			if err := e.svcs.WorkflowRun.Rerun(testCtx, e.repo, run.Number, e.owner.id, false); !errors.Is(err, service.ErrRunHeadNoBranch) {
				t.Errorf("re-run = %v", err)
			}

			for _, state := range []model.PRState{model.PRStateClosed, model.PRStateOpen} {
				if _, err := e.svcs.Pull.SetState(testCtx, e.repo.OwnerName, e.repo.Name, pr.Number, state, e.forker.id); err != nil {
					t.Fatal(err)
				}
			}
			if again := e.runOf(pr); again.ID == run.ID || !again.NoSecrets || again.Status != model.CIStatusWaiting {
				t.Errorf("reopened = %+v", again)
			}
		})
	}
}

// Every other path must go through PullService.create, which checks the branches, or check them itself and join the list.
func TestPullRequests_AreInsertedOnlyWhereTheirBranchesAreChecked(t *testing.T) {
	want := map[string][]string{
		"INSERT INTO pull_requests": {"store/import_item_store.go", "store/pull_store.go"},
		"pulls.Create(":             {"service/pull_service.go"},
		"items.AddPull(":            {"service/import_pulls.go"},
		"SET head_branch":           nil,
		"NewPullStore(":             {"store/pull_store.go", "store/stores.go"},
	}
	got := map[string][]string{}
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for text := range want {
			if strings.Contains(string(src), text) {
				got[text] = append(got[text], filepath.ToSlash(strings.TrimPrefix(p, ".."+string(filepath.Separator))))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for text, files := range want {
		if !slices.Equal(got[text], files) {
			t.Errorf("%q is in %v, want %v", text, got[text], files)
		}
	}
}
