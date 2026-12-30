package db_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
	"github.com/mkappworks-dev/cloudzilla-app/internal/testutil"
)

const poolSize = 3

func connect(t *testing.T, dsn string) *sql.DB {
	t.Helper()
	database, err := db.Connect(config.DatabaseConfig{DSN: dsn, MaxOpenConns: poolSize, MaxIdleConns: 1})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func wantJITOnEveryConnection(t *testing.T, database *sql.DB, want string) {
	t.Helper()
	for i := range poolSize {
		conn, err := database.Conn(context.Background())
		if err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
		defer func() { _ = conn.Close() }()
		var got string
		if err := conn.QueryRowContext(context.Background(), `SHOW jit`).Scan(&got); err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
		if got != want {
			t.Errorf("connection %d: want jit %s, got %s", i, want, got)
		}
	}
}

func testDSN(t *testing.T) string {
	t.Helper()
	testutil.OpenTestDB(t)
	return os.Getenv("TEST_DATABASE_DSN")
}

func keyValueDSN(t *testing.T) string {
	t.Helper()
	c, err := pgx.ParseConfig(testDSN(t))
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_DSN: %v", err)
	}
	return fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		c.Host, c.Port, c.User, c.Password, c.Database)
}

func urlDSNWith(t *testing.T, key, value string) string {
	t.Helper()
	u, err := url.Parse(testDSN(t))
	if err != nil {
		t.Fatalf("parse TEST_DATABASE_DSN: %v", err)
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestConnect_URLDSN_TurnsJITOffOnEveryConnection(t *testing.T) {
	wantJITOnEveryConnection(t, connect(t, testDSN(t)), "off")
}

func TestConnect_KeyValueDSN_TurnsJITOffOnEveryConnection(t *testing.T) {
	wantJITOnEveryConnection(t, connect(t, keyValueDSN(t)), "off")
}

func TestConnect_JITInDSN_Wins(t *testing.T) {
	t.Run("parameter", func(t *testing.T) {
		wantJITOnEveryConnection(t, connect(t, urlDSNWith(t, "jit", "on")), "on")
	})
	t.Run("options", func(t *testing.T) {
		wantJITOnEveryConnection(t, connect(t, keyValueDSN(t)+" options='-c jit=on'"), "on")
	})
}

func TestConnect_StatementRefused_StillConnects(t *testing.T) {
	admin := testutil.OpenTestDB(t)
	schema := "test_" + testutil.UniqueSuffix(t)
	testutil.Exec(t, admin, `CREATE SCHEMA `+schema)
	t.Cleanup(func() { testutil.Exec(t, admin, `DROP SCHEMA `+schema+` CASCADE`) })
	// Hides the real pg_settings, so that the statement which turns JIT off fails.
	testutil.Exec(t, admin, `CREATE VIEW `+schema+`.pg_settings AS SELECT 1 AS other`)

	database := connect(t, urlDSNWith(t, "search_path", schema+",pg_catalog"))

	var one int
	if err := database.QueryRow(`SELECT 1`).Scan(&one); err != nil {
		t.Errorf("query after the refused statement: %v", err)
	}
}
