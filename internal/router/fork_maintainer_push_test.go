package router_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

// maintained is a fork whose author opened pull request number from its branch topic into the base, where stranger writes
// and has no role on the fork.
type maintained struct {
	*privateRepo
	fork     *privateRepo
	srv      *httptest.Server
	author   *http.Cookie
	authorID int64
	number   int
	first    string
}

func newMaintained(t *testing.T, private bool) *maintained {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	m := &maintained{privateRepo: newPrivateRepo(t)}
	m.srv = httptest.NewServer(m.h)
	t.Cleanup(m.srv.Close)
	t.Cleanup(func() { testutil.WaitForBackground(t) })
	m.authorID, m.author = m.outsider("a")
	repo, err := m.svc.Repo.Fork(ctx, m.repo.OwnerName, m.repo.Name, m.authorID, m.username(m.authorID), service.ForkOptions{Name: "forked"})
	if err != nil {
		t.Fatal(err)
	}
	fork := *m.privateRepo
	fork.repo, fork.path, fork.owner = repo, "/"+repo.OwnerName+"/"+repo.Name, m.author
	m.fork = &fork
	m.fork.branch("topic", "main", m.authorID)
	m.fork.branch("unshared", "main", m.authorID)
	m.first = m.fork.tip("topic")
	if private {
		testutil.Exec(t, m.db, `UPDATE repositories SET private = TRUE WHERE id = $1`, repo.ID)
		repo.Private = true
	}
	rr := m.send(http.MethodPost, m.api("/pulls"), map[string]any{"title": "Topic", "head_branch": "topic", "base_branch": "main",
		"head_repo": repo.OwnerName + "/" + repo.Name}, m.author)
	var pr struct{ Number int }
	if rr.Code != http.StatusCreated || json.Unmarshal(rr.Body.Bytes(), &pr) != nil {
		t.Fatalf("open: %d %s", rr.Code, rr.Body)
	}
	m.number = pr.Number
	return m
}

func (m *maintained) allow() {
	m.t.Helper()
	by := service.HeadGranter{UserID: m.authorID, Username: m.username(m.authorID), MayWrite: true}
	if err := m.svc.HeadGrant.Allow(context.Background(), m.repo, m.pull(m.number), by); err != nil {
		m.t.Fatal(err)
	}
}

// maintainer has a clone whose origin is the fork.
func (m *maintained) maintainer() *gitClone {
	m.t.Helper()
	return m.fork.clone(m.srv, m.strangerID)
}

func (c *gitClone) says(want string, args ...string) {
	c.p.t.Helper()
	if out, err := c.run(c.dir, args...); err == nil || !strings.Contains(out, want) {
		c.p.t.Errorf("git %v: %v, want %q:\n%s", args, err, want, out)
	}
}

func TestMaintainerPush_OnlyThatBranchAndOnlyWhileOn(t *testing.T) {
	testutil.Parallel(t)
	m := newMaintained(t, false)
	c := m.maintainer()
	c.commit("topic", "origin/topic", "fix.txt")
	c.refused("push", "-q", "origin", "topic")
	m.allow()

	c.git("push", "-q", "origin", "topic")
	pushed := c.git("rev-parse", "topic")
	if got := m.fork.tip("topic"); got != pushed {
		t.Fatalf("topic is at %s", got)
	}
	testutil.WaitForBackground(t)
	if pr := m.pull(m.number); pr.HeadSHA != pushed {
		t.Errorf("the pull request is at %s", pr.HeadSHA)
	}

	refusal := service.ErrNoHeadGrant.Error()
	c.git("tag", "v1")
	for _, args := range [][]string{
		{"push", "origin", "+topic:unshared"},
		{"push", "origin", "+topic:main"},
		{"push", "origin", "topic:brand-new"},
		{"push", "origin", "v1"},
		{"push", "origin", ":topic"},
		{"push", "origin", "topic:refs/notes/x"},
	} {
		c.says(refusal, args...)
	}
	next := c.commit("topic", "topic", "more.txt")
	c.says(refusal, "push", "origin", "topic", "topic:brand-new")
	if m.fork.tip("topic") != next || m.fork.tip("brand-new") != "" {
		t.Errorf("a mixed push: topic %s, brand-new %q", m.fork.tip("topic"), m.fork.tip("brand-new"))
	}

	amended := c.commit("topic", "origin/main", "rewritten.txt")
	c.git("push", "-q", "--force", "origin", "topic")
	if m.fork.tip("topic") != amended {
		t.Error("a force push didn't land")
	}
	if n := m.scan(`SELECT COUNT(*) FROM audit_log WHERE action = 'pull.maintainer_push' AND target_id = $1 AND metadata->>'old' = $2`, m.fork.repo.ID, next); n != 1 {
		t.Errorf("audit entries that name the lost commit: %d", n)
	}

	c.commit("topic", "topic", "late.txt")
	if rr := m.send(http.MethodPatch, m.api("/pulls/%d", m.number), map[string]any{"state": "closed"}, m.stranger); rr.Code != http.StatusOK {
		t.Fatalf("close: %d %s", rr.Code, rr.Body)
	}
	c.refused("push", "-q", "origin", "topic")
	if rr := m.send(http.MethodPatch, m.api("/pulls/%d", m.number), map[string]any{"state": "open"}, m.stranger); rr.Code != http.StatusOK {
		t.Fatalf("reopen: %d %s", rr.Code, rr.Body)
	}
	c.refused("push", "-q", "origin", "topic")
}

func TestMaintainerPush_ChecksAgainOncePackArrived(t *testing.T) {
	m := newMaintained(t, false)
	m.allow()
	dir := m.gitDir(m.fork.repo)
	git, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	view, err := m.svc.HeadGrant.TransportView(context.Background(), m.fork.repo, m.strangerID)
	if err != nil {
		t.Fatal(err)
	}
	vet := m.svc.PushVet.Begin(context.Background(), m.fork.repo, git, m.strangerID, view)
	if err := store.NewPullStore(m.db).UpdateState(context.Background(), m.pull(m.number).ID, model.PRStateClosed); err != nil {
		t.Fatal(err)
	}
	if err := vet.Check(updateOf("topic", m.first, m.fork.tip("main"))); err != service.ErrNoHeadGrant {
		t.Errorf("err = %v", err)
	}
}

func TestMaintainerPush_WorkflowFilesAreRefused(t *testing.T) {
	testutil.Parallel(t)
	m := newMaintained(t, false)
	m.allow()
	c := m.maintainer()
	c.git("checkout", "-q", "-B", "topic", "origin/topic")
	if err := os.MkdirAll(filepath.Join(c.dir, ".cloudzilla/workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.commit("topic", "topic", ".cloudzilla/workflows/x.yml")
	c.says(service.ErrHeadGrantCIFiles.Error(), "push", "origin", "topic")
}

func TestMaintainerPush_APrivateForkShowsOneBranch(t *testing.T) {
	testutil.Parallel(t)
	m := newMaintained(t, true)
	unshared := m.fork.tip("unshared")
	tag := m.fork.commitTag("v1", "unshared")
	token, _, err := m.svc.AccessToken.Create(context.Background(), m.strangerID, service.NewToken{Name: "git", Scopes: []string{"repo:write"}})
	if err != nil {
		t.Fatal(err)
	}
	remote := strings.Replace(m.srv.URL, "://", "://git:"+token+"@", 1) + m.fork.path + ".git"
	c := &gitClone{p: m.privateRepo, dir: filepath.Join(t.TempDir(), "clone")}
	if out, err := c.run(t.TempDir(), "ls-remote", remote); err == nil {
		t.Fatalf("the fork is readable without the switch:\n%s", out)
	}
	m.allow()

	if out, err := c.run(t.TempDir(), "clone", "-q", "-b", "topic", remote, c.dir); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	if out := c.git("ls-remote", "-q"); out != m.first+"\tHEAD\n"+m.first+"\trefs/heads/topic" {
		t.Errorf("the fork shows:\n%s", out)
	}
	for what, sha := range map[string]string{"another branch's commit": unshared, "a tag's commit": tag} {
		if out, err := c.run(c.dir, "fetch", "origin", sha); err == nil {
			t.Errorf("fetched %s:\n%s", what, out)
		}
	}

	pushed := c.commit("topic", "origin/topic", "fix.txt")
	c.git("push", "-q", "origin", "topic")
	if m.fork.tip("topic") != pushed {
		t.Error("the push didn't land")
	}
	c.says(service.ErrNoHeadGrant.Error(), "push", "origin", "topic:unshared")

	// Moving the branch to a commit the pusher only knows the SHA of would show it to them.
	rr := m.rawPush(token, updateOf("topic", pushed, unshared))
	if m.fork.tip("topic") != pushed {
		t.Errorf("a hidden commit became the branch: %s", rr.Body)
	}

	for _, path := range []string{"", "/tree/topic", "/commits/topic", "/blob/topic/README.md", "/edit/topic/README.md", "/raw/topic/README.md", "/archive/topic.zip"} {
		if rr := m.get(m.fork.path+path, m.stranger); rr.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d", path, rr.Code)
		}
	}
	for _, path := range []string{"", "/branches", "/commits", "/pulls", "/contents/README.md?ref=topic"} {
		if rr := m.get("/api/v1/repos"+m.fork.path+path, m.stranger); rr.Code != http.StatusNotFound {
			t.Errorf("GET api %s: %d", path, rr.Code)
		}
	}
	lfs := httptest.NewRequest(http.MethodPost, m.fork.path+".git/info/lfs/objects/batch", strings.NewReader(`{"operation":"download","objects":[]}`))
	lfs.Header.Set("Content-Type", "application/vnd.git-lfs+json")
	lfs.SetBasicAuth("git", token)
	if rr := serve(m.h, lfs); rr.Code != http.StatusNotFound {
		t.Errorf("LFS: %d %s", rr.Code, rr.Body)
	}
}

func TestMaintainerPush_TokensNeedRepoWrite(t *testing.T) {
	m := newMaintained(t, false)
	m.allow()
	for scope, want := range map[string]int{model.ScopeRepoWrite: http.StatusOK, model.ScopePullsWrite: http.StatusForbidden} {
		token, _, err := m.svc.AccessToken.Create(context.Background(), m.strangerID, service.NewToken{Name: scope, Scopes: []string{scope}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, m.fork.path+".git/info/refs?service=git-receive-pack", nil)
		req.SetBasicAuth("git", token)
		if rr := serve(m.h, req); rr.Code != want {
			t.Errorf("%s: %d %s", scope, rr.Code, rr.Body)
		}
	}
}

func (p *privateRepo) commitTag(name, branch string) string {
	p.t.Helper()
	git, err := gogit.PlainOpen(p.gitDir(p.repo))
	if err != nil {
		p.t.Fatal(err)
	}
	p.branch("tagged", branch, p.strangerID)
	sha := p.tip("tagged")
	if err := git.Storer.SetReference(plumbing.NewHashReference(plumbing.NewTagReferenceName(name), plumbing.NewHash(sha))); err != nil {
		p.t.Fatal(err)
	}
	p.deleteBranch("tagged")
	return sha
}

func updateOf(branch, from, to string) *packp.Command {
	return &packp.Command{Name: plumbing.NewBranchReferenceName(branch), Old: plumbing.NewHash(from), New: plumbing.NewHash(to)}
}

// rawPush sends commands without the objects, as no real client would.
func (m *maintained) rawPush(token string, cmds ...*packp.Command) *httptest.ResponseRecorder {
	m.t.Helper()
	body := testutil.NewPushClientOn(m.t, nil, memory.NewStorage()).Request(cmds...)
	req := httptest.NewRequest(http.MethodPost, m.fork.path+".git/git-receive-pack", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/x-git-receive-pack-request")
	req.SetBasicAuth("git", token)
	return serve(m.h, req)
}

func TestMaintainerPush_FollowsARenamedFork(t *testing.T) {
	m := newMaintained(t, true)
	m.allow()
	c := m.maintainer()
	if err := m.svc.Repo.RenameRepo(t.Context(), m.fork.repo, m.authorID, "renamed"); err != nil {
		t.Fatal(err)
	}
	if out, err := c.run(c.dir, "fetch", "origin"); err != nil {
		t.Errorf("fetch from the old address: %v\n%s", err, out)
	}
}
