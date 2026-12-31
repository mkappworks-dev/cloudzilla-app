package testutil

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
)

const (
	testDatabasePrefix = "cz_test_"
	// Long enough for a process to connect to the database it has just created.
	sweepAfter = time.Minute

	templateLock = 0x637a7470
	sweepLock    = 0x637a7377
)

// Carries the creation time, which Postgres does not record.
func testDatabaseName() string {
	return fmt.Sprintf("%s%d_%d_%d", testDatabasePrefix, time.Now().Unix(), os.Getpid(), suffixCounter.Add(1))
}

func freshDatabase(t *testing.T) string {
	t.Helper()
	admin := OpenTestDB(t)
	template, err := migratedTemplate()
	if err != nil {
		t.Fatalf("migrated template database: %v", err)
	}
	name := testDatabaseName()
	if err := cloneDatabase(admin, name, template); err != nil {
		t.Fatalf("clone %s: %v", template, err)
	}
	t.Cleanup(func() { Exec(t, admin, `DROP DATABASE `+name+` WITH (FORCE)`) })
	return withDatabase(DSN(t), name)
}

// Packages are tested at the same time, so each process gets its own clone. Go has no hook for the end of a process, so
// the next run drops it.
var packageDatabase = sync.OnceValues(func() (string, error) {
	dsn := os.Getenv("TEST_DATABASE_DSN")
	template, err := migratedTemplate()
	if err != nil {
		return "", fmt.Errorf("migrated template database: %w", err)
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		return "", err
	}
	defer admin.Close()
	if err := sweepTestDatabases(admin); err != nil {
		return "", fmt.Errorf("drop old test databases: %w", err)
	}
	name := testDatabaseName()
	if err := cloneDatabase(admin, name, template); err != nil {
		return "", fmt.Errorf("clone %s: %w", template, err)
	}
	own := withDatabase(dsn, name)
	return own, holdOpen(own)
})

// The setting is made here because a clone does not get those of its template.
func cloneDatabase(admin *sql.DB, name, template string) error {
	for _, statement := range []string{
		`CREATE DATABASE ` + name + ` TEMPLATE ` + template,
		`ALTER DATABASE ` + name + ` SET synchronous_commit = off`,
	} {
		if _, err := admin.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}

var held *sql.DB

// Keeps one connection for the life of the process, so another process's sweep sees the database is in use.
func holdOpen(dsn string) error {
	var err error
	if held, err = sql.Open("pgx", dsn); err != nil {
		return err
	}
	return held.Ping()
}

func sweepTestDatabases(admin *sql.DB) error {
	return withLock(admin, `pg_try_advisory_lock`, sweepLock, func() error {
		rows, err := admin.Query(`SELECT datname FROM pg_database d
			WHERE starts_with(datname, $1) AND NOT EXISTS (SELECT 1 FROM pg_stat_activity a WHERE a.datname = d.datname)`, testDatabasePrefix)
		if err != nil {
			return err
		}
		defer rows.Close()
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return err
			}
			var created int64
			if _, err := fmt.Sscanf(name, testDatabasePrefix+"%d_", &created); err == nil && time.Since(time.Unix(created, 0)) > sweepAfter {
				names = append(names, name)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, name := range names {
			// No FORCE: a process may have connected since the query, and its database must stay.
			_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + name)
		}
		return nil
	})
}

// With pg_try_advisory_lock, fn is skipped while another process holds the lock.
func withLock(admin *sql.DB, lock string, key int64, fn func() error) error {
	ctx := context.Background()
	conn, err := admin.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	var got any
	if err := conn.QueryRowContext(ctx, `SELECT `+lock+`($1)`, key).Scan(&got); err != nil {
		return err
	}
	if got == false {
		return nil
	}
	err = fn()
	_, unlockErr := conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, key)
	return errors.Join(err, unlockErr)
}

var migratedTemplate = sync.OnceValues(func() (string, error) {
	digest, err := db.MigrationsDigest()
	if err != nil {
		return "", err
	}
	name := "cz_template_" + digest[:16]
	dsn := os.Getenv("TEST_DATABASE_DSN")
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		return "", err
	}
	defer admin.Close()

	return name, withLock(admin, `pg_advisory_lock`, templateLock, func() error {
		var exists bool
		if err := admin.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil || exists {
			return err
		}
		building := testDatabaseName()
		if err := buildTemplate(admin, dsn, building); err != nil {
			return errors.Join(err, dropDatabase(admin, building))
		}
		_, err := admin.Exec(`ALTER DATABASE ` + building + ` RENAME TO ` + name)
		return err
	})
})

func buildTemplate(admin *sql.DB, dsn, name string) error {
	if _, err := admin.Exec(`CREATE DATABASE ` + name); err != nil {
		return err
	}
	d, err := sql.Open("pgx", withDatabase(dsn, name))
	if err != nil {
		return err
	}
	return errors.Join(db.Migrate(d), d.Close())
}

func dropDatabase(admin *sql.DB, name string) error {
	_, err := admin.ExecContext(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`)
	return err
}

func withDatabase(dsn, name string) string {
	if !strings.Contains(dsn, "://") {
		return dsn + " dbname=" + name
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return dsn
	}
	u.Path = "/" + name
	return u.String()
}
