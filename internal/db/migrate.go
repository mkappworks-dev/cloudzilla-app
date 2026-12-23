package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

func Migrate(db *sql.DB) error {
	return runMigrations(db, migrationsFS)
}

func runMigrations(db *sql.DB, migFS fs.FS) (err error) {
	ctx := context.Background()
	// Advisory locks belong to a session, so the lock, the migrations and the unlock share one connection.
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("migrations connection: %w", err)
	}
	defer func() { _ = conn.Close() }()

	// Keyed on the schema, like schema_migrations itself, so test schemas migrate in parallel.
	const lockKey = `hashtextextended('cloudzilla.migrate:' || current_schema(), 0)`
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(`+lockKey+`)`); err != nil {
		return fmt.Errorf("take migrations lock: %w", err)
	}
	defer func() {
		if _, uerr := conn.ExecContext(ctx, `SELECT pg_advisory_unlock(`+lockKey+`)`); uerr != nil && err == nil {
			err = fmt.Errorf("release migrations lock: %w", uerr)
		}
	}()

	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ DEFAULT NOW()
	)`); err != nil {
		return fmt.Errorf("create migrations table: %w", err)
	}

	appliedSet, err := appliedVersions(ctx, conn)
	if err != nil {
		return err
	}

	files, err := migrationFiles(migFS)
	if err != nil {
		return err
	}

	for _, f := range files {
		version := strings.TrimSuffix(f, ".sql")
		if appliedSet[version] {
			continue
		}
		content, err := fs.ReadFile(migFS, "migrations/"+f)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", f, err)
		}
		if err := applyMigration(ctx, conn, version, string(content)); err != nil {
			return fmt.Errorf("migration %s: %w", f, err)
		}
		slog.Info("applied migration", "file", f)
	}
	return nil
}

func appliedVersions(ctx context.Context, conn *sql.Conn) (map[string]bool, error) {
	rows, err := conn.QueryContext(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("query applied migrations: %w", err)
	}
	defer rows.Close()
	applied := map[string]bool{}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("scan migration version: %w", err)
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate migrations: %w", err)
	}
	return applied, nil
}

// The migration and its record share one transaction, so a crash can't leave the schema ahead of schema_migrations. No
// migration may use statements Postgres refuses inside a transaction, such as CREATE INDEX CONCURRENTLY.
func applyMigration(ctx context.Context, conn *sql.Conn, version, content string) error {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, content); err != nil {
		return fmt.Errorf("apply: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version); err != nil {
		return fmt.Errorf("record: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func Pending(ctx context.Context, db *sql.DB) ([]string, error) {
	files, err := migrationFiles(migrationsFS)
	if err != nil {
		return nil, err
	}

	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, fmt.Errorf("look up migrations table: %w", err)
	}
	applied := map[string]bool{}
	if exists {
		rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations")
		if err != nil {
			return nil, fmt.Errorf("query applied migrations: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var version string
			if err := rows.Scan(&version); err != nil {
				return nil, fmt.Errorf("scan migration version: %w", err)
			}
			applied[version] = true
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("iterate migrations: %w", err)
		}
	}

	var pending []string
	for _, f := range files {
		if version := strings.TrimSuffix(f, ".sql"); !applied[version] {
			pending = append(pending, version)
		}
	}
	return pending, nil
}

func migrationFiles(migFS fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(migFS, "migrations")
	if err != nil {
		return nil, fmt.Errorf("read migrations dir: %w", err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	return files, nil
}

func MigrationsDigest() (string, error) {
	files, err := migrationFiles(migrationsFS)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, f := range files {
		content, err := fs.ReadFile(migrationsFS, "migrations/"+f)
		if err != nil {
			return "", fmt.Errorf("read migration %s: %w", f, err)
		}
		_, _ = fmt.Fprintf(h, "%s %d\n%s", f, len(content), content)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func MigrationKnown(version string) (bool, error) {
	files, err := migrationFiles(migrationsFS)
	if err != nil {
		return false, err
	}
	for _, f := range files {
		if strings.TrimSuffix(f, ".sql") == version {
			return true, nil
		}
	}
	return false, nil
}

// Compared in Go, like the file sort in migrationFiles; Postgres would apply the database's collation.
func NewestApplied(ctx context.Context, db *sql.DB) (string, error) {
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return "", fmt.Errorf("look up migrations table: %w", err)
	}
	if !exists {
		return "", nil
	}
	rows, err := db.QueryContext(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return "", fmt.Errorf("query applied migrations: %w", err)
	}
	defer rows.Close()
	var newest string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return "", fmt.Errorf("scan migration version: %w", err)
		}
		newest = max(newest, v)
	}
	return newest, rows.Err()
}
