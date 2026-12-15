package store_test

import (
	"context"
	"testing"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestDependencyStore_ReplaceWritesTheScanWithTheRows(t *testing.T) {
	db := testutil.OpenTestDB(t)
	ctx := context.Background()
	suffix := testutil.UniqueSuffix(t)
	repoID := testutil.SeedRepo(t, db, testutil.SeedUser(t, db, suffix), "testuser_"+suffix, suffix)
	s := store.NewDependencyStore(db)

	if scan, err := s.GetScan(ctx, repoID); err != nil || scan != nil {
		t.Fatalf("no scan yet: %+v, %v", scan, err)
	}
	if err := s.Replace(ctx, repoID, &model.DependencyScan{CommitSHA: "abc123", Branch: "main"}, nil); err != nil {
		t.Fatalf("replace with no rows: %v", err)
	}
	scan, err := s.GetScan(ctx, repoID)
	if err != nil || scan == nil || scan.CommitSHA != "abc123" || scan.Branch != "main" {
		t.Fatalf("a repository with no dependencies still gets a scan: %+v, %v", scan, err)
	}

	deps := []model.RepoDependency{{PackageMgr: "npm", Package: "left-pad", Version: "1.3.0"}}
	if err := s.Replace(ctx, repoID, &model.DependencyScan{CommitSHA: "def456", Branch: "trunk"}, deps); err != nil {
		t.Fatalf("replace: %v", err)
	}
	scan, _ = s.GetScan(ctx, repoID)
	got, _ := s.ListByRepo(ctx, repoID)
	if scan.CommitSHA != "def456" || scan.Branch != "trunk" || len(got) != 1 || got[0].Package != "left-pad" {
		t.Errorf("after replace: scan %+v rows %+v", scan, got)
	}

	if err := s.Replace(ctx, repoID, nil, nil); err != nil {
		t.Fatalf("replace without scan: %v", err)
	}
	if scan, _ := s.GetScan(ctx, repoID); scan != nil {
		t.Errorf("a nil scan clears the row, got %+v", scan)
	}
}
