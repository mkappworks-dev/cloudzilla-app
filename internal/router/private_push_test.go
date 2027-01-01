package router_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

type gitClone struct {
	p   *privateRepo
	dir string
}

// clone runs native git as the person behind the cookie's account.
func (p *privateRepo) clone(srv *httptest.Server, userID int64) *gitClone {
	p.t.Helper()
	token, _, err := p.svc.AccessToken.Create(context.Background(), userID, service.NewToken{Name: "git", Scopes: []string{"repo:write"}})
	if err != nil {
		p.t.Fatal(err)
	}
	u, err := url.Parse(srv.URL + p.path + ".git")
	if err != nil {
		p.t.Fatal(err)
	}
	u.User = url.UserPassword("git", token)
	c := &gitClone{p: p, dir: filepath.Join(p.t.TempDir(), "clone")}
	if out, err := c.run(p.t.TempDir(), "clone", "-q", u.String(), c.dir); err != nil {
		p.t.Fatalf("clone: %v\n%s", err, out)
	}
	return c
}

func (c *gitClone) run(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL=/dev/null",
		// GIT_CONFIG_SYSTEM would leave the configuration that Apple's git carries, which stores each token in the keychain.
		"GIT_CONFIG_NOSYSTEM=1",
		// The repository is public, so the server never asks git for the credentials it holds.
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.proactiveAuth", "GIT_CONFIG_VALUE_0=basic",
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (c *gitClone) git(args ...string) string {
	c.p.t.Helper()
	out, err := c.run(c.dir, args...)
	if err != nil {
		c.p.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(out)
}

func (c *gitClone) refused(args ...string) {
	c.p.t.Helper()
	if out, err := c.run(c.dir, args...); err == nil {
		c.p.t.Errorf("git %v went through:\n%s", args, out)
	}
}

func (c *gitClone) commit(branch, from, file string) string {
	c.p.t.Helper()
	c.git("checkout", "-q", "-B", branch, from)
	if err := os.WriteFile(filepath.Join(c.dir, file), []byte(file+"\n"), 0o644); err != nil {
		c.p.t.Fatal(err)
	}
	c.git("add", file)
	c.git("commit", "-q", "-m", file)
	return c.git("rev-parse", "HEAD")
}

func (p *privateRepo) privateBranches() map[string]int64 {
	p.t.Helper()
	live, err := store.NewInviteListStore(p.db).LiveBranches(context.Background(), p.repo.ID)
	if err != nil {
		p.t.Fatal(err)
	}
	return live
}

func newPushedRepo(t *testing.T) (p *privateRepo, invited, stranger *gitClone) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	p = newPrivateRepo(t)
	srv := httptest.NewServer(p.h)
	t.Cleanup(srv.Close)
	return p, p.clone(srv, p.invitedID), p.clone(srv, p.strangerID)
}

func TestPrivatePush_Table(t *testing.T) {
	testutil.Parallel(t)
	p, invited, stranger := newPushedRepo(t)
	other, err := store.NewInviteListStore(p.db).Create(context.Background(), p.repo.ID, p.invitedID)
	if err != nil {
		t.Fatal(err)
	}
	hidden := "origin/" + hiddenBranch

	if out := stranger.git("ls-remote"); strings.Contains(out, hiddenBranch) || strings.Contains(out, p.hidden) {
		t.Errorf("an uninvited writer is told of the branch:\n%s", out)
	}
	if out := invited.git("ls-remote"); !strings.Contains(out, hiddenBranch) {
		t.Errorf("an invited writer isn't:\n%s", out)
	}
	if out, err := stranger.run(stranger.dir, "fetch", "origin", p.hidden); err == nil {
		t.Errorf("fetched a hidden commit by its SHA:\n%s", out)
	}

	invited.commit("more", hidden, "more.txt")
	invited.git("push", "-q", "origin", "more:"+hiddenBranch)

	// A new branch from it takes its list, and the output says so.
	invited.commit("built-on", hidden, "built.txt")
	if out := invited.git("push", "origin", "built-on"); !strings.Contains(out, "built-on is private") {
		t.Errorf("push output:\n%s", out)
	}
	if live := p.privateBranches(); live["built-on"] != p.list.ID {
		t.Errorf("private branches = %v", live)
	}

	// Another list's branch.
	invited.commit("elsewhere", "origin/main", "elsewhere.txt")
	if _, err := store.NewInviteListStore(p.db).AddBranch(context.Background(), p.repo.ID, "elsewhere", other.ID, &p.invitedID); err != nil {
		t.Fatal(err)
	}
	invited.git("push", "-q", "origin", "elsewhere")
	invited.git("checkout", "-q", "-B", "both", "elsewhere")
	invited.git("merge", "-q", "-m", "both", "more")

	refuse := func(c *gitClone, spec, want string) {
		t.Helper()
		out, err := c.run(c.dir, "push", "--force", "origin", spec)
		if err == nil || !strings.Contains(out, want) {
			t.Errorf("push %s: %v, want %q:\n%s", spec, err, want, out)
		}
	}
	refuse(invited, "both:new-both", service.ErrOtherInviteList.Error())
	refuse(invited, "both:elsewhere", service.ErrOtherInviteList.Error())
	refuse(invited, "more:main", service.ErrWouldPublish.Error())
	refuse(invited, "more:refs/tags/v1", service.ErrTagWouldPublish.Error())
	refuse(invited, "more:refs/notes/v1", service.ErrTagWouldPublish.Error())
	invited.commit("visible", "origin/main", "visible.txt")
	invited.git("push", "-q", "origin", "visible")
	refuse(invited, "more:visible", service.ErrWouldPublish.Error())

	// A stranger who has the commits from elsewhere can't publish them, nor learn a name.
	stranger.git("fetch", "-q", invited.dir, "more:more")
	for _, spec := range []string{"more:leak", "more:main", "more:refs/tags/leak"} {
		out, err := stranger.run(stranger.dir, "push", "--force", "origin", spec)
		if err == nil || strings.Contains(out, hiddenBranch) || strings.Contains(out, "testuser_i") {
			t.Errorf("push %s by a stranger: %v\n%s", spec, err, out)
		}
	}
	stranger.commit("mine", "origin/main", "mine.txt")
	refuse(stranger, "mine:"+hiddenBranch, service.ErrRefNameUnavailable.Error())
	refuse(stranger, "mine:"+hiddenBranch+"/below", service.ErrRefNameUnavailable.Error())
	hiddenDelete, _ := stranger.run(stranger.dir, "push", "origin", ":"+hiddenBranch)
	absentDelete, _ := stranger.run(stranger.dir, "push", "origin", ":"+absentBranch)
	if strings.ReplaceAll(hiddenDelete, hiddenBranch, "") != strings.ReplaceAll(absentDelete, absentBranch, "") {
		t.Errorf("delete of a hidden branch:\n%s\nof an absent one:\n%s", hiddenDelete, absentDelete)
	}
	stranger.git("push", "-q", "origin", "mine")

	// Deleting frees the name.
	invited.git("push", "-q", "origin", ":built-on")
	if _, ok := p.privateBranches()["built-on"]; ok {
		t.Error("a deleted branch keeps its name taken")
	}
	stranger.git("push", "-q", "origin", "mine:built-on")
}

func TestPrivatePush_Option(t *testing.T) {
	p, invited, stranger := newPushedRepo(t)
	c := stranger // Any writer can make one.

	c.commit("a", "origin/main", "a.txt")
	c.commit("b", "a", "b.txt")
	c.commit("apart", "origin/main", "apart.txt")
	out := c.git("push", "-o", "private", "-o", "shiny", "origin", "a", "b", "apart")
	if !strings.Contains(out, "a is private") || !strings.Contains(out, `"shiny" isn't known`) {
		t.Errorf("push output:\n%s", out)
	}
	live := p.privateBranches()
	if live["a"] == 0 || live["a"] != live["b"] || live["apart"] == 0 || live["apart"] == live["a"] || live["a"] == p.list.ID {
		t.Errorf("lists = %v, want a and b on one and apart on another", live)
	}
	if refs := invited.git("ls-remote"); strings.Contains(refs, "refs/heads/apart") {
		t.Error("the new branch is visible to another writer")
	}

	c.commit("a", "a", "a2.txt")
	c.git("push", "-q", "-o", "private", "origin", "a")
	c.commit("plain", "origin/main", "plain.txt")
	c.git("push", "-q", "origin", "plain")
	c.commit("plain", "plain", "plain2.txt")
	for _, spec := range []string{"plain", "plain:refs/tags/t1"} {
		if out, err := c.run(c.dir, "push", "-o", "private", "origin", spec); err == nil || !strings.Contains(out, "Make private") {
			t.Errorf("push -o private %s: %v\n%s", spec, err, out)
		}
	}
	if _, ok := p.privateBranches()["plain"]; ok {
		t.Error("a visible branch became private")
	}
	c.git("push", "-q", "-o", "private", "origin", ":plain")
}

func TestPrivatePush_FirstPrivateBranchOfARepository(t *testing.T) {
	p, _, stranger := newPushedRepo(t)
	testutil.Exec(t, p.db, `DELETE FROM private_branches WHERE repo_id = $1`, p.repo.ID)
	testutil.Exec(t, p.db, `UPDATE repositories SET private_refs_since = NULL WHERE id = $1`, p.repo.ID)
	stranger.commit("first", "origin/main", "first.txt")
	stranger.git("push", "-q", "-o", "private", "origin", "first")
	if p.privateBranches()["first"] == 0 {
		t.Error("the branch isn't private")
	}
	if rr := p.get(p.path+"/tree/first", p.invited); rr.Code != http.StatusNotFound {
		t.Errorf("another writer gets %d", rr.Code)
	}
	if rr := p.get(p.path+"/tree/first", p.stranger); rr.Code != http.StatusOK {
		t.Errorf("its creator gets %d", rr.Code)
	}
}

func TestPrivateBranch_WebBranchFromItIsPrivateToo(t *testing.T) {
	p := newPrivateRepo(t)
	if rr := p.post("/api/v1/repos"+p.path+"/branches", url.Values{"name": {"next"}, "from": {hiddenBranch}}, p.invited); rr.Code != http.StatusCreated {
		t.Fatalf("%d %s", rr.Code, rr.Body)
	}
	if live := p.privateBranches(); live["next"] != p.list.ID {
		t.Errorf("private branches = %v", live)
	}
	if rr := p.post("/api/v1/repos"+p.path+"/tags", url.Values{"name": {"v1"}, "from": {hiddenBranch}}, p.owner); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("a tag on it: %d %s", rr.Code, rr.Body)
	}
}
