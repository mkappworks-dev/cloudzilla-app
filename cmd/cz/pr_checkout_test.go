package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// author is another user with a clone of their own, whose pushes the user of cz checks out.
type author struct {
	*stackE2E
	id     int64
	fork   *model.Repository
	client *cli.Client
}

func (e *stackE2E) clone(t *testing.T, token string, r cli.Repo) *stackE2E {
	t.Helper()
	c := *e
	c.dir = filepath.Join(t.TempDir(), "clone")
	c.harness = newHarness(t)
	c.env["CZ_HOST"], c.env["CZ_TOKEN"] = e.env["CZ_HOST"], token
	c.app.stdoutTTY = true
	c.cz("repo", "clone", r.String(), c.dir)
	c.app.getwd = func() (string, error) { return c.dir, nil }
	return &c
}

func (e *stackE2E) forkAuthor(t *testing.T) *author {
	t.Helper()
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t) + "f"
	id, name := testutil.SeedUser(t, e.db, suffix), "testuser_"+suffix
	fork, err := e.svc.Repo.Fork(ctx, e.repo.Owner, e.repo.Name, id, name, service.ForkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := e.svc.AccessToken.Generate(ctx, id, "cz", []string{model.ScopeRepoWrite}, nil)
	if err != nil {
		t.Fatal(err)
	}
	api := *e.api
	api.Token = token
	return &author{e.clone(t, token, cli.Repo{Owner: name, Name: fork.Name}), id, fork, &api}
}

func (a *author) name() string { return a.fork.OwnerName + "/" + a.fork.Name }

func (a *author) push(branch string) {
	a.t.Helper()
	a.git("push", "-q", "--force", a.authed(), branch)
}

func (a *author) open(branch, headRepo string) {
	a.t.Helper()
	if _, err := a.client.CreatePull(context.Background(), a.repo, cli.CreatePull{Title: "Topic", Head: branch, Base: "main", HeadRepo: headRepo}); err != nil {
		a.t.Fatal(err)
	}
}

// forkPull is pull request 1, from branch topic of a fork.
func forkPull(t *testing.T) (*stackE2E, *author) {
	t.Helper()
	e := newStackE2E(t)
	a := e.forkAuthor(t)
	a.git("switch", "-q", "-c", "topic")
	a.commit("topic.txt", "one\n", "Add topic")
	a.push("topic")
	a.open("topic", a.name())
	return e, a
}

// ownPull is pull request 1, from branch topic of the repository itself, pushed from another clone.
func ownPull(t *testing.T) (*stackE2E, *author) {
	t.Helper()
	e := newStackE2E(t)
	a := &author{stackE2E: e.clone(t, e.env["CZ_TOKEN"], e.repo), client: e.api}
	a.git("switch", "-q", "-c", "topic")
	a.commit("topic.txt", "one\n", "Add topic")
	a.push("topic")
	a.open("topic", "")
	return e, a
}

// state is what a refusal must leave alone: HEAD, branches, their config, the index and the files.
func (e *stackE2E) state() string {
	e.t.Helper()
	var b strings.Builder
	for _, args := range [][]string{
		{"rev-parse", "HEAD", "--abbrev-ref", "HEAD"}, {"for-each-ref"}, {"config", "--local", "--list"},
		{"ls-files", "--stage"}, {"status", "--porcelain", "--ignored"},
	} {
		b.WriteString(e.git(args...) + "\n")
	}
	err := filepath.WalkDir(e.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		content, err := os.ReadFile(path)
		b.WriteString(path + "\n" + string(content))
		return err
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return b.String()
}

func (e *stackE2E) refusedUnchanged(want string, args ...string) {
	e.t.Helper()
	before := e.state()
	e.refused(want, args...)
	if after := e.state(); after != before {
		e.t.Errorf("a refused checkout changed something:\n%s\nwas\n%s", after, before)
	}
}

func (e *stackE2E) wantOn(branch, sha string) {
	e.t.Helper()
	if now := e.git("branch", "--show-current"); now != branch {
		e.t.Errorf("on %q, want %q", now, branch)
	}
	if now := e.git("rev-parse", "HEAD"); now != sha {
		e.t.Errorf("at %s, want %s", now, sha)
	}
	if dirty := e.git("status", "--porcelain"); dirty != "" {
		e.t.Errorf("not clean:\n%s", dirty)
	}
}

func TestPRCheckout_SameRepository(t *testing.T) {
	e, a := ownPull(t)
	if out := e.cz("pr", "checkout", "1"); !strings.Contains(out, "Switched to the new branch topic (#1 Topic)") {
		t.Errorf("output = %q", out)
	}
	e.wantOn("topic", a.git("rev-parse", "topic"))
	if up := e.git("rev-parse", "--abbrev-ref", "topic@{upstream}"); up != "origin/topic" {
		t.Errorf("upstream = %q", up)
	}

	a.commit("topic.txt", "two\n", "More")
	a.push("topic")
	if out := e.cz("pr", "checkout", "1"); !strings.Contains(out, "updated topic") {
		t.Errorf("output = %q", out)
	}
	e.wantOn("topic", a.git("rev-parse", "topic"))
}

func TestPRCheckout_Fork(t *testing.T) {
	e, a := forkPull(t)
	local := a.fork.OwnerName + "/topic"
	e.app.stdoutTTY = false
	var got checkoutResult
	if err := json.Unmarshal([]byte(e.cz("pr", "checkout", "1")), &got); err != nil {
		t.Fatal(err)
	}
	tip := a.git("rev-parse", "topic")
	if got.Number != 1 || got.Branch != local || got.SHA != tip || got.Action != "created" {
		t.Errorf("json = %+v", got)
	}
	e.app.stdoutTTY = true
	e.wantOn(local, tip)
	if remote := e.git("config", "branch."+local+".remote"); remote != e.env["CZ_HOST"]+"/"+a.name()+".git" {
		t.Errorf("tracks %q", remote)
	}

	a.commit("topic.txt", "two\n", "More")
	a.push("topic")
	e.git("switch", "-q", "main")
	e.cz("pr", "checkout", "1")
	e.wantOn(local, a.git("rev-parse", "topic"))
	if out := e.cz("pr", "checkout", "1"); !strings.HasPrefix(out, "Switched to "+local) {
		t.Errorf("a second run changed something: %q", out)
	}
}

func TestPRCheckout_ForkFromItsMainLeavesMainAlone(t *testing.T) {
	e := newStackE2E(t)
	a := e.forkAuthor(t)
	a.commit("topic.txt", "one\n", "Add topic")
	a.push("main")
	a.open("main", a.name())
	main := e.git("rev-parse", "main")
	e.cz("pr", "checkout", "1")
	e.wantOn(a.fork.OwnerName+"/main", a.git("rev-parse", "main"))
	if now := e.git("rev-parse", "main"); now != main {
		t.Errorf("main moved to %s", now)
	}
	e.refusedUnchanged("the branch main exists and tracks main of origin", "pr", "checkout", "1", "--branch", "main")
}

func TestPRCheckout_FromACloneOfTheFork(t *testing.T) {
	e, a := forkPull(t)
	c := a.clone(t, a.env["CZ_TOKEN"], cli.Repo{Owner: a.fork.OwnerName, Name: a.fork.Name})
	c.cz("pr", "checkout", "1", "-R", e.repo.String())
	local := a.fork.OwnerName + "/topic"
	c.wantOn(local, a.git("rev-parse", "topic"))
	if up := c.git("rev-parse", "--abbrev-ref", local+"@{upstream}"); up != "origin/topic" {
		t.Errorf("upstream = %q", up)
	}
}

func TestPRCheckout_UnreadableAndDeletedFork(t *testing.T) {
	e, a := forkPull(t)
	ctx := context.Background()
	if err := e.svc.Repo.UpdateVisibility(ctx, a.fork.ID, a.id, true); err != nil {
		t.Fatal(err)
	}
	e.refusedUnchanged("a fork that you can't read", "pr", "checkout", "1")

	if err := e.svc.Repo.Delete(ctx, a.fork.ID, a.id); err != nil {
		t.Fatal(err)
	}
	e.refusedUnchanged("or that was deleted lately", "pr", "checkout", "1")

	// What the purge of deleted repositories does to the pull request.
	if _, err := e.db.ExecContext(ctx, `UPDATE pull_requests SET head_repo_id = NULL WHERE head_repo_id = $1`, a.fork.ID); err != nil {
		t.Fatal(err)
	}
	e.refusedUnchanged("the fork "+a.name()+" of #1 no longer exists", "pr", "checkout", "1")
}

// The server closes a pull request after it has answered the push that deleted the branch.
func (e *stackE2E) awaitClosed(number int) {
	e.t.Helper()
	var state string
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		err := e.db.QueryRow(`SELECT p.state FROM pull_requests p JOIN repositories r ON r.id = p.repo_id
			WHERE r.owner_name = $1 AND r.name = $2 AND p.number = $3`, e.repo.Owner, e.repo.Name, number).Scan(&state)
		if err != nil {
			e.t.Fatal(err)
		}
		if state == "closed" {
			return
		}
	}
	e.t.Fatalf("#%d is %s, want closed", number, state)
}

func TestPRCheckout_DeletedBranch(t *testing.T) {
	e, a := forkPull(t)
	a.git("push", "-q", a.authed(), ":topic")
	e.awaitClosed(1)
	e.refusedUnchanged("the branch topic of #1 (closed) is gone from "+a.name(), "pr", "checkout", "1")
}

func TestPRCheckout_RewrittenPullRequest(t *testing.T) {
	for name, pull := range map[string]func(*testing.T) (*stackE2E, *author){"same repository": ownPull, "fork": forkPull} {
		t.Run(name, func(t *testing.T) {
			e, a := pull(t)
			rewrite := func(content string) {
				a.write("topic.txt", content)
				a.git("commit", "-q", "-a", "--amend", "-m", "Add topic, again")
				a.push("topic")
			}
			e.cz("pr", "checkout", "1")
			local := e.git("branch", "--show-current")
			rewrite("better\n")
			if out := e.cz("pr", "checkout", "1"); !strings.Contains(out, "was rewritten") {
				t.Errorf("output = %q", out)
			}
			e.wantOn(local, a.git("rev-parse", "topic"))

			e.commit("mine.txt", "mine\n", "Mine")
			mine := e.git("rev-parse", "HEAD")
			e.cz("pr", "checkout", "1")
			if !strings.Contains(e.errOut.String(), "commits of yours") {
				t.Errorf("stderr = %q", e.errOut)
			}
			e.wantOn(local, mine)

			rewrite("best\n")
			e.refusedUnchanged("has commits that aren't in #1", "pr", "checkout", "1")
			e.cz("pr", "checkout", "1", "--branch", "fresh")
			e.wantOn("fresh", a.git("rev-parse", "topic"))
			if now := e.git("rev-parse", local); now != mine {
				t.Errorf("own commits moved to %s", now)
			}
		})
	}
}

func TestPRCheckout_UncommittedChanges(t *testing.T) {
	e, a := forkPull(t)
	e.write("topic.txt", "untracked\n")
	e.refusedUnchanged("topic.txt", "pr", "checkout", "1")

	e.write(".git/info/exclude", "topic.txt\n")
	e.refusedUnchanged("topic.txt", "pr", "checkout", "1")
	if err := os.Remove(filepath.Join(e.dir, "topic.txt")); err != nil {
		t.Fatal(err)
	}

	e.write("README.md", "edited\n")
	e.write("notes.txt", "staged\n")
	e.git("add", "notes.txt")
	e.cz("pr", "checkout", "1")
	if got := e.git("status", "--porcelain"); got != "M README.md\nA  notes.txt" {
		t.Errorf("status = %q", got)
	}
	if now := e.git("rev-parse", "HEAD"); now != a.git("rev-parse", "topic") {
		t.Errorf("at %s", now)
	}

	a.commit("README.md", "theirs\n", "Edit the README")
	a.push("topic")
	e.refusedUnchanged("README.md", "pr", "checkout", "1")
}

func TestPRCheckout_BranchInTheWay(t *testing.T) {
	e, a := forkPull(t)
	owner := a.fork.OwnerName
	e.git("branch", owner)
	e.refusedUnchanged("the branch "+owner+" is in the way of "+owner+"/topic", "pr", "checkout", "1")
	e.git("branch", "-D", owner)
	e.refusedUnchanged("not a valid branch name", "pr", "checkout", "1", "--branch", "-f")
	e.git("branch", "x/y")
	e.refusedUnchanged("the branch x/y is in the way of x", "pr", "checkout", "1", "--branch", "x")
	e.git("switch", "-q", "x/y")
	e.git("switch", "-q", "main")
	e.refusedUnchanged("not a valid branch name", "pr", "checkout", "1", "--branch", "@{-1}")

	e.cz("pr", "checkout", "1")
	e.git("switch", "-q", "main")
	other := filepath.Join(t.TempDir(), "other")
	e.git("worktree", "add", "-q", other, owner+"/topic")
	e.refusedUnchanged("is checked out in the worktree", "pr", "checkout", "1")
	e.dir = other
	e.cz("pr", "checkout", "1")
}

func TestPRCheckout_DuringARebaseAndMerge(t *testing.T) {
	e, _ := forkPull(t)
	e.git("switch", "-q", "-c", "side")
	e.commit("README.md", "side\n", "Side")
	e.git("switch", "-q", "main")
	e.commit("README.md", "main\n", "Main")
	for op, args := range map[string][]string{"rebase": {"rebase", "side"}, "merge": {"merge", "side"}, "cherry-pick": {"cherry-pick", "side"}} {
		if out, err := exec.Command("git", append([]string{"-C", e.dir}, args...)...).CombinedOutput(); err == nil {
			t.Fatalf("%s did not conflict: %s", op, out)
		}
		e.refusedUnchanged("a "+op+" is in progress", "pr", "checkout", "1")
		e.git(op, "--abort")
	}
	e.dir = t.TempDir()
	e.refused("not inside a git checkout", "pr", "checkout", "1", "-R", e.repo.String())
}

func TestPRCheckout_LeavingADetachedHead(t *testing.T) {
	e, _ := forkPull(t)
	e.git("switch", "-q", "--detach")
	e.commit("loose.txt", "loose\n", "Loose")
	loose := e.git("rev-parse", "HEAD")
	e.cz("pr", "checkout", "1")
	if want := "1 commit(s) that are on no branch; keep them with `git branch <name> " + loose[:7]; !strings.Contains(e.errOut.String(), want) {
		t.Errorf("stderr = %q", e.errOut)
	}
	e.git("switch", "-q", "--detach")
	e.cz("pr", "checkout", "1")
	if e.errOut.Len() > 0 {
		t.Errorf("stderr = %q", e.errOut)
	}
}

func TestPRCheckout_TokenStaysOutOfGit(t *testing.T) {
	e, a := forkPull(t)
	if err := e.svc.Repo.UpdateVisibility(context.Background(), a.fork.ID, a.id, true); err != nil {
		t.Fatal(err)
	}
	// Its author can read the private fork, so this fetch does need the token.
	c := e.clone(t, a.env["CZ_TOKEN"], e.repo)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	c.cz("pr", "checkout", "1")
	c.wantOn(a.fork.OwnerName+"/topic", a.git("rev-parse", "topic"))

	args, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	token := []byte(a.env["CZ_TOKEN"])
	if !bytes.Contains(args, []byte("fetch")) || bytes.Contains(args, token) {
		t.Errorf("git ran as:\n%s", args)
	}
	err = filepath.WalkDir(c.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		if bytes.Contains(content, token) {
			t.Errorf("the token is in %s", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPRCheckout_ForksHooksNeverSeeTheToken(t *testing.T) {
	e, a := forkPull(t)
	log := filepath.Join(t.TempDir(), "env")
	hook := "#!/bin/sh\necho \"$0\" >> '" + log + "'\nenv >> '" + log + "'\n"
	if err := os.Mkdir(filepath.Join(a.dir, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"post-checkout", "reference-transaction", "post-index-change"} {
		a.write("hooks/"+name, hook)
		if err := os.Chmod(filepath.Join(a.dir, "hooks", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	a.git("add", "hooks")
	a.git("commit", "-q", "-m", "Hooks")
	a.push("topic")
	e.git("config", "core.hooksPath", "hooks")
	t.Setenv("CZ_TOKEN", e.env["CZ_TOKEN"])

	e.cz("pr", "checkout", "1")
	a.commit("topic.txt", "two\n", "More")
	a.push("topic")
	e.cz("pr", "checkout", "1")

	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte("post-checkout")) || bytes.Contains(got, []byte(e.env["CZ_TOKEN"])) {
		t.Errorf("hooks saw:\n%s", got)
	}
}
