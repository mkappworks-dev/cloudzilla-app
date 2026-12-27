package service_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestRefView_OtherSpellingsOfAHiddenName(t *testing.T) {
	p := newPrivateRefs(t)
	writer := p.role(p.repo, model.RoleWriter)
	v := p.view(testCtx, &writer.id)
	if err := p.git(p.repo).Storer.SetReference(plumbing.NewSymbolicReference(plumbing.HEAD, "refs/heads/main")); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{
		"secret", "SECRET", "Secret", "../heads/secret", "x/../secret", "./secret", "secret/", "secret/.", "//secret", `x\..\secret`,
		"refs/heads/secret", "heads/secret", "refs/pull/../heads/secret", "../../refs/heads/secret", p.hidden.String(), p.hidden.String()[:10],
	} {
		if c, _, err := p.svcs.Code.ResolveRef(testCtx, v, ref); err == nil {
			t.Errorf("ResolveRef(%q) = %s, want an error", ref, c.Hash)
		} else if !errors.Is(err, service.ErrRefNotFound) {
			t.Errorf("ResolveRef(%q): %v, want the error of a missing ref", ref, err)
		}
	}
}

func TestRefView_NamesAHiddenBranchTakes(t *testing.T) {
	p := newPrivateRefs(t)
	p.makePrivate("team/plan", p.list)
	p.setRef(p.repo, "refs/heads/team/plan", p.hidden)
	writer := p.role(p.repo, model.RoleWriter)
	v := p.view(testCtx, &writer.id)
	for _, name := range []string{"secret", "SECRET", "secret/more", "team", "team/plan", "team/plan/b"} {
		if err := p.svcs.Code.CreateBranch(testCtx, v, name, "main"); !errors.Is(err, service.ErrRefNameUnavailable) {
			t.Errorf("CreateBranch(%q) = %v, want ErrRefNameUnavailable", name, err)
		}
	}
	for _, name := range []string{"secret2", "team/other"} {
		if err := p.svcs.Code.CreateBranch(testCtx, v, name, "main"); err != nil {
			t.Errorf("CreateBranch(%q): %v", name, err)
		}
	}
}

func TestCreateBranchAt_RefusesAHiddenCommit(t *testing.T) {
	p := newPrivateRefs(t)
	writer := p.role(p.repo, model.RoleWriter)
	if err := p.svcs.Code.CreateBranchAt(testCtx, p.view(testCtx, &writer.id), "mine", p.hidden); err == nil {
		t.Error("a branch was made at a commit the writer can't see")
	}
	p.invite(writer)
	if err := p.svcs.Code.CreateBranchAt(testCtx, p.view(testCtx, &writer.id), "mine", p.hidden); err != nil {
		t.Errorf("as an invited writer: %v", err)
	}
}

func TestCreateBranch_AFailedRefWriteLeavesNoPrivateRow(t *testing.T) {
	p := newPrivateRefs(t)
	st, ok := p.git(p.repo).Storer.(*filesystem.Storage)
	if !ok {
		t.Fatal("the repository isn't on disk")
	}
	heads := filepath.Join(st.Filesystem().Root(), "refs", "heads")
	if err := os.Chmod(heads, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(heads, 0o700) })
	v := p.view(testCtx, &p.creator.id)
	if err := p.svcs.Code.CreateBranch(testCtx, v, "next", "secret"); err == nil {
		t.Fatal("the branch was made")
	}
	live, err := p.lists.LiveBranches(testCtx, p.repo.ID)
	if err != nil || len(live) != 1 {
		t.Errorf("private branches = %v, %v", live, err)
	}
	if err := os.Chmod(heads, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := p.svcs.Code.CreateBranch(testCtx, v, "next", "secret"); err != nil {
		t.Errorf("a second try: %v", err)
	}
}
