package ssh

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	gitssh "github.com/go-git/go-git/v5/plumbing/transport/ssh"
	gossh "golang.org/x/crypto/ssh"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestPush_NothingOutsideHearsOfAPrivateBranch(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	reposRoot := t.TempDir()
	cfg := &config.Config{Git: config.GitConfig{ReposRoot: reposRoot, SSHHostKey: filepath.Join(t.TempDir(), "host_key")}}
	svcs := service.New(store.New(db), cfg)
	addr := serve(t, New(cfg.Git, svcs))
	sfx := testutil.UniqueSuffix(t)
	me, name := "testuser_"+sfx, "testrepo_"+sfx
	meID := testutil.SeedUser(t, db, sfx)
	repoID := testutil.SeedRepo(t, db, meID, me, sfx)
	if _, err := gogit.PlainInit(filepath.Join(reposRoot, me, name+".git"), true); err != nil {
		t.Fatal(err)
	}
	key := newKey(t)
	if _, err := svcs.SSHKey.AddKey(ctx, meID, "k", string(gossh.MarshalAuthorizedKey(key.PublicKey()))); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `INSERT INTO webhooks (repo_id, url, events) VALUES ($1, 'http://127.0.0.1:1/hook', 'push,create,delete')`, repoID)
	lists := store.NewInviteListStore(db)
	l, err := lists.Create(ctx, repoID, meID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lists.AddBranch(ctx, repoID, "quiet", l.ID, &meID); err != nil {
		t.Fatal(err)
	}

	local, err := gogit.PlainInit(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	tip := testutil.WriteCommit(t, local.Storer, "one")
	if err := local.Storer.SetReference(plumbing.NewHashReference("refs/heads/work", tip)); err != nil {
		t.Fatal(err)
	}
	remote, err := local.CreateRemote(&gitconfig.RemoteConfig{Name: "origin", URLs: []string{"ssh://git@" + addr + "/" + me + "/" + name + ".git"}})
	if err != nil {
		t.Fatal(err)
	}
	auth := &gitssh.PublicKeys{User: "git", Signer: key}
	auth.HostKeyCallback = gossh.InsecureIgnoreHostKey()
	push := func(spec string) {
		t.Helper()
		if err := remote.Push(&gogit.PushOptions{RemoteName: "origin", Auth: auth, RefSpecs: []gitconfig.RefSpec{gitconfig.RefSpec(spec)}}); err != nil {
			t.Fatalf("push %s: %v", spec, err)
		}
	}
	told := func() (n int) {
		t.Helper()
		if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM webhook_deliveries d JOIN webhooks w ON w.id = d.webhook_id WHERE w.repo_id = $1)
			+ (SELECT COUNT(*) FROM events WHERE repo_id = $1)`, repoID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	push("refs/heads/work:refs/heads/quiet")
	push(":refs/heads/quiet")
	time.Sleep(300 * time.Millisecond)
	if n := told(); n != 0 {
		t.Errorf("a private branch and its deletion were told %d times", n)
	}
	push("refs/heads/work:refs/heads/main")
	for range 100 {
		if told() == 3 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("a visible branch was told %d times, want create, push and the feed", told())
}
