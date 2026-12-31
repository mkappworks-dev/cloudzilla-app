package testutil

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

type QueryCounter struct{ n atomic.Int64 }

func (c *QueryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (c *QueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (c *QueryCounter) Count() int64 { return c.n.Load() }

func OpenCountingTestDB(t *testing.T) (*sql.DB, *QueryCounter) {
	t.Helper()
	cfg, err := pgx.ParseConfig(DSN(t))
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

// For instance-wide tables, such as the advisory feed, that other packages' tests must not see.
func OpenFreshCountingTestDB(t *testing.T) (*sql.DB, *QueryCounter) {
	t.Helper()
	cfg, err := pgx.ParseConfig(freshDatabase(t))
	if err != nil {
		t.Fatalf("parse test dsn: %v", err)
	}
	counter := &QueryCounter{}
	cfg.Tracer = counter
	fresh := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { fresh.Close() })
	if err := fresh.Ping(); err != nil {
		t.Fatalf("ping fresh test db: %v", err)
	}
	counter.n.Store(0)
	return fresh, counter
}
