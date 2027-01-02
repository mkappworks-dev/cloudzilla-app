package service

import (
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

func TestServerRefs_AReaderNeverSeesAHalfWrittenRef(t *testing.T) {
	root := t.TempDir()
	dir, err := RepoDir(root, "alice", "app.git")
	if err != nil {
		t.Fatal(err)
	}
	repo, err := gogit.PlainInit(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	code := &CodeService{cfg: config.GitConfig{ReposRoot: root}}
	view := FullView(&model.Repository{OwnerName: "alice", Name: "app"})
	commit := plumbing.NewHash("1111111111111111111111111111111111111111")

	for name, set := range map[plumbing.ReferenceName]func() error{
		PullHeadRef(1): func() error { return code.SetPullHeadRef(t.Context(), view, 1, commit) },
		QueueRef(1):    func() error { return code.SetQueueRef(t.Context(), view, 1, commit) },
	} {
		if err := set(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			for range 2000 {
				if err := set(); err != nil {
					done <- err
					return
				}
			}
			done <- nil
		}()
		failed := 0
		for writing := true; writing; {
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
				writing = false
			default:
				if ref, err := repo.Storer.Reference(name); err != nil || ref.Hash() != commit {
					failed++
				}
			}
		}
		if failed > 0 {
			t.Errorf("%s: %d reads failed during the writes", name, failed)
		}
	}
}
