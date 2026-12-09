package ssh

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestLFSAuthenticate(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	cfg := &config.Config{
		Server: config.ServerConfig{BaseURL: "http://forge.test"},
		Auth:   config.AuthConfig{JWTSecret: "test-secret"},
		Git:    config.GitConfig{ReposRoot: t.TempDir(), SSHHostKey: filepath.Join(t.TempDir(), "host_key")},
		LFS:    config.LFSConfig{Enabled: true, MaxObjectBytes: 1 << 20, GCGrace: time.Hour},
	}
	svcs := service.New(store.New(db), cfg)
	addr := serve(t, New(cfg.Git, svcs))

	sfx := testutil.UniqueSuffix(t)
	me, other := "testuser_lfs_"+sfx, "testuser_lfso_"+sfx
	meID := testutil.SeedUser(t, db, "lfs_"+sfx)
	otherID := testutil.SeedUser(t, db, "lfso_"+sfx)
	mine, theirs := "testrepo_lfs_"+sfx, "testrepo_lfso_"+sfx
	mineID := testutil.SeedRepo(t, db, meID, me, "lfs_"+sfx)
	theirsID := testutil.SeedRepo(t, db, otherID, other, "lfso_"+sfx)
	testutil.Exec(t, db, `UPDATE repositories SET private = true WHERE id = $1`, theirsID)

	userKey, roKey := newKey(t), newKey(t)
	if _, err := svcs.SSHKey.AddKey(ctx, meID, "k", string(gossh.MarshalAuthorizedKey(userKey.PublicKey()))); err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.DeployKey.Add(ctx, mineID, "ro", string(gossh.MarshalAuthorizedKey(roKey.PublicKey())), true); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{me + "/" + mine + ".git", "/" + me + "/" + mine} {
		got := runSSH(t, addr, userKey, "git-lfs-authenticate "+path+" upload", "")
		if got.status != 0 {
			t.Fatalf("%s: %+v", path, got)
		}
		var resp struct {
			Href      string            `json:"href"`
			Header    map[string]string `json:"header"`
			ExpiresIn int               `json:"expires_in"`
		}
		if err := json.Unmarshal([]byte(got.stdout), &resp); err != nil {
			t.Fatalf("response %q: %v", got.stdout, err)
		}
		if want := "http://forge.test/" + me + "/" + mine + ".git/info/lfs"; resp.Href != want || resp.ExpiresIn != 3600 {
			t.Errorf("got href %q expires_in %d, want %q 3600", resp.Href, resp.ExpiresIn, want)
		}
		claims, err := svcs.LFS.VerifyToken(strings.TrimPrefix(resp.Header["Authorization"], "LFS "))
		if err != nil || claims.RepoID != mineID || claims.Principal.UserID != meID || claims.Operation != service.LFSUpload {
			t.Errorf("token claims %+v, %v", claims, err)
		}
	}

	if got := runSSH(t, addr, roKey, "git-lfs-authenticate "+me+"/"+mine+".git download", ""); got.status != 0 {
		t.Errorf("read-only deploy key download: %+v", got)
	}
	for _, tc := range []struct {
		name, command, want string
		key                 gossh.Signer
	}{
		{"read-only deploy key upload", "git-lfs-authenticate " + me + "/" + mine + ".git upload", "access denied\n", roKey},
		{"private repository", "git-lfs-authenticate " + other + "/" + theirs + ".git download", "repository not found\n", userKey},
		{"bad operation", "git-lfs-authenticate " + me + "/" + mine + ".git delete", "usage: git-lfs-authenticate <path> upload|download\n", userKey},
		{"transfer protocol", "git-lfs-transfer " + me + "/" + mine + ".git download", "unsupported git command: git-lfs-transfer\n", userKey},
	} {
		if got := runSSH(t, addr, tc.key, tc.command, ""); got != (sshResult{stderr: tc.want, status: 1}) {
			t.Errorf("%s: got %+v, want %q", tc.name, got, tc.want)
		}
	}

	cfg.LFS.Enabled = false
	off := serve(t, New(cfg.Git, service.New(store.New(db), cfg)))
	if got := runSSH(t, off, userKey, "git-lfs-authenticate "+me+"/"+mine+".git download", ""); got.status != 1 {
		t.Errorf("disabled: %+v", got)
	}
}
