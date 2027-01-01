package service_test

import (
	"errors"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func (p *privateRefs) file(branch, path string) plumbing.Hash {
	p.t.Helper()
	upd, err := p.svcs.Code.CommitFile(testCtx, service.FullView(p.repo), branch, path, []byte(path+"\n"), service.GitAuthor{Name: "T", Email: "t@example.test"}, "Add "+path)
	if err != nil {
		p.t.Fatal(err)
	}
	return upd.New
}

func (p *privateRefs) pick(viewer int64, sha plumbing.Hash, target, name string) (service.RefUpdate, error) {
	p.t.Helper()
	v := p.view(testCtx, &viewer)
	c, err := p.svcs.Code.PickOf(testCtx, v, sha.String(), target)
	if err != nil {
		return service.RefUpdate{}, err
	}
	return p.svcs.Code.ApplyChange(testCtx, v, c, name, service.GitAuthor{Name: "T", Email: "t@example.test"})
}

func (p *privateRefs) listOf(branch string) int64 {
	p.t.Helper()
	live, err := p.lists.LiveBranches(testCtx, p.repo.ID)
	if err != nil {
		p.t.Fatal(err)
	}
	return live[branch]
}

func TestPick_OfAPrivateCommitIsPrivateOnItsList(t *testing.T) {
	p := newPrivateRefs(t)
	secret := p.file("secret", "plan.txt")
	public := p.file("main", "public.txt")
	p.setRef(p.repo, "refs/heads/release", p.base)
	stranger := p.role(p.repo, model.RoleWriter)

	if _, err := p.pick(stranger.id, secret, "main", "stolen"); !errors.Is(err, plumbing.ErrObjectNotFound) {
		t.Errorf("somebody who can't see the commit: err = %v", err)
	}
	for name, who := range map[string]ciUser{"by-member": p.invite(p.role(p.repo, model.RoleWriter)), "by-admin": p.role(p.repo, model.RoleAdmin), "by-owner": p.owner} {
		upd, err := p.pick(who.id, secret, "main", name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := p.listOf(name); got != p.list.ID {
			t.Errorf("%s: list = %d, want %d", name, got, p.list.ID)
		}
		p.wantCommit(name, p.view(testCtx, &stranger.id), upd.New, false)

		v := service.FullView(p.repo)
		merge := func(yes bool) error {
			_, err := p.svcs.Code.ThreeWayMergePullRequest(testCtx, v.Merging(who.id, service.PublishAnswer(yes)), "release", name, upd.New, service.GitAuthor{Name: "T", Email: "t@example.test"}, "")
			return err
		}
		if err := merge(false); !errors.Is(err, service.ErrPublishUnconfirmed) {
			t.Errorf("%s: merged without consent: %v", name, err)
		}
	}

	if _, err := p.pick(stranger.id, public, "release", "plain"); err != nil {
		t.Fatal(err)
	}
	if got := p.listOf("plain"); got != 0 {
		t.Errorf("a pick of a visible commit is on list %d", got)
	}
}

func TestPick_RefusesTwoLists(t *testing.T) {
	p := newPrivateRefs(t)
	secret := p.file("secret", "plan.txt")
	other := p.newList(p.owner)
	p.makePrivate("other", other)
	p.setRef(p.repo, "refs/heads/other", p.base)
	p.file("other", "other.txt")
	if _, err := p.pick(p.owner.id, secret, "other", "both"); !errors.Is(err, service.ErrOtherInviteList) {
		t.Errorf("err = %v, want %v", err, service.ErrOtherInviteList)
	}
	if got := p.listOf("both"); got != 0 {
		t.Errorf("a refused pick left a row on list %d", got)
	}
}

func TestRevert_OnAPrivateBranchJoinsItsList(t *testing.T) {
	p := newPrivateRefs(t)
	secret := p.file("secret", "plan.txt")
	v := p.view(testCtx, &p.owner.id)
	c, err := p.svcs.Code.RevertOfCommit(testCtx, v, secret.String(), "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.svcs.Code.ApplyChange(testCtx, v, c, "undo", service.GitAuthor{Name: "T", Email: "t@example.test"}); err != nil {
		t.Fatal(err)
	}
	if got := p.listOf("undo"); got != p.list.ID {
		t.Errorf("list = %d, want %d", got, p.list.ID)
	}
}

func TestPick_RefusesACommitThatNobodyElseSees(t *testing.T) {
	p := newPrivateRefs(t)
	kept := p.file("secret", "kept.txt")
	orphan := p.file("secret", "plan.txt")
	p.setRef(p.repo, "refs/heads/secret", kept)
	for _, target := range []string{"main", "secret"} {
		if _, err := p.pick(p.owner.id, orphan, target, "copy-to-"+target); !errors.Is(err, service.ErrPickUnseen) {
			t.Errorf("onto %s: err = %v, want %v", target, err, service.ErrPickUnseen)
		}
	}
}
