package ssh

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gliderlabs/ssh"
	gogit "github.com/go-git/go-git/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
	gossh "golang.org/x/crypto/ssh"
)

const sessionTimeout = 10 * time.Second

type sshResult struct {
	stdout, stderr string
	status         int
}

func serve(t *testing.T, s *Server) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	go func() { _ = s.srv.Serve(ln) }()
	t.Cleanup(func() { _ = s.srv.Close() })
	return ln.Addr().String()
}

func newKey(t *testing.T) gossh.Signer {
	t.Helper()
	_, signer := newPrivateKey(t)
	return signer
}

func newPrivateKey(t *testing.T) (ed25519.PrivateKey, gossh.Signer) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	signer, err := gossh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	return priv, signer
}

// Keeps stdin open until the server ends the session, as git's ssh transport does. An empty command requests a shell.
func runSSH(t *testing.T, addr string, key gossh.Signer, command, stdin string) sshResult {
	t.Helper()
	client := dial(t, addr, key)
	defer func() { _ = client.Close() }()
	hung := time.AfterFunc(sessionTimeout, func() { _ = client.Close() })
	sess, err := client.NewSession()
	if err != nil {
		t.Fatalf("new session: %v", err)
	}
	var stdout, stderr bytes.Buffer
	sess.Stdout = &stdout
	sess.Stderr = &stderr
	in, err := sess.StdinPipe()
	if err != nil {
		t.Fatalf("stdin pipe: %v", err)
	}
	if command == "" {
		err = sess.Shell()
	} else {
		err = sess.Start(command)
	}
	if err != nil {
		t.Fatalf("start %q: %v", command, err)
	}
	// The server stops reading early when it refuses the request.
	_, _ = io.WriteString(in, stdin)
	err = sess.Wait()
	if !hung.Stop() {
		t.Fatalf("%q: the server didn't end the session within %v", command, sessionTimeout)
	}
	return sshResult{stdout: stdout.String(), stderr: stderr.String(), status: exitStatus(t, command, err)}
}

func dial(t *testing.T, addr string, key gossh.Signer) *gossh.Client {
	t.Helper()
	client, err := gossh.Dial("tcp", addr, &gossh.ClientConfig{
		User:            "git",
		Auth:            []gossh.AuthMethod{gossh.PublicKeys(key)},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
		Timeout:         sessionTimeout,
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	return client
}

func exitStatus(t *testing.T, command string, err error) int {
	t.Helper()
	var exitErr *gossh.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exitErr):
		return exitErr.ExitStatus()
	default:
		t.Fatalf("run %q: %v", command, err)
		return 0
	}
}

func TestSessionHandler_RequestErrorsGoToStderr(t *testing.T) {
	s := New(config.GitConfig{SSHHostKey: filepath.Join(t.TempDir(), "host_key")}, nil)
	// publicKeyHandler needs the database; these errors come before any lookup.
	s.srv.PublicKeyHandler = func(ssh.Context, ssh.PublicKey) bool { return true }
	addr := serve(t, s)
	key := newKey(t)

	for _, tc := range []struct{ name, command, want string }{
		{"no command", "", "no git command provided\n"},
		{"unsupported command", "ls", "unsupported git command: ls\n"},
		{"no repository path", "git-upload-pack", "git command requires repository path\n"},
		{"no identity", "git-upload-pack '/owner/repo.git'", "authentication required\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runSSH(t, addr, key, tc.command, "")
			want := sshResult{stderr: tc.want, status: 1}
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func TestSessionHandler_RepoErrorsGoToStderr(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	reposRoot := t.TempDir()
	cfg := &config.Config{Git: config.GitConfig{ReposRoot: reposRoot, SSHHostKey: filepath.Join(t.TempDir(), "host_key")}}
	svcs := service.New(store.New(db), cfg)
	addr := serve(t, New(cfg.Git, svcs))

	sfx := testutil.UniqueSuffix(t)
	me, other := "testuser_me_"+sfx, "testuser_other_"+sfx
	meID := testutil.SeedUser(t, db, "me_"+sfx)
	otherID := testutil.SeedUser(t, db, "other_"+sfx)
	mine, archived, theirs, theirsPublic := "testrepo_mine_"+sfx, "testrepo_archived_"+sfx, "testrepo_theirs_"+sfx, "testrepo_theirspub_"+sfx
	mineID := testutil.SeedRepo(t, db, meID, me, "mine_"+sfx)
	archivedID := testutil.SeedRepo(t, db, meID, me, "archived_"+sfx)
	theirsID := testutil.SeedRepo(t, db, otherID, other, "theirs_"+sfx)
	testutil.SeedRepo(t, db, otherID, other, "theirspub_"+sfx)
	testutil.Exec(t, db, `UPDATE repositories SET is_archived = true WHERE id = $1`, archivedID)
	mirrored := "testrepo_mirrored_" + sfx
	mirroredID := testutil.SeedRepo(t, db, meID, me, "mirrored_"+sfx)
	testutil.Exec(t, db, `INSERT INTO repo_mirrors (repo_id, remote_url, interval_seconds, next_sync_at) VALUES ($1, 'https://example.com/x.git', 3600, NOW())`, mirroredID)
	testutil.Exec(t, db, `UPDATE repositories SET private = true WHERE id = $1`, theirsID)
	if _, err := gogit.PlainInit(filepath.Join(reposRoot, me, mine+".git"), true); err != nil {
		t.Fatalf("init %s: %v", mine, err)
	}

	userKey, deployKey := newKey(t), newKey(t)
	if _, err := svcs.SSHKey.AddKey(ctx, meID, "k", string(gossh.MarshalAuthorizedKey(userKey.PublicKey()))); err != nil {
		t.Fatalf("add user key: %v", err)
	}
	if _, err := svcs.DeployKey.Add(ctx, mineID, "d", string(gossh.MarshalAuthorizedKey(deployKey.PublicKey())), true); err != nil {
		t.Fatalf("add deploy key: %v", err)
	}

	for _, tc := range []struct {
		name    string
		key     gossh.Signer
		command string
		want    string
	}{
		{"invalid path", userKey, "git-upload-pack '/" + mine + ".git'", "invalid repository path format\n"},
		{"repository not found", userKey, "git-upload-pack '/" + me + "/missing.git'", "repository not found\n"},
		{"no read access", userKey, "git-upload-pack '/" + other + "/" + theirs + ".git'", "repository not found\n"},
		{"no read access, push", userKey, "git-receive-pack '/" + other + "/" + theirs + ".git'", "repository not found\n"},
		{"no write access", userKey, "git-receive-pack '/" + other + "/" + theirsPublic + ".git'", "access denied\n"},
		{"push to archived repo", userKey, "git-receive-pack '/" + me + "/" + archived + ".git'", "Repository is archived and read-only.\n"},
		{"push to pull mirror", userKey, "git-receive-pack '/" + me + "/" + mirrored + ".git'", "Repository is a mirror and is read-only.\n"},
		{"no repository directory", userKey, "git-upload-pack '/" + me + "/" + archived + ".git'", "failed to open repository\n"},
		{"deploy key for another repo", deployKey, "git-upload-pack '/" + me + "/" + archived + ".git'", "deploy key not authorized for this repository\n"},
		{"deploy key for a private repo", deployKey, "git-upload-pack '/" + other + "/" + theirs + ".git'", "repository not found\n"},
		{"read-only deploy key push", deployKey, "git-receive-pack '/" + me + "/" + mine + ".git'", "deploy key is read-only\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runSSH(t, addr, tc.key, tc.command, "")
			want := sshResult{stderr: tc.want, status: 1}
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}

	t.Run("error after the ref advertisement", func(t *testing.T) {
		got := runSSH(t, addr, userKey, "git-upload-pack '/"+me+"/"+mine+".git'", "000ahello\n")
		if !strings.HasPrefix(got.stderr, "error: decode upload-pack request: ") || got.status != 1 {
			t.Errorf("got stderr %q, exit %d; want the decode error on stderr, exit 1", got.stderr, got.status)
		}
		if strings.Contains(got.stdout, "error") {
			t.Errorf("stdout carries the error: %q", got.stdout)
		}
	})

	for _, svc := range []string{"git-upload-pack", "git-receive-pack"} {
		t.Run(svc+" flush-only request", func(t *testing.T) {
			got := runSSH(t, addr, userKey, svc+" '/"+me+"/"+mine+".git'", "0000")
			if got.stderr != "" || got.status != 0 {
				t.Errorf("got stderr %q, exit %d; want no stderr, exit 0", got.stderr, got.status)
			}
		})
	}
}

func TestSessionHandler_Alias(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	reposRoot := t.TempDir()
	cfg := &config.Config{Git: config.GitConfig{ReposRoot: reposRoot, SSHHostKey: filepath.Join(t.TempDir(), "host_key")}}
	svcs := service.New(store.New(db), cfg)
	addr := serve(t, New(cfg.Git, svcs))

	sfx := testutil.UniqueSuffix(t)
	me, other := "testuser_me_"+sfx, "testuser_other_"+sfx
	meID := testutil.SeedUser(t, db, "me_"+sfx)
	otherID := testutil.SeedUser(t, db, "other_"+sfx)
	mine, archived := "testrepo_mine_"+sfx, "testrepo_archived_"+sfx
	mineID := testutil.SeedRepo(t, db, meID, me, "mine_"+sfx)
	theirsID := testutil.SeedRepo(t, db, otherID, other, "theirs_"+sfx)
	archivedID := testutil.SeedRepo(t, db, meID, me, "archived_"+sfx)
	testutil.Exec(t, db, `UPDATE repositories SET private = true WHERE id = $1`, theirsID)
	testutil.Exec(t, db, `UPDATE repositories SET is_archived = true WHERE id = $1`, archivedID)
	for _, name := range []string{mine, archived} {
		if _, err := gogit.PlainInit(filepath.Join(reposRoot, me, name+".git"), true); err != nil {
			t.Fatalf("init %s: %v", name, err)
		}
	}
	alias := func(repoID int64, owner, tag string) string {
		old := "old_" + tag + "_" + sfx
		testutil.Exec(t, db, `INSERT INTO repo_aliases (repo_id, owner_name, name) VALUES ($1, $2, $3)`, repoID, owner, old)
		return old
	}
	oldMine, oldTheirs, oldArchived := alias(mineID, me, "mine"), alias(theirsID, other, "theirs"), alias(archivedID, me, "archived")

	userKey, strangerKey, deployKey, readOnlyKey := newKey(t), newKey(t), newKey(t), newKey(t)
	strangerID := testutil.SeedUser(t, db, "stranger_"+sfx)
	for key, id := range map[gossh.Signer]int64{userKey: meID, strangerKey: strangerID} {
		if _, err := svcs.SSHKey.AddKey(ctx, id, "k", string(gossh.MarshalAuthorizedKey(key.PublicKey()))); err != nil {
			t.Fatalf("add user key: %v", err)
		}
	}
	if _, err := svcs.DeployKey.Add(ctx, mineID, "rw", string(gossh.MarshalAuthorizedKey(deployKey.PublicKey())), false); err != nil {
		t.Fatalf("add deploy key: %v", err)
	}
	if _, err := svcs.DeployKey.Add(ctx, mineID, "ro", string(gossh.MarshalAuthorizedKey(readOnlyKey.PublicKey())), true); err != nil {
		t.Fatalf("add read-only deploy key: %v", err)
	}

	former := "former_" + sfx
	testutil.Exec(t, db, `INSERT INTO user_aliases (user_id, name, held_until) VALUES ($1, $2, NOW())`, meID, former)

	hint := "warning: repository moved to " + me + "/" + mine + "; update your remote\n"
	for _, tc := range []struct {
		name       string
		key        gossh.Signer
		command    string
		wantStderr string
		wantStatus int
	}{
		{"fetch", userKey, "git-upload-pack '/" + me + "/" + oldMine + ".git'", hint, 0},
		{"push", userKey, "git-receive-pack '/" + me + "/" + oldMine + ".git'", hint, 0},
		{"fetch under the owner's former name", userKey, "git-upload-pack '/" + former + "/" + mine + ".git'", hint, 0},
		{"repository renamed before its owner", userKey, "git-upload-pack '/" + former + "/" + oldMine + ".git'", hint, 0},
		{"deploy key bound to the repo", deployKey, "git-receive-pack '/" + me + "/" + oldMine + ".git'", hint, 0},
		{"read-only deploy key push", readOnlyKey, "git-receive-pack '/" + me + "/" + oldMine + ".git'", "deploy key is read-only\n", 1},
		{"reader of a private repo's alias, fetch", userKey, "git-upload-pack '/" + other + "/" + oldTheirs + ".git'", "repository not found\n", 1},
		{"stranger, private repo's alias", strangerKey, "git-upload-pack '/" + other + "/" + oldTheirs + ".git'", "repository not found\n", 1},
		{"stranger, missing repo", strangerKey, "git-upload-pack '/" + other + "/nothing_" + sfx + ".git'", "repository not found\n", 1},
		{"deploy key for another repo, private alias", deployKey, "git-upload-pack '/" + other + "/" + oldTheirs + ".git'", "repository not found\n", 1},
		{"deploy key for another repo, public alias", readOnlyKey, "git-upload-pack '/" + me + "/" + oldArchived + ".git'", "deploy key not authorized for this repository\n", 1},
		{"push to archived repo's alias", userKey, "git-receive-pack '/" + me + "/" + oldArchived + ".git'", "Repository is archived and read-only.\n", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runSSH(t, addr, tc.key, tc.command, "0000")
			if got.stderr != tc.wantStderr || got.status != tc.wantStatus {
				t.Errorf("got stderr %q, exit %d; want %q, exit %d", got.stderr, got.status, tc.wantStderr, tc.wantStatus)
			}
			if strings.Contains(got.stdout, "warning") {
				t.Errorf("stdout carries the hint: %q", got.stdout)
			}
		})
	}
}

func TestSuspendedOwner_KeysRefused(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	reposRoot := t.TempDir()
	cfg := &config.Config{Git: config.GitConfig{ReposRoot: reposRoot, SSHHostKey: filepath.Join(t.TempDir(), "host_key")}}
	svcs := service.New(store.New(db), cfg)
	addr := serve(t, New(cfg.Git, svcs))

	sfx := testutil.UniqueSuffix(t)
	owner := "testuser_susp_" + sfx
	ownerID := testutil.SeedUser(t, db, "susp_"+sfx)
	repo := "testrepo_susp_" + sfx
	repoID := testutil.SeedRepo(t, db, ownerID, owner, "susp_"+sfx)
	if _, err := gogit.PlainInit(filepath.Join(reposRoot, owner, repo+".git"), true); err != nil {
		t.Fatalf("init: %v", err)
	}
	userKey, deployKey := newKey(t), newKey(t)
	if _, err := svcs.SSHKey.AddKey(ctx, ownerID, "k", string(gossh.MarshalAuthorizedKey(userKey.PublicKey()))); err != nil {
		t.Fatalf("add user key: %v", err)
	}
	if _, err := svcs.DeployKey.Add(ctx, repoID, "d", string(gossh.MarshalAuthorizedKey(deployKey.PublicKey())), true); err != nil {
		t.Fatalf("add deploy key: %v", err)
	}
	clone := "git-upload-pack '/" + owner + "/" + repo + ".git'"

	// The user's own key, also registered as a deploy key on someone else's repo.
	otherID := testutil.SeedUser(t, db, "susp_other_"+sfx)
	other, otherRepo := "testuser_susp_other_"+sfx, "testrepo_susp_other_"+sfx
	otherRepoID := testutil.SeedRepo(t, db, otherID, other, "susp_other_"+sfx)
	if _, err := gogit.PlainInit(filepath.Join(reposRoot, other, otherRepo+".git"), true); err != nil {
		t.Fatalf("init: %v", err)
	}
	testutil.Exec(t, db, `INSERT INTO deploy_keys (repo_id, title, public_key, fingerprint) SELECT $1, 'dup', public_key, fingerprint FROM ssh_keys WHERE user_id = $2`, otherRepoID, ownerID)

	testutil.Exec(t, db, `UPDATE users SET suspended_at = NOW() WHERE id = $1`, ownerID)
	if client, err := gossh.Dial("tcp", addr, &gossh.ClientConfig{
		User: "git", Auth: []gossh.AuthMethod{gossh.PublicKeys(userKey)},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(), Timeout: sessionTimeout,
	}); err == nil {
		_ = client.Close()
		t.Error("a suspended user's key passed the handshake")
	}
	want := sshResult{stderr: "repository owner's account is suspended\n", status: 1}
	if got := runSSH(t, addr, deployKey, clone, ""); got != want {
		t.Errorf("deploy key while owner suspended: got %+v, want %+v", got, want)
	}

	testutil.Exec(t, db, `UPDATE users SET suspended_at = NULL WHERE id = $1`, ownerID)
	for name, key := range map[string]gossh.Signer{"user key": userKey, "deploy key": deployKey} {
		if got := runSSH(t, addr, key, clone, "0000"); got.status != 0 {
			t.Errorf("%s after unsuspension: got %+v", name, got)
		}
	}
}

func TestBannedWriter_ReadsAndCantPush(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	reposRoot := t.TempDir()
	cfg := &config.Config{Git: config.GitConfig{ReposRoot: reposRoot, SSHHostKey: filepath.Join(t.TempDir(), "host_key")}}
	svcs := service.New(store.New(db), cfg)
	addr := serve(t, New(cfg.Git, svcs))

	sfx := testutil.UniqueSuffix(t)
	ownerID, writerID := testutil.SeedUser(t, db, sfx), testutil.SeedUser(t, db, "w_"+sfx)
	owner, repo := "testuser_"+sfx, "testrepo_"+sfx
	repoID := testutil.SeedRepo(t, db, ownerID, owner, sfx)
	if _, err := gogit.PlainInit(filepath.Join(reposRoot, owner, repo+".git"), true); err != nil {
		t.Fatal(err)
	}
	if err := store.NewRepoStore(db).AddPermission(ctx, repoID, writerID, "writer"); err != nil {
		t.Fatal(err)
	}
	key := newKey(t)
	if _, err := svcs.SSHKey.AddKey(ctx, writerID, "k", string(gossh.MarshalAuthorizedKey(key.PublicKey()))); err != nil {
		t.Fatal(err)
	}
	path := " '/" + owner + "/" + repo + ".git'"
	if got := runSSH(t, addr, key, "git-receive-pack"+path, "0000"); got.status != 0 {
		t.Fatalf("push before the ban: %+v", got)
	}
	if _, err := svcs.Contribution.Ban(ctx, &model.Repository{ID: repoID, OwnerID: ownerID, OwnerName: owner, Name: repo}, ownerID, owner, "testuser_w_"+sfx, false); err != nil {
		t.Fatal(err)
	}
	if got := runSSH(t, addr, key, "git-receive-pack"+path, "0000"); got != (sshResult{stderr: "You can't contribute to this repository.\n", status: 1}) {
		t.Errorf("push: %+v", got)
	}
	if got := runSSH(t, addr, key, "git-upload-pack"+path, "0000"); got.status != 0 {
		t.Errorf("clone: %+v", got)
	}
}
