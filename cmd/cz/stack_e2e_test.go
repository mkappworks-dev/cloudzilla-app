package main

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/cli"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/router"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// stackE2E is cz and the real git in a clone of a repository on a real server.
type stackE2E struct {
	*harness
	t    *testing.T
	dir  string
	api  *cli.Client
	repo cli.Repo
	svc  *service.Services
	db   *sql.DB
}

func newStackE2E(t *testing.T) *stackE2E {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	db := testutil.OpenTestDB(t)
	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "http://localhost"},
		Auth:   config.AuthConfig{JWTSecret: strings.Repeat("s", 32), JWTExpiry: time.Hour, CookieName: "cz_token"},
		Git:    config.GitConfig{ReposRoot: t.TempDir()},
	}
	svc := service.New(store.New(db), cfg)
	handler, err := router.New(svc, cfg, fstest.MapFS{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	userID, owner := testutil.SeedUser(t, db, suffix), "testuser_"+suffix
	if _, err := svc.Repo.Create(ctx, userID, owner, "demo", "", false, service.RepoInitOptions{AddREADME: true}); err != nil {
		t.Fatal(err)
	}
	token, _, err := svc.AccessToken.Generate(ctx, userID, "cz", []string{model.ScopeRepoWrite}, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, who := range []string{"AUTHOR", "COMMITTER"} {
		t.Setenv("GIT_"+who+"_NAME", "Ada")
		t.Setenv("GIT_"+who+"_EMAIL", "ada@example.test")
	}
	t.Setenv("GIT_EDITOR", "true")

	e := &stackE2E{harness: newHarness(t), t: t, dir: filepath.Join(t.TempDir(), "demo"), repo: cli.Repo{Owner: owner, Name: "demo"}, svc: svc, db: db}
	e.env["CZ_HOST"], e.env["CZ_TOKEN"] = srv.URL, token
	e.app.stdoutTTY = true
	e.api = &cli.Client{Host: srv.URL, Token: token, HTTP: http.DefaultClient}
	e.cz("repo", "clone", e.repo.String(), e.dir)
	e.app.getwd = func() (string, error) { return e.dir, nil }
	return e
}

func (e *stackE2E) cz(args ...string) string {
	e.t.Helper()
	if err := e.run(args...); err != nil {
		e.t.Fatalf("cz %s: %v\n%s", strings.Join(args, " "), err, e.out)
	}
	return e.out.String()
}

// refused runs a command that must fail with want in its message.
func (e *stackE2E) refused(want string, args ...string) {
	e.t.Helper()
	if err := e.run(args...); err == nil || !strings.Contains(err.Error(), want) {
		e.t.Fatalf("cz %s: err = %v, want %q\n%s", strings.Join(args, " "), err, want, e.out)
	}
}

func (e *stackE2E) git(args ...string) string {
	e.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", e.dir}, args...)...).CombinedOutput()
	if err != nil {
		e.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (e *stackE2E) write(file, content string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.dir, file), []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *stackE2E) commit(file, content, subject string) {
	e.t.Helper()
	e.write(file, content)
	e.git("add", file)
	e.git("commit", "-q", "-m", subject)
}

// submitted is branches a, b and c, one commit each, open as pull requests 1, 2 and 3, with c checked out.
func submitted(t *testing.T) *stackE2E {
	t.Helper()
	e := newStackE2E(t)
	for _, b := range []string{"a", "b", "c"} {
		e.cz("stack", "create", b)
		e.commit(b+".txt", b+"\n", "Add "+b)
	}
	e.cz("stack", "submit")
	return e
}

func (e *stackE2E) wantStack(number int, want ...int) {
	e.t.Helper()
	st, err := e.api.PullStack(context.Background(), e.repo, number)
	if err != nil {
		e.t.Fatal(err)
	}
	var got []int
	for _, m := range st.Members {
		got = append(got, m.Number)
	}
	if !slices.Equal(got, want) {
		e.t.Errorf("stack of #%d = %v, want %v", number, got, want)
	}
}

// wantChain checks that each branch is what origin has and holds exactly these commits over the branch before it.
func (e *stackE2E) wantChain(base string, branches map[string]string, order ...string) {
	e.t.Helper()
	parent := base
	for _, b := range order {
		if local, remote := e.git("rev-parse", b), e.git("ls-remote", "--heads", e.bare(), b); !strings.HasPrefix(remote, local) {
			e.t.Errorf("%s is %s here and %q on the server", b, local, remote)
		}
		if got := strings.ReplaceAll(e.git("log", "--reverse", "--format=%s", parent+".."+b), "\n", ", "); got != branches[b] {
			e.t.Errorf("%s has %q over %s, want %q", b, got, parent, branches[b])
		}
		if behind := e.git("rev-list", "--count", b+".."+parent); behind != "0" {
			e.t.Errorf("%s lacks %s commits of %s", b, behind, parent)
		}
		parent = b
	}
}

func (e *stackE2E) bare() string { return e.git("remote", "get-url", "origin") }

func TestStackSubmit_OpensALinkedStack(t *testing.T) {
	e := submitted(t)
	e.wantStack(2, 1, 2, 3)
	for n, want := range map[int][3]string{1: {"Add a", "a", "main"}, 2: {"Add b", "b", "a"}, 3: {"Add c", "c", "b"}} {
		p, err := e.api.GetPull(context.Background(), e.repo, n)
		if err != nil {
			t.Fatal(err)
		}
		if got := [3]string{p.Title, p.HeadBranch, p.BaseBranch}; got != want {
			t.Errorf("#%d = %v, want %v", n, got, want)
		}
	}
	if out := e.cz("stack", "submit"); !strings.Contains(out, "already submitted") {
		t.Errorf("a second submit did something: %s", out)
	}

	e.cz("stack", "create", "d")
	e.refused("no commits of its own", "stack", "submit")
	e.commit("d.txt", "d\n", "Add d")
	e.cz("stack", "submit", "--draft")
	e.wantStack(4, 1, 2, 3, 4)
	if out := e.cz("stack", "view"); !strings.Contains(out, "● #4 Add d (d)\n│   draft") || !strings.HasSuffix(out, "┴ main\n") {
		t.Errorf("view:\n%s", out)
	}
}

func TestStackSubmit_LinksPullRequestsOpenedApart(t *testing.T) {
	e := newStackE2E(t)
	e.git("switch", "-q", "-c", "a")
	e.commit("a.txt", "a\n", "Add a")
	e.git("push", "-q", e.authed(), "a")
	if _, err := e.api.CreatePull(context.Background(), e.repo, cli.CreatePull{Title: "A", Head: "a", Base: "main"}); err != nil {
		t.Fatal(err)
	}
	e.cz("stack", "create", "b")
	e.commit("b.txt", "b\n", "Add b")
	e.cz("stack", "submit")
	e.wantStack(1, 1, 2)
	e.cz("stack", "sync")
	if out := e.cz("stack", "view"); !strings.Contains(out, "#1 A (a)") {
		t.Errorf("sync didn't take the stack below into the local chain:\n%s", out)
	}
}

func (e *stackE2E) authed() string {
	return strings.Replace(e.bare(), "http://", "http://cz:"+e.env["CZ_TOKEN"]+"@", 1)
}

func TestStackSync_AfterASquashMerge(t *testing.T) {
	e := submitted(t)
	e.git("switch", "-q", "a")
	e.cz("pr", "merge", "1", "--squash")

	out := e.cz("stack", "sync")
	if !strings.Contains(out, "Deleted a: #1 is merged") || strings.Contains(out, "Rebased") {
		t.Errorf("sync did not just take over the server's restack:\n%s", out)
	}
	if got := e.git("branch", "--format=%(refname:short)"); got != "b\nc\nmain" {
		t.Errorf("local branches = %q", got)
	}
	if now := e.git("branch", "--show-current"); now != "b" {
		t.Errorf("on %s, want the branch above the deleted one", now)
	}
	e.wantChain("origin/main", map[string]string{"b": "Add b", "c": "Add c"}, "b", "c")
	if out := e.cz("stack", "sync"); !strings.Contains(out, "up to date") {
		t.Errorf("a second sync did something:\n%s", out)
	}
}

func TestStackSync_AfterTheWholeStackMerged(t *testing.T) {
	e := submitted(t)
	if out := e.cz("pr", "merge", "3", "--squash"); !strings.Contains(out, "Merged #1, #2, #3 into main") {
		t.Errorf("merge output = %q", out)
	}
	e.cz("stack", "sync")
	if got := e.git("branch", "--format=%(refname:short)"); got != "main" {
		t.Errorf("local branches = %q", got)
	}
}

func TestStackSync_KeepsAClosedBranch(t *testing.T) {
	e := submitted(t)
	e.cz("pr", "close", "2")
	if out := e.cz("stack", "sync"); !strings.Contains(out, "Took b out of the stack and kept it: #2 is closed") {
		t.Errorf("sync:\n%s", out)
	}
	e.wantChain("origin/main", map[string]string{"a": "Add a", "c": "Add c"}, "a", "c")
	e.git("rev-parse", "b")
}

func TestStackSync_RebasesOntoANewParentCommit(t *testing.T) {
	e := submitted(t)
	e.git("switch", "-q", "a")
	e.commit("a2.txt", "a2\n", "More a")
	e.refused("aren't on origin yet: a", "stack", "sync")
	e.cz("stack", "submit")
	if out := e.cz("stack", "sync"); !strings.Contains(out, "Rebased b onto a") || !strings.Contains(out, "Pushed c") {
		t.Errorf("sync:\n%s", out)
	}
	e.wantChain("origin/main", map[string]string{"a": "Add a, More a", "b": "Add b", "c": "Add c"}, "a", "b", "c")
	if now := e.git("branch", "--show-current"); now != "a" {
		t.Errorf("sync left %s checked out", now)
	}
}

func TestStackSync_AmendedParentIsNotReplayedTwice(t *testing.T) {
	e := submitted(t)
	e.git("switch", "-q", "a")
	e.write("a.txt", "a, better\n")
	e.git("commit", "-q", "-a", "--amend", "-m", "Add a, better")
	e.cz("stack", "submit")
	e.cz("stack", "sync")
	e.wantChain("origin/main", map[string]string{"a": "Add a, better", "b": "Add b", "c": "Add c"}, "a", "b", "c")
}

func TestStackSync_AfterMainMoved(t *testing.T) {
	e := submitted(t)
	e.git("switch", "-q", "main")
	e.commit("main.txt", "main\n", "Move main")
	e.git("push", "-q", e.authed(), "main")
	e.refused("not in a stack", "stack", "sync")
	e.git("switch", "-q", "b")
	e.cz("stack", "sync")
	e.wantChain("origin/main", map[string]string{"a": "Add a", "b": "Add b", "c": "Add c"}, "a", "b", "c")
}

func TestStackSync_RefusesUnpushedAndUncommittedWork(t *testing.T) {
	e := submitted(t)
	e.commit("c2.txt", "c2\n", "More c")
	before := e.git("for-each-ref", "refs/heads")
	e.refused("aren't on origin yet: c; run `cz stack submit` first", "stack", "sync")
	e.write("c2.txt", "dirty\n")
	e.refused("uncommitted changes", "stack", "sync")
	if after := e.git("for-each-ref", "refs/heads"); after != before {
		t.Errorf("a refused sync moved branches:\n%s\nwas\n%s", after, before)
	}
}

func TestStackSync_StopsOnAConflictAndResumes(t *testing.T) {
	e := submitted(t)
	e.git("switch", "-q", "a")
	e.commit("b.txt", "clash\n", "Clash with b")
	e.cz("stack", "submit")
	e.refused("conflict in b.txt while rebasing b onto a: resolve it, run `git rebase --continue`, then `cz stack sync` again", "stack", "sync")
	e.refused("a rebase is in progress", "stack", "sync")

	e.write("b.txt", "both\n")
	e.git("add", "b.txt")
	e.git("rebase", "--continue")
	e.refused("stopped while rebasing b", "stack", "submit")
	e.cz("stack", "sync")
	e.wantChain("origin/main", map[string]string{"a": "Add a, Clash with b", "b": "Add b", "c": "Add c"}, "a", "b", "c")
}

func TestStackSync_AbortedRebaseStartsOver(t *testing.T) {
	e := submitted(t)
	e.git("switch", "-q", "a")
	e.commit("b.txt", "clash\n", "Clash with b")
	e.cz("stack", "submit")
	e.refused("conflict in b.txt", "stack", "sync")
	e.git("rebase", "--abort")
	e.refused("conflict in b.txt", "stack", "sync")
}

func TestStackSubmit_WillNotUndoAServerRestack(t *testing.T) {
	e := submitted(t)
	e.git("switch", "-q", "a")
	e.commit("a2.txt", "a2\n", "More a")
	e.cz("stack", "submit")
	if _, err := e.api.Do(context.Background(), "POST", "/api/v1/repos/"+e.repo.String()+"/pulls/"+strconv.Itoa(2)+"/restack", nil, nil); err != nil {
		t.Fatal(err)
	}
	e.git("fetch", "-q", "origin")
	e.refused("run `cz stack sync`", "stack", "submit")
	if out := e.cz("stack", "sync"); strings.Contains(out, "Rebased") {
		t.Errorf("sync rebased what the server had restacked:\n%s", out)
	}
	e.wantChain("origin/main", map[string]string{"a": "Add a, More a", "b": "Add b", "c": "Add c"}, "a", "b", "c")
}

func TestStackSync_FromAFreshClone(t *testing.T) {
	e := submitted(t)
	e.git("switch", "-q", "a")
	e.commit("a2.txt", "a2\n", "More a")
	e.cz("stack", "submit")

	e.dir = filepath.Join(t.TempDir(), "again")
	e.cz("repo", "clone", e.repo.String(), e.dir)
	e.git("switch", "-q", "b")
	if out := e.cz("stack", "sync"); !strings.Contains(out, "Pushed b") {
		t.Errorf("sync:\n%s", out)
	}
	e.wantChain("origin/a", map[string]string{"b": "Add b"}, "b")
}
