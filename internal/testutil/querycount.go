package testutil

import (
	"context"
	"database/sql"
	"os"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
)

// QueryCounter counts the statements sent through a database from OpenCountingTestDB.
type QueryCounter struct{ n atomic.Int64 }

func (c *QueryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (c *QueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Count returns the statements sent so far.
func (c *QueryCounter) Count() int64 { return c.n.Load() }

// OpenCountingTestDB is OpenTestDB with every statement counted, for tests that pin a code path's query count.
func OpenCountingTestDB(t *testing.T) (*sql.DB, *QueryCounter) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN not set; skipping integration test")
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test dsn: %v", err)
	}
	counter := &QueryCounter{}
	cfg.Tracer = counter
	db := stdlib.OpenDB(*cfg)
	if err := db.Ping(); err != nil {
		t.Fatalf("ping test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db, counter
}

// OpenFreshCountingTestDB is OpenFreshTestDB with every statement counted, for instance-wide tables such as the
// advisory feed that other packages' tests must not see.
func OpenFreshCountingTestDB(t *testing.T) (*sql.DB, *QueryCounter) {
	t.Helper()
	admin := OpenTestDB(t)
	schema := "test_" + UniqueSuffix(t)
	Exec(t, admin, `CREATE SCHEMA `+schema)
	t.Cleanup(func() { Exec(t, admin, `DROP SCHEMA `+schema+` CASCADE`) })
	cfg, err := pgx.ParseConfig(withSearchPath(os.Getenv("TEST_DATABASE_DSN"), schema))
	if err != nil {
		t.Fatalf("parse test dsn: %v", err)
	}
	counter := &QueryCounter{}
	cfg.Tracer = counter
	fresh := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { fresh.Close() })
	if err := db.Migrate(fresh); err != nil {
		t.Fatalf("migrate fresh test db: %v", err)
	}
	return fresh, counter
}
