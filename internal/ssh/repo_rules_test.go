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

func TestPushRules_SSH(t *testing.T) {
	e := newSSHPushEnv(t, false)
	if err := e.svcs.PushRule.Save(context.Background(), &model.PushRules{
		RepoID: e.repoID, MaxFileBytes: 1024, ProtectedPaths: []string{"deploy/**"}, CommitMessagePattern: "^fix: ",
	}); err != nil {
		t.Fatal(err)
	}
	c := testutil.NewPushClient(t, e.repo)
	for name, tt := range map[string]struct {
		files map[string]string
		msg   string
		want  string
	}{
		"size":    {map[string]string{"big": strings.Repeat("x", 4096)}, "fix: x", "file too large: big in "},
		"path":    {map[string]string{"deploy/a": "a"}, "fix: x", "protected path: deploy/a, "},
		"message": {map[string]string{"a": "a"}, "x", "commit message: "},
		"fine":    {map[string]string{"a": "a"}, "fix: x", "ok"},
	} {
		got := e.push(t, c, create(name, c.Commit(e.base, tt.files, tt.msg)))[plumbing.NewBranchReferenceName(name)]
		if !strings.HasPrefix(got, tt.want) {
			t.Errorf("%s = %q, want %q", name, got, tt.want)
		}
	}
}

func TestRepoRules_SSH_ThroughAFormerUsername(t *testing.T) {
	e := newSSHPushEnv(t, false)
	ctx := context.Background()
	if err := e.svcs.TagProtection.Create(ctx, &model.TagProtection{RepoID: e.repoID, Pattern: "v*", RestrictCreation: true}); err != nil {
		t.Fatal(err)
	}
	if err := e.svcs.PushRule.Save(ctx, &model.PushRules{RepoID: e.repoID, ProtectedPaths: []string{"deploy/**"}}); err != nil {
		t.Fatal(err)
	}
	c := testutil.NewPushClient(t, e.repo)
	protected := c.Commit(e.base, map[string]string{"deploy/a": "a"}, "x")
	fine := c.Commit(e.base, map[string]string{"a": "a"}, "x")
	if _, err := e.svcs.User.Rename(ctx, e.userID, "renamed_"+testutil.UniqueSuffix(t), service.RenameOptions{}); err != nil {
		t.Fatal(err)
	}

	const v1 = plumbing.ReferenceName("refs/tags/v1")
	if got := e.push(t, c, &packp.Command{Name: v1, New: e.base})[v1]; !strings.HasPrefix(got, `tag protected by rule "v*"`) {
		t.Errorf("tag = %q", got)
	}
	if got := e.push(t, c, create("protected", protected))["refs/heads/protected"]; !strings.HasPrefix(got, "protected path: deploy/a") {
		t.Errorf("protected path = %q", got)
	}
	if got := e.push(t, c, create("fine", fine))["refs/heads/fine"]; got != "ok" {
		t.Errorf("allowed push = %q", got)
	}
}

func TestQueueRef_SSH(t *testing.T) {
	e := newSSHPushEnv(t, false)
	const name = plumbing.ReferenceName("refs/queue/1")
	if got := e.push(t, testutil.NewPushClient(t, e.repo), &packp.Command{Name: name, New: e.base})[name]; got != "refs/queue/ is reserved for merge queues" {
		t.Errorf("push = %q", got)
	}
}
