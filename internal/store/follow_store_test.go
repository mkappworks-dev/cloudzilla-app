package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

func TestFollowStore_RefusesSelfFollow(t *testing.T) {
	db := testutil.OpenTestDB(t)
	id := testutil.SeedUser(t, db, testutil.UniqueSuffix(t))

	_, err := store.NewFollowStore(db).Follow(context.Background(), id, id)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "user_follows_not_self" {
		t.Fatalf("Follow(self) = %v, want the user_follows_not_self violation", err)
	}
}

func TestFollowStore_FollowReportsInsert(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	a := testutil.SeedUser(t, db, "a"+suffix)
	b := testutil.SeedUser(t, db, "b"+suffix)
	s := store.NewFollowStore(db)
	ctx := context.Background()

	if inserted, err := s.Follow(ctx, a, b); err != nil || !inserted {
		t.Fatalf("first Follow = %v, %v; want true", inserted, err)
	}
	if inserted, err := s.Follow(ctx, a, b); err != nil || inserted {
		t.Fatalf("second Follow = %v, %v; want false", inserted, err)
	}
}

func TestFollowStore_DeletingEitherUserRemovesTheRows(t *testing.T) {
	db := testutil.OpenTestDB(t)
	suffix := testutil.UniqueSuffix(t)
	a := testutil.SeedUser(t, db, "a"+suffix)
	b := testutil.SeedUser(t, db, "b"+suffix)
	c := testutil.SeedUser(t, db, "c"+suffix)
	s := store.NewFollowStore(db)
	ctx := context.Background()
	for _, p := range [][2]int64{{a, b}, {b, a}, {c, b}} {
		if _, err := s.Follow(ctx, p[0], p[1]); err != nil {
			t.Fatalf("Follow %v: %v", p, err)
		}
	}

	testutil.Exec(t, db, `DELETE FROM users WHERE id = $1`, a)
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM user_follows WHERE follower_id = $1 OR followee_id = $1`, a).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d follow rows of the deleted follower and followee remain", n)
	}
	testutil.Exec(t, db, `DELETE FROM users WHERE id = $1`, b)
	if err := db.QueryRow(`SELECT COUNT(*) FROM user_follows WHERE follower_id = $1`, c).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("the follow of the deleted followee remains")
	}
}
