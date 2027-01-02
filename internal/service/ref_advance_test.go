package service

import (
	"errors"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/gitref"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestAdvance_AnEditWaitsForADeleteAndDoesNotBringTheBranchBack(t *testing.T) {
	r := newTipTestRepo(t)
	r.svc.refAccess = &RefAccessService{}
	v := FullView(&model.Repository{ID: 1, OwnerName: r.owner, Name: r.name})
	lock := r.svc.refAccess.moveLock(1)
	lock.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := r.svc.CommitFile(t.Context(), v, "feature", "g.txt", []byte("edit\n"), tipTestAuthor, "Edit")
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("the edit didn't wait: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	const ref = plumbing.ReferenceName("refs/heads/feature")
	if err := r.repo.Storer.RemoveReference(ref); err != nil {
		t.Fatal(err)
	}
	lock.Unlock()
	if err := <-done; !errors.Is(err, gitref.ErrMoved) {
		t.Errorf("the edit after the delete: %v, want ErrMoved", err)
	}
	if got, err := r.repo.Storer.Reference(ref); err == nil {
		t.Errorf("the deleted branch is back: %s", got)
	}
}
