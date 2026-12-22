package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // registers "pgx" driver
	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"golang.org/x/crypto/bcrypt"
)

// Skips the test if TEST_DATABASE_DSN is not set.
func OpenTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set; skipping integration test")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := db.Ping(); err != nil {
		t.Fatalf("ping test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// A new, migrated schema first on the search_path, for tests that need tables no other test writes to (such as an empty
// users table).
func OpenFreshTestDB(t *testing.T) *sql.DB {
	t.Helper()
	fresh := OpenEmptyTestDB(t)
	if err := db.Migrate(fresh); err != nil {
		t.Fatalf("migrate fresh test db: %v", err)
	}
	return fresh
}

// A new schema first on the search_path, not even migrated.
func OpenEmptyTestDB(t *testing.T) *sql.DB {
	t.Helper()
	admin := OpenTestDB(t)
	schema := "test_" + UniqueSuffix(t)
	Exec(t, admin, `CREATE SCHEMA `+schema)
	t.Cleanup(func() { Exec(t, admin, `DROP SCHEMA `+schema+` CASCADE`) })

	empty, err := sql.Open("pgx", withSearchPath(os.Getenv("TEST_DATABASE_DSN"), schema))
	if err != nil {
		t.Fatalf("open empty test db: %v", err)
	}
	t.Cleanup(func() { empty.Close() })
	return empty
}

func withSearchPath(dsn, schema string) string {
	if !strings.Contains(dsn, "://") {
		return dsn + " search_path=" + schema
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func Exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query, args...); err != nil {
		t.Errorf("exec %q: %v", query, err)
	}
}

// Deletes the users' repositories first, in their own statement: Postgres runs the NO ACTION checks on issue, pull and
// comment authors before the owner cascade would have removed those rows. Notifications go first for the same reason:
// actor_id is NO ACTION, and a repository-less row (a follow) is only removed by the recipient cascade.
func DeleteUsers(t *testing.T, db *sql.DB, ids ...int64) {
	t.Helper()
	Exec(t, db, `DELETE FROM notifications WHERE user_id = ANY($1) OR actor_id = ANY($1)`, ids)
	Exec(t, db, `DELETE FROM repositories WHERE owner_id = ANY($1)`, ids)
	Exec(t, db, `DELETE FROM users WHERE id = ANY($1)`, ids)
}

var seededUsers sync.Map // *testing.T -> *userSweep

type userSweep struct {
	mu  sync.Mutex
	ids []int64
}

// Runs after t's other cleanups: users often author rows in repositories seeded after them, which have to go first.
// Only the first user seeded in t registers a cleanup, and cleanups run last-in first-out.
func deleteLast(t *testing.T, db *sql.DB, id int64) {
	v, loaded := seededUsers.LoadOrStore(t, &userSweep{})
	sweep := v.(*userSweep)
	sweep.mu.Lock()
	sweep.ids = append(sweep.ids, id)
	sweep.mu.Unlock()
	if loaded {
		return
	}
	t.Cleanup(func() {
		seededUsers.Delete(t)
		sweep.mu.Lock()
		defer sweep.mu.Unlock()
		DeleteUsers(t, db, sweep.ids...)
	})
}

func SeedUser(t *testing.T, db *sql.DB, suffix string) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := db.QueryRowContext(ctx,
		`INSERT INTO users (username, email, password_hash, is_superadmin)
		 VALUES ($1, $2, 'x', false) RETURNING id`,
		"testuser_"+suffix,
		"testuser_"+suffix+"@test.invalid",
	).Scan(&id)
	if err != nil {
		t.Fatalf("SeedUser: %v", err)
	}
	deleteLast(t, db, id)
	return id
}

func SeedUserWithPassword(t *testing.T, db *sql.DB, suffix, password string) (id int64, email string) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("SeedUserWithPassword hash: %v", err)
	}
	email = "testpw_" + suffix + "@test.invalid"
	ctx := context.Background()
	err = db.QueryRowContext(ctx,
		`INSERT INTO users (username, email, password_hash, is_superadmin, is_invited)
		 VALUES ($1, $2, $3, false, true) RETURNING id`,
		"testpw_"+suffix, email, string(hash),
	).Scan(&id)
	if err != nil {
		t.Fatalf("SeedUserWithPassword: %v", err)
	}
	deleteLast(t, db, id)
	return id, email
}

// For tests of actions that need the password confirmed.
func SetPassword(t *testing.T, db *sql.DB, userID int64, password string) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("SetPassword hash: %v", err)
	}
	Exec(t, db, `UPDATE users SET password_hash = $2 WHERE id = $1`, userID, string(hash))
}

func SeedSuperadmin(t *testing.T, db *sql.DB, suffix string) int64 {
	t.Helper()
	ctx := context.Background()
	var id int64
	err := db.QueryRowContext(ctx,
		`INSERT INTO users (username, email, password_hash, is_superadmin)
		 VALUES ($1, $2, 'x', true) RETURNING id`,
		"testadmin_"+suffix,
		"testadmin_"+suffix+"@test.invalid",
	).Scan(&id)
	if err != nil {
		t.Fatalf("SeedSuperadmin: %v", err)
	}
	deleteLast(t, db, id)
	return id
}

// The inviter is a fresh superadmin.
func SeedInvitation(t *testing.T, db *sql.DB, email string, expiresAt time.Time) (id int64, token string) {
	t.Helper()
	inviterID := SeedSuperadmin(t, db, UniqueSuffix(t))
	token = "testinvite_" + UniqueSuffix(t)
	err := db.QueryRowContext(context.Background(),
		`INSERT INTO invitations (token, email, invited_by_id, expires_at)
		 VALUES ($1, $2, $3, $4) RETURNING id`,
		token, email, inviterID, expiresAt,
	).Scan(&id)
	if err != nil {
		t.Fatalf("SeedInvitation: %v", err)
	}
	t.Cleanup(func() {
		Exec(t, db, `DELETE FROM invitations WHERE id = $1`, id)
	})
	return id, token
}

// Like RepoService.Create, it gives the owner no permissions row: ownership is owner_id, and a row here would hide
// queries that skip ownedBy.
func SeedRepo(t *testing.T, db *sql.DB, ownerID int64, ownerName, suffix string) int64 {
	t.Helper()
	ctx := context.Background()
	var repoID int64
	err := db.QueryRowContext(ctx,
		`INSERT INTO repositories (owner_id, owner_name, name, description, private)
		 VALUES ($1, $2, $3, '', false) RETURNING id`,
		ownerID, ownerName, "testrepo_"+suffix,
	).Scan(&repoID)
	if err != nil {
		t.Fatalf("SeedRepo: %v", err)
	}
	t.Cleanup(func() {
		Exec(t, db, `DELETE FROM repositories WHERE id = $1`, repoID)
	})
	return repoID
}

// Deleting the owner leaves the organization behind: only org_members references users.
func DeleteOrgOnCleanup(t *testing.T, db *sql.DB, id int64) {
	t.Helper()
	t.Cleanup(func() { Exec(t, db, `DELETE FROM organizations WHERE id = $1`, id) })
}

// The counter keeps names unique across tests and -count iterations within one
// process; the PID separates the concurrent per-package test processes.
func UniqueSuffix(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("%d_%d", os.Getpid(), suffixCounter.Add(1))
}
