package service

import (
	"context"
	"path/filepath"
	"testing"

	gogit "github.com/go-git/go-git/v5"

	czconfig "github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestParseAndStore_RecordsTheResolvedSHA(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	ownerID := testutil.SeedUser(t, db, suffix)
	owner := "testuser_" + suffix
	repoID := testutil.SeedRepo(t, db, ownerID, owner, suffix)
	repo := &model.Repository{ID: repoID, OwnerName: owner, Name: "testrepo_" + suffix, DefaultBranch: "main"}

	root := t.TempDir()
	code := NewCodeService(czconfig.GitConfig{ReposRoot: root})
	gitRepo, err := gogit.PlainInit(filepath.Join(root, owner, repo.Name+".git"), true)
	if err != nil {
		t.Fatalf("init: %v", err)
	}
	svc := NewDependencyService(store.NewDependencyStore(db), code)

	if err := svc.ParseAndStore(ctx, repo); err != nil {
		t.Fatalf("parse empty repo: %v", err)
	}
	if scan, err := svc.Scan(ctx, repoID); err != nil || scan != nil {
		t.Fatalf("an empty repository records no scan: %+v, %v", scan, err)
	}

	commit := func(content string) string {
		t.Helper()
		if _, err := code.CommitFile(ctx, FullViewOf(owner, repo.Name), "main", "go.mod", []byte(content), tipTestAuthor, "go.mod"); err != nil {
			t.Fatalf("commit: %v", err)
		}
		return branchTip(t, gitRepo, "main").String()
	}

	first := commit("module x\n\nrequire github.com/a/b v1.0.0\n")
	if err := svc.ParseAndStore(ctx, repo); err != nil {
		t.Fatalf("parse: %v", err)
	}
	scan, err := svc.Scan(ctx, repoID)
	if err != nil || scan == nil || scan.CommitSHA != first || scan.Branch != "main" || scan.ScannedAt.IsZero() {
		t.Fatalf("scan after first parse = %+v, %v; want sha %s on main", scan, err, first)
	}

	second := commit("module x\n\nrequire github.com/a/b v1.1.0\n")
	if err := svc.ParseAndStore(ctx, repo); err != nil {
		t.Fatalf("re-parse: %v", err)
	}
	scan, _ = svc.Scan(ctx, repoID)
	deps, _ := svc.ListByRepo(ctx, repoID)
	if scan == nil || scan.CommitSHA != second {
		t.Errorf("scan after push = %+v, want sha %s", scan, second)
	}
	if len(deps) != 1 || deps[0].Version != "v1.1.0" {
		t.Errorf("rows after push = %+v, want b at v1.1.0", deps)
	}
}
