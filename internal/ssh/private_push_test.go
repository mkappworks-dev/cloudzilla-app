package ssh

import (
	"context"
	"encoding/pem"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	gossh "golang.org/x/crypto/ssh"

	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

func (r pushRepo) nativeGit(t *testing.T, key []byte) func(args ...string) (string, error) {
	t.Helper()
	for _, bin := range []string{"git", "ssh"} {
		if _, err := exec.LookPath(bin); err != nil {
			t.Skip(bin + " not installed")
		}
	}
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "key")
	if err := os.WriteFile(keyPath, key, 0o600); err != nil {
		t.Fatal(err)
	}
	host, port, err := net.SplitHostPort(r.addr)
	if err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(dir, "clone")
	run := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com",
			"GIT_SSH_COMMAND=ssh -F /dev/null -o IdentitiesOnly=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -i "+keyPath+" -p "+port)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run("clone", "-q", "ssh://git@"+host+r.path, clone); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	return func(args ...string) (string, error) { return run(append([]string{"-C", clone}, args...)...) }
}

func newKeyFile(t *testing.T) (file []byte, public string) {
	t.Helper()
	priv, signer := newPrivateKey(t)
	block, err := gossh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(block), string(gossh.MarshalAuthorizedKey(signer.PublicKey()))
}

func TestPrivatePush_SSH(t *testing.T) {
	r := seedPushRepo(t)
	file, public := newKeyFile(t)
	svcs := r.svcs
	if _, err := svcs.SSHKey.AddKey(context.Background(), r.ownerID, "native", public); err != nil {
		t.Fatal(err)
	}
	git := r.nativeGit(t, file)
	for _, args := range [][]string{{"checkout", "-q", "-b", "plan", "origin/main"}, {"commit", "-q", "--allow-empty", "-m", "plan"}} {
		if out, err := git(args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	out, err := git("push", "-o", "private", "origin", "plan")
	if err != nil || !strings.Contains(out, "plan is private") {
		t.Fatalf("push: %v\n%s", err, out)
	}
	live, err := store.NewInviteListStore(r.db).LiveBranches(context.Background(), r.id)
	if err != nil || live["plan"] == 0 {
		t.Errorf("private branches = %v, %v", live, err)
	}

	deployFile, deployPublic := newKeyFile(t)
	if _, err := svcs.DeployKey.Add(context.Background(), r.id, "deploy", deployPublic, false); err != nil {
		t.Fatal(err)
	}
	deploy := r.nativeGit(t, deployFile)
	if out, err := deploy("ls-remote"); err != nil || strings.Contains(out, "plan") {
		t.Errorf("a deploy key is told of the branch: %v\n%s", err, out)
	}
	for ref, want := range map[string]string{"plan": service.ErrRefNameUnavailable.Error(), "other": service.ErrNoPrivateOwner.Error()} {
		if out, err := deploy("push", "-o", "private", "origin", "origin/main:refs/heads/"+ref); err == nil || !strings.Contains(out, want) {
			t.Errorf("deploy key pushes %s: %v, want %q\n%s", ref, err, want, out)
		}
	}
	if h := svcs.Code.RefHash(context.Background(), service.FullViewOf(strings.Split(r.path, "/")[1], strings.TrimSuffix(strings.Split(r.path, "/")[2], ".git")), plumbing.NewBranchReferenceName("other")); h != "" {
		t.Error("the refused branch exists")
	}
}
