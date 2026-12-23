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

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/mkappworks-dev/cloudzilla-app/internal/db"
)

func freshDatabase(t *testing.T) string {
	t.Helper()
	admin := OpenTestDB(t)
	template, err := migratedTemplate()
	if err != nil {
		t.Fatalf("migrated template database: %v", err)
	}
	name := "cz_fresh_" + UniqueSuffix(t)
	if _, err := admin.Exec(`CREATE DATABASE ` + name + ` TEMPLATE ` + template); err != nil {
		t.Fatalf("clone %s: %v", template, err)
	}
	t.Cleanup(func() { Exec(t, admin, `DROP DATABASE `+name+` WITH (FORCE)`) })
	return withDatabase(os.Getenv("TEST_DATABASE_DSN"), name)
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

	var exists bool
	if err := admin.QueryRow(`SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return "", err
	}
	if exists {
		return name, nil
	}

	building := fmt.Sprintf("%s_%d", name, os.Getpid())
	if err := buildTemplate(admin, dsn, building); err != nil {
		return "", errors.Join(err, dropDatabase(admin, building))
	}
	if _, err := admin.Exec(`ALTER DATABASE ` + building + ` RENAME TO ` + name); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && (pgErr.Code == "42P04" || pgErr.Code == "23505") {
			err = nil
		}
		return name, errors.Join(err, dropDatabase(admin, building))
	}
	return name, nil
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
