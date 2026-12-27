package service_test

import (
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/ci/workflow"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const echoAction = "runs:\n  using: composite\n  steps:\n    - {run: echo, shell: sh}\n"

func usesWorkflow(uses ...string) string {
	wf := "on: push\njobs:\n  test:\n    runs-on: linux\n    steps:\n"
	for _, u := range uses {
		wf += "      - uses: " + u + "\n"
	}
	return wf
}

func (e *ciEnv) git(repo *model.Repository) *gogit.Repository {
	e.t.Helper()
	dir, err := service.RepoDir(e.root, repo.OwnerName, repo.Name+".git")
	if err != nil {
		e.t.Fatal(err)
	}
	g, err := gogit.PlainOpen(dir)
	if err != nil {
		e.t.Fatal(err)
	}
	return g
}

func (e *ciEnv) setRef(repo *model.Repository, name string, sha plumbing.Hash) {
	e.t.Helper()
	if err := e.git(repo).Storer.SetReference(plumbing.NewHashReference(plumbing.ReferenceName(name), sha)); err != nil {
		e.t.Fatal(err)
	}
}

func (e *ciEnv) ownedRepo(owner ciUser) *model.Repository {
	e.t.Helper()
	suffix := testutil.UniqueSuffix(e.t)
	id := testutil.SeedRepo(e.t, e.db, owner.id, owner.name, suffix)
	repo, err := e.svcs.Repo.GetByID(testCtx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	dir, err := service.RepoDir(e.root, repo.OwnerName, repo.Name+".git")
	if err != nil {
		e.t.Fatal(err)
	}
	testutil.InitBareRepo(e.t, dir)
	return repo
}

func (e *ciEnv) setPrivate(repo *model.Repository, private bool) {
	e.t.Helper()
	e.exec(`UPDATE repositories SET private = $2 WHERE id = $1`, repo.ID, private)
	repo.Private = private
}

func (e *ciEnv) resolve(author *int64, uses string) string {
	e.t.Helper()
	_, errs := e.svcs.ActionSource.ResolveForTest(testCtx, e.repo, "", author, workflow.DefaultLimits, ciPath, usesWorkflow(uses))
	if len(errs) == 0 {
		return ""
	}
	return errs[0].Message
}

func wantMessage(t *testing.T, name, got, want string) {
	t.Helper()
	if want == "" && got != "" || !strings.Contains(got, want) {
		t.Errorf("%s: %q, want %q", name, got, want)
	}
}

func TestActionSources_PinsByOwner(t *testing.T) {
	e := newCIEnv(t, nil)
	sibling := e.ownedRepo(e.owner)
	other, _ := e.newRepo()
	files := map[string]string{"action.yml": echoAction, "dir/action.yaml": echoAction}
	for _, r := range []*model.Repository{sibling, other} {
		e.setRef(r, "refs/tags/v1", e.commit(r, "main", files))
	}
	tip := func(r *model.Repository) string {
		return e.svcs.Code.RefHash(testCtx, service.FullViewOf(r.OwnerName, r.Name), "refs/heads/main")
	}
	sib, oth := sibling.OwnerName+"/"+sibling.Name, other.OwnerName+"/"+other.Name
	for uses, want := range map[string]string{
		sib + "@main":                           "",
		sib + "@v1":                             "",
		sib + "/dir@" + tip(sibling):            "",
		sib + "@nope":                           `has no branch or tag "nope"`,
		sib + "/none@v1":                        "has no none/action.yml at",
		oth + "@" + tip(other):                  "",
		oth + "@" + strings.ToUpper(tip(other)): "",
		oth + "@v1":                             "needs a full commit SHA",
		oth + "@main":                           "needs a full commit SHA",
		"actions/checkout@v4":                   "means this Instance",
	} {
		wantMessage(t, uses, e.resolve(nil, uses), want)
	}

	nested := e.commit(sibling, "main", map[string]string{"nest/action.yml": "runs:\n  using: composite\n  steps:\n    - uses: " + oth + "@v1\n"})
	wantMessage(t, "a tag of another owner inside a pinned action", e.resolve(nil, sib+"/nest@"+nested.String()), "needs a full commit SHA")
	e.commit(sibling, "main", map[string]string{"nest/action.yml": "runs:\n  using: composite\n  steps:\n    - uses: ./.cloudzilla/actions/in\n",
		".cloudzilla/actions/in/action.yml": echoAction})
	wantMessage(t, "./ in another repository", e.resolve(nil, sib+"/nest@main"), "")
}

func TestActionSources_OnlyBranchesAndTagsVouchForACommit(t *testing.T) {
	e := newCIEnv(t, nil)
	src := e.ownedRepo(e.owner)
	name := src.OwnerName + "/" + src.Name
	old := e.commit(src, "main", map[string]string{"action.yml": echoAction})
	e.commit(src, "main", map[string]string{"README.md": "x"})
	wantMessage(t, "an ancestor of a branch", e.resolve(nil, name+"@"+old.String()), "")

	e.setRef(src, "refs/heads/pr", old)
	stray := e.commit(src, "pr", map[string]string{"action.yml": echoAction + "# changed\n"})
	e.setRef(src, "refs/pull/7/head", stray)
	if err := e.git(src).Storer.RemoveReference("refs/heads/pr"); err != nil {
		t.Fatal(err)
	}
	wantMessage(t, "a pull request's commit", e.resolve(nil, name+"@"+stray.String()), "no branch or tag of "+name+" contains")
	e.setRef(src, "refs/tags/v2", stray)
	wantMessage(t, "a tagged commit", e.resolve(nil, name+"@"+stray.String()), "")

	missing := strings.Repeat("1", 40)
	e.setRef(src, "refs/heads/"+missing, stray)
	wantMessage(t, "a branch named like a commit", e.resolve(nil, name+"@"+missing), "no branch or tag of")
}

func TestActionSources_PrivateRepositories(t *testing.T) {
	e := newCIEnv(t, nil)
	src := e.ownedRepo(e.owner)
	sha := e.commit(src, "main", map[string]string{"action.yml": echoAction}).String()
	other, _ := e.newRepo()
	otherSHA := e.commit(other, "main", map[string]string{"action.yml": echoAction}).String()
	e.setPrivate(src, true)
	e.setPrivate(other, true)
	stranger, reader := e.user(), e.user()
	e.exec(`INSERT INTO permissions (repo_id, user_id, role) VALUES ($1, $2, 'reader')`, src.ID, reader.id)
	missing := strings.ReplaceAll(e.resolve(nil, "nobody/nothing@"+sha), "nobody/nothing", "X")

	uses := src.OwnerName + "/" + src.Name + "@" + sha
	check := func(name string, callerPrivate, shared bool, author *int64, ok bool) {
		t.Helper()
		e.setPrivate(e.repo, callerPrivate)
		if err := e.svcs.ActionSource.SetSharing(testCtx, src, e.owner.id, shared); err != nil {
			t.Fatal(err)
		}
		got := e.resolve(author, uses)
		if ok != (got == "") {
			t.Errorf("%s: %q", name, got)
		}
		if !ok && strings.ReplaceAll(got, src.OwnerName+"/"+src.Name, "X") != missing {
			t.Errorf("%s: %q tells it from a missing repository: %q", name, got, missing)
		}
	}
	check("shared with a private caller", true, true, nil, true)
	check("not shared", true, false, nil, false)
	check("a public caller", false, true, nil, false)
	check("a fork's author who can't read it", true, true, &stranger.id, false)
	check("a fork's author who can", true, true, &reader.id, true)

	e.setPrivate(e.repo, true)
	e.exec(`UPDATE repositories SET share_ci_sources = true WHERE id = $1`, other.ID)
	got := e.resolve(nil, other.OwnerName+"/"+other.Name+"@"+otherSHA)
	if strings.NewReplacer(other.OwnerName+"/"+other.Name, "X", otherSHA, sha).Replace(got) != missing {
		t.Errorf("another owner's: %q", got)
	}

	if err := e.svcs.ActionSource.SetSharing(testCtx, src, reader.id, true); err != service.ErrWorkflowForbidden {
		t.Errorf("a reader changed the switch: %v", err)
	}
	var audited int
	if err := e.db.QueryRow(`SELECT count(*) FROM audit_log WHERE target_id = $1 AND action = 'ci_sources.sharing'`, src.ID).Scan(&audited); err != nil || audited == 0 {
		t.Errorf("%d audit rows, %v", audited, err)
	}
}

func TestActionSources_ARenamedRepositoryIsFound(t *testing.T) {
	e := newCIEnv(t, nil)
	src := e.ownedRepo(e.owner)
	e.commit(src, "main", map[string]string{"action.yml": echoAction})
	if err := e.svcs.Repo.RenameRepo(testCtx, src, e.owner.id, src.Name+"-new"); err != nil {
		t.Fatal(err)
	}
	wantMessage(t, "the old name", e.resolve(nil, src.OwnerName+"/"+src.Name+"@main"), "")
}
