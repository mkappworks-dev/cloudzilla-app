package service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestIndexRepo_ACutRunKeepsWhatItDidNotReach(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	owner := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, testutil.SeedUser(t, db, suffix), owner, suffix)
	repo, err := store.NewRepoStore(db).GetByID(ctx, repoID)
	if err != nil {
		t.Fatal(err)
	}
	code := newTestRepoWithFiles(t, repo.OwnerName, repo.Name, map[string]string{"a.txt": "a", "b.txt": "b", "c.txt": "c", "bad.txt": "caf\xe9"})
	git, err := code.openRepo(ctx, repo.OwnerName, repo.Name)
	if err != nil {
		t.Fatal(err)
	}
	head, err := git.Head()
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, db, `UPDATE repositories SET default_branch = $2 WHERE id = $1`, repoID, head.Name().Short())
	s := NewIndexService(store.NewCodeSearchStore(db), code)
	files := func() (n int) {
		if err := db.QueryRow(`SELECT COUNT(*) FROM code_search_index WHERE repo_id = $1`, repoID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if err := s.IndexRepo(ctx, repo); err != nil || files() != 3 {
		t.Fatalf("a whole run: %v, %d files; want 3 beside the one PostgreSQL can't store", err, files())
	}

	for n := range 1500 {
		testutil.Exec(t, db, `INSERT INTO code_search_index (repo_id, ref, file_path, content) VALUES ($1, $2, $3, 'x')`, repoID, head.Name().Short(), fmt.Sprintf("gone/%d.txt", n))
	}
	s.maxFiles = 1
	if err := s.IndexRepo(ctx, repo); err != nil || files() != 3 {
		t.Errorf("a run cut by its limit: %v, %d files left, want 3", err, files())
	}
	ended, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	if err := s.IndexRepo(ended, repo); err == nil || files() != 3 {
		t.Errorf("a run out of time: %v, %d files left, want 3", err, files())
	}
}
