package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestCommitStatsStore_UpsertAndListForUser(t *testing.T) {
	db := testutil.OpenTestDB(t)

	ctx := context.Background()

	suffix := testutil.UniqueSuffix(t)

	var userID int64
	err := db.QueryRowContext(ctx,
		`INSERT INTO users (username, email, password_hash, is_superadmin)
		 VALUES ($1, $2, 'x', false) RETURNING id`,
		"commitstats_"+suffix, "commitstats_"+suffix+"@test.invalid",
	).Scan(&userID)
	if err != nil {
		t.Fatalf("insert user: %v", err)
	}

	var repoID int64
	err = db.QueryRowContext(ctx,
		`INSERT INTO repositories (owner_id, owner_name, name, description, private, default_branch)
		 VALUES ($1, $2, $3, '', false, 'main') RETURNING id`,
		userID, "commitstats_"+suffix, "repo_"+suffix,
	).Scan(&repoID)
	if err != nil {
		t.Fatalf("insert repo: %v", err)
	}

	// commit_day_counts and repositories cascade from users, so one DELETE tears it all down.
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM users WHERE id = $1`, userID)
	})

	today := time.Now().UTC().Truncate(24 * time.Hour)
	yesterday := today.AddDate(0, 0, -1)

	s := store.NewCommitStatsStore(db)

	if err := s.UpsertCount(ctx, repoID, userID, today, 3); err != nil {
		t.Fatalf("upsert today=3: %v", err)
	}
	if err := s.UpsertCount(ctx, repoID, userID, yesterday, 5); err != nil {
		t.Fatalf("upsert yesterday=5: %v", err)
	}
	// Must replace, not add to, the existing row.
	if err := s.UpsertCount(ctx, repoID, userID, today, 4); err != nil {
		t.Fatalf("upsert today=4 (replace): %v", err)
	}

	rows, err := s.ListForUserSince(ctx, userID, yesterday)
	if err != nil {
		t.Fatalf("list for user: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("want 2 rows, got %d (%+v)", len(rows), rows)
	}

	var todayCount, yesterdayCount int
	for _, r := range rows {
		switch r.Day.UTC().Truncate(24 * time.Hour) {
		case today:
			todayCount = r.CommitCount
		case yesterday:
			yesterdayCount = r.CommitCount
		}
	}
	if todayCount != 4 {
		t.Errorf("today commit_count: want 4 (replace), got %d", todayCount)
	}
	if yesterdayCount != 5 {
		t.Errorf("yesterday commit_count: want 5, got %d", yesterdayCount)
	}
}

// Successive pushes on a single day must accumulate, not overwrite one another.
func TestCommitStatsStore_AddCount_Additive(t *testing.T) {
	db := testutil.OpenTestDB(t)

	ctx := context.Background()
	suffix := "addct_" + testutil.UniqueSuffix(t)

	var userID int64
	if err := db.QueryRowContext(ctx,
		`INSERT INTO users (username, email, password_hash, is_superadmin)
		 VALUES ($1, $2, 'x', false) RETURNING id`,
		suffix, suffix+"@test.invalid",
	).Scan(&userID); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	var repoID int64
	if err := db.QueryRowContext(ctx,
		`INSERT INTO repositories (owner_id, owner_name, name, description, private, default_branch)
		 VALUES ($1, $2, $3, '', false, 'main') RETURNING id`,
		userID, suffix, "repo_"+suffix,
	).Scan(&repoID); err != nil {
		t.Fatalf("insert repo: %v", err)
	}
	t.Cleanup(func() {
		testutil.Exec(t, db, `DELETE FROM users WHERE id = $1`, userID)
	})

	s := store.NewCommitStatsStore(db)
	today := time.Now().UTC().Truncate(24 * time.Hour)

	if err := s.AddCount(ctx, repoID, userID, today, 3); err != nil {
		t.Fatalf("add 3: %v", err)
	}
	if err := s.AddCount(ctx, repoID, userID, today, 4); err != nil {
		t.Fatalf("add 4: %v", err)
	}
	rows, err := s.ListForUserSince(ctx, userID, today)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("want 1 row, got %d (%+v)", len(rows), rows)
	}
	if rows[0].CommitCount != 7 {
		t.Errorf("AddCount must accumulate; want 7 (3+4), got %d", rows[0].CommitCount)
	}

	has, err := s.HasRowsForRepoSince(ctx, repoID, today)
	if err != nil {
		t.Fatalf("has rows: %v", err)
	}
	if !has {
		t.Errorf("HasRowsForRepoSince must return true after AddCount")
	}

	if _, err := db.ExecContext(ctx,
		`UPDATE repositories SET deleted_at = NOW() WHERE id = $1`, repoID,
	); err != nil {
		t.Fatalf("soft-delete repo: %v", err)
	}
	rows, err = s.ListForUserSince(ctx, userID, today)
	if err != nil {
		t.Fatalf("list after soft-delete: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("ListForUserSince must skip soft-deleted repos; want 0 rows, got %d (%+v)", len(rows), rows)
	}
}
