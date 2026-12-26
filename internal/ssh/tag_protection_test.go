package ssh

import (
	"context"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	gossh "golang.org/x/crypto/ssh"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestTagRule_SSH(t *testing.T) {
	e := newSSHPushEnv(t, false)
	ctx := context.Background()
	deployKey := newKey(t)
	if _, err := e.svcs.DeployKey.Add(ctx, e.repoID, "d", string(gossh.MarshalAuthorizedKey(deployKey.PublicKey())), false); err != nil {
		t.Fatal(err)
	}
	c := testutil.NewPushClient(t, e.repo)
	const v1 = plumbing.ReferenceName("refs/tags/v1")
	create := &packp.Command{Name: v1, New: e.base}
	owner := []model.BranchAllowance{{UserID: &e.userID}}
	rule := &model.TagProtection{RepoID: e.repoID, Pattern: "v*", RestrictCreation: true, AllowWorkflows: true, AllowAdminBypass: true, CreateAllowances: owner}
	if err := e.svcs.TagProtection.Create(ctx, rule); err != nil {
		t.Fatal(err)
	}

	userKey := e.key
	e.key = deployKey
	if got := e.push(t, c, create)[v1]; got != `tag protected by rule "v*": you may not create it` {
		t.Errorf("deploy key create = %q", got)
	}
	e.key = userKey
	if got := e.push(t, c, create)[v1]; got != "ok" {
		t.Errorf("listed create = %q", got)
	}
	e.key = deployKey
	if got := e.push(t, c, &packp.Command{Name: v1, Old: e.base})[v1]; got != `tag protected by rule "v*": it can't be moved or deleted` {
		t.Errorf("deploy key delete = %q", got)
	}
	if ref, err := e.repo.Reference(v1, true); err != nil || ref.Hash() != e.base {
		t.Errorf("v1 = %v, %v", ref, err)
	}
}
