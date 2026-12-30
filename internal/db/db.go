package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"log/slog"
	"sync"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
)

func Connect(cfg config.DatabaseConfig) (*sql.DB, error) {
	connector, err := stdlib.GetDefaultDriver().(driver.DriverContext).OpenConnector(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	database := sql.OpenDB(&noJITConnector{Connector: connector})

	database.SetMaxOpenConns(cfg.MaxOpenConns)
	database.SetMaxIdleConns(cfg.MaxIdleConns)

	if err := database.Ping(); err != nil {
		return nil, fmt.Errorf("ping db: %w", err)
	}

	return database, nil
}

// A jit setting in the DSN has the source 'client' and wins, as someone chose it for Cloudzilla.
const turnOffJIT = `SELECT set_config('jit', 'off', false) FROM pg_settings WHERE name = 'jit' AND source <> 'client'`

type noJITConnector struct {
	driver.Connector
	warnOnce sync.Once
}

// DECISION(no-jit): JIT stays off, because Postgres takes seconds to compile the feed queries, which run in
// milliseconds. It's a statement, as PgBouncer refuses jit as a startup parameter. Remove only if those pages stay fast
// with JIT on.
func (c *noJITConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	pgxConn := conn.(*stdlib.Conn).Conn()
	if _, err := pgxConn.Exec(ctx, turnOffJIT); err != nil {
		if pgxConn.IsClosed() {
			return nil, err
		}
		c.warnOnce.Do(func() {
			slog.Warn("could not turn off JIT for database connections, so some pages may be slow", "error", err)
		})
	}
	return conn, nil
}
