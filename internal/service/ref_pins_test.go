package service_test

import (
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/service"
)

func TestPinnedView_KeepsTheFirstCommitOfABranch(t *testing.T) {
	p := newPrivateRefs(t)
	code := p.svcs.Code
	writer := p.role(p.repo, model.RoleWriter)
	if err := code.CreateBranch(testCtx, service.FullView(p.repo), "topic", "main"); err != nil {
		t.Fatal(err)
	}
	if _, err := code.CommitFile(testCtx, service.FullView(p.repo), "topic", "t.txt", []byte("one\n"), syncAuthor, "One"); err != nil {
		t.Fatal(err)
	}
	base, _, err := code.ResolveRef(testCtx, service.FullView(p.repo), "main")
	if err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]service.RefView{"sees everything": service.FullView(p.repo), "has a hidden branch": p.view(testCtx, &writer.id)} {
		t.Run(name, func(t *testing.T) {
			pinned := v.Pinned()
			first, _, err := code.ResolveRef(testCtx, pinned, "topic")
			if err != nil {
				t.Fatal(err)
			}
			p.setRef(p.repo, "refs/heads/topic", base.Hash)
			t.Cleanup(func() { p.setRef(p.repo, "refs/heads/topic", first.Hash) })

			if got, _, err := code.ResolveRef(testCtx, pinned, "topic"); err != nil || got.Hash != first.Hash {
				t.Errorf("the pinned view reads %v, %v; want %s", got, err, first.Hash)
			}
			if got, _, err := code.ResolveRef(testCtx, pinned, first.Hash.String()); err != nil || got.Hash != first.Hash {
				t.Errorf("the pinned view reads its own commit as %v, %v", got, err)
			}
			if got, _, err := code.ResolveRef(testCtx, v, "topic"); err != nil || got.Hash == first.Hash {
				t.Errorf("the view it came from reads %v, %v; want the new commit", got, err)
			}
		})
	}
}
