package service

import (
	"testing"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestSetServerRef_ARefWithTheNameOfTheFolderGivesWay(t *testing.T) {
	for _, name := range []plumbing.ReferenceName{QueueRef(7), PullHeadRef(7)} {
		repo := testutil.InitBareRepo(t, t.TempDir())
		c := testutil.WriteCommit(t, repo.Storer, "c")
		for _, folder := range []plumbing.ReferenceName{"refs/queue", "refs/pull"} {
			if err := repo.Storer.SetReference(plumbing.NewHashReference(folder, c)); err != nil {
				t.Fatal(err)
			}
		}
		if err := setServerRef(repo, name, c); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if ref, err := repo.Reference(name, true); err != nil || ref.Hash() != c {
			t.Errorf("%s = %v, %v", name, ref, err)
		}
	}
}
