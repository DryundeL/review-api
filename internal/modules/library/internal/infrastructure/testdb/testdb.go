// Package testdb gives library integration tests an isolated, migrated schema.
// Only test files import it.
package testdb

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"review-api/migrations"
)

// Pool creates a schema migrated up to version (0 means latest) and drops it on cleanup.
func Pool(t *testing.T, version int64) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is required for PostgreSQL integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := "test_library_" + strings.ReplaceAll(uuid.New().String()[:8], "-", "")
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	Migrate(t, pool, version)
	return pool
}

// Migrate moves the schema up to version (0 means latest).
func Migrate(t *testing.T, pool *pgxpool.Pool, version int64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	var err error
	if version == 0 {
		err = goose.UpContext(ctx, db, ".")
	} else {
		err = goose.UpToContext(ctx, db, ".", version)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// Exec runs a statement and fails the test on error.
func Exec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

// User inserts a user with a unique telegram id.
func User(t *testing.T, pool *pgxpool.Pool, telegramID int64) uuid.UUID {
	t.Helper()
	id := uuid.New()
	Exec(t, pool, `INSERT INTO users (id, telegram_id, first_name) VALUES ($1, $2, 'User')`, id, telegramID)
	return id
}

// Movie inserts a work into the movies table.
func Movie(t *testing.T, pool *pgxpool.Pool, title string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	Exec(t, pool, `INSERT INTO movies (id, title, info) VALUES ($1, $2, '{"releaseStatus":"completed"}')`, id, title)
	return id
}
