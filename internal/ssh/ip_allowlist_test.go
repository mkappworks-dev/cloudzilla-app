package ssh

import (
	"context"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
	gossh "golang.org/x/crypto/ssh"
)

// The test dials from 127.0.0.1. It uses its own database: an enabled rule in the
// shared one would refuse other packages' test requests.
func TestPublicKeyHandler_IPAllowlist(t *testing.T) {
	db := testutil.OpenFreshTestDB(t)
	ctx := context.Background()
	cfg := &config.Config{Git: config.GitConfig{ReposRoot: t.TempDir(), SSHHostKey: filepath.Join(t.TempDir(), "host_key")}}
	svcs := service.New(store.New(db), cfg)
	addr := serve(t, New(cfg.Git, svcs))

	sfx := testutil.UniqueSuffix(t)
	userID := testutil.SeedUser(t, db, sfx)
	repoID := testutil.SeedRepo(t, db, userID, "testuser_"+sfx, sfx)
	userKey, deployKey := newKey(t), newKey(t)
	if _, err := svcs.SSHKey.AddKey(ctx, userID, "k", string(gossh.MarshalAuthorizedKey(userKey.PublicKey()))); err != nil {
		t.Fatalf("add user key: %v", err)
	}
	if _, err := svcs.DeployKey.Add(ctx, repoID, "d", string(gossh.MarshalAuthorizedKey(deployKey.PublicKey())), false); err != nil {
		t.Fatalf("add deploy key: %v", err)
	}
	keys := map[string]gossh.Signer{"user key": userKey, "deploy key": deployKey}

	login := func(key gossh.Signer) error {
		client, err := gossh.Dial("tcp", addr, &gossh.ClientConfig{
			User: "git", Auth: []gossh.AuthMethod{gossh.PublicKeys(key)},
			HostKeyCallback: gossh.InsecureIgnoreHostKey(), Timeout: sessionTimeout,
		})
		if err == nil {
			_ = client.Close()
		}
		return err
	}

	rule, err := svcs.IPAllowlist.Add(ctx, "203.0.113.0/24", "", netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	for name, key := range keys {
		if err := login(key); err == nil || !strings.Contains(err.Error(), "unable to authenticate") {
			t.Errorf("%s from outside the allowlist: err = %v, want refused", name, err)
		}
	}

	if _, err := svcs.IPAllowlist.Add(ctx, "127.0.0.1", "", netip.Addr{}); err != nil {
		t.Fatal(err)
	}
	for name, key := range keys {
		if err := login(key); err != nil {
			t.Errorf("%s from an allowed address: %v", name, err)
		}
	}

	if _, err := svcs.IPAllowlist.Delete(ctx, rule.ID, netip.Addr{}); err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.IPAllowlist.DisableAll(ctx); err != nil {
		t.Fatal(err)
	}
	if err := login(userKey); err != nil {
		t.Errorf("with every rule disabled: %v", err)
	}
}
