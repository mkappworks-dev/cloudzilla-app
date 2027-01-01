package ssh

import (
	"context"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	gossh "golang.org/x/crypto/ssh"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestReceivePack_AMaintainerPushesToTheBranchOfAPullRequestFromAPrivateFork(t *testing.T) {
	e := newSSHPushEnv(t, false)
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	topic, other := plumbing.NewBranchReferenceName("topic"), plumbing.NewBranchReferenceName("other")
	side := testutil.WriteCommit(t, e.repo.Storer, "side")
	for name, sha := range map[plumbing.ReferenceName]plumbing.Hash{topic: e.base, other: side} {
		if err := e.repo.Storer.SetReference(plumbing.NewHashReference(name, sha)); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Exec(t, db, `UPDATE repositories SET private = TRUE WHERE id = $1`, e.repoID)

	sfx := testutil.UniqueSuffix(t)
	maintainer := testutil.SeedUser(t, db, "m_"+sfx)
	baseID := testutil.SeedRepo(t, db, maintainer, "testuser_m_"+sfx, "b_"+sfx)
	key := newKey(t)
	if _, err := e.svcs.SSHKey.AddKey(ctx, maintainer, "k", string(gossh.MarshalAuthorizedKey(key.PublicKey()))); err != nil {
		t.Fatal(err)
	}
	pr := &model.PullRequest{RepoID: baseID, AuthorID: e.userID, Number: 1, Title: "Topic", HeadBranch: "topic", BaseBranch: "main",
		HeadSHA: e.base.String(), State: model.PRStateOpen, HeadRepoID: &e.repoID, CrossRepo: true}
	if err := store.NewPullStore(db).Create(ctx, pr); err != nil {
		t.Fatal(err)
	}

	fetch := strings.Replace(e.command, "git-receive-pack", "git-upload-pack", 1)
	for _, command := range []string{fetch, e.command} {
		if got := runSSH(t, e.addr, key, command, "0000"); got.status != 1 || got.stderr != "repository not found\n" {
			t.Fatalf("%s before the switch: %d %q", command, got.status, got.stderr)
		}
	}
	base, err := e.svcs.Repo.GetByID(ctx, baseID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.HeadGrant.Allow(ctx, base, pr, service.HeadGranter{UserID: e.userID, Username: "author", MayWrite: true}); err != nil {
		t.Fatal(err)
	}

	got := runSSH(t, e.addr, key, fetch, "0000")
	if got.status != 0 || !strings.Contains(got.stdout, topic.String()) {
		t.Fatalf("fetch: %d %q", got.status, got.stderr)
	}
	for _, hidden := range []string{other.String(), side.String(), "refs/heads/main"} {
		if strings.Contains(got.stdout, hidden) {
			t.Errorf("the fork shows %s", hidden)
		}
	}
	for _, op := range []string{"download", "upload"} {
		if got := runSSH(t, e.addr, key, "git-lfs-authenticate "+e.path+".git "+op, ""); got.status != 1 || got.stderr != "repository not found\n" {
			t.Errorf("LFS %s: %d %q", op, got.status, got.stderr)
		}
	}

	as := *e
	as.key = key
	c := testutil.NewPushClient(t, e.repo)
	fix := c.Commit(e.base, map[string]string{"fix.txt": "fix"}, "Fix it")
	refs := as.push(t, c, &packp.Command{Name: topic, Old: e.base, New: fix}, create("brand-new", fix))
	if refs[topic] != "ok" || refs["refs/heads/brand-new"] != service.ErrNoHeadGrant.Error() {
		t.Errorf("push: %v", refs)
	}
	testutil.WaitForBackground(t)
	var pushes int
	if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = $1 AND target_id = $2 AND actor_id = $3`,
		model.AuditActionMaintainerPush, e.repoID, maintainer).Scan(&pushes); err != nil || pushes != 1 {
		t.Errorf("audit entries: %d, %v", pushes, err)
	}
}
