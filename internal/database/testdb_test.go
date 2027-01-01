package database

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

const (
	testDBName       = "showyourwork_test"
	maintenanceDB    = "showyourwork"
	testDSNFormat    = "postgres://showyourwork:showyourwork@127.0.0.1:5432/%s?sslmode=disable"
	migrationsSubdir = "../../migrations"
)

// testDB exposes the generated queries and the raw connection (for setting
// timestamps and other test-only fixtures).
type testDB struct {
	*Queries
	conn *pgx.Conn
}

// newTestDB connects to a dedicated test database, resets its schema, and
// applies every migration so each test starts from a clean, known state.
// Integration tests are skipped with -short.
func newTestDB(t *testing.T) *testDB {
	t.Helper()
	if testing.Short() {
		t.Skip("database: skipping integration test")
	}

	ctx := context.Background()
	if err := ensureTestDatabase(ctx); err != nil {
		t.Fatalf("prepare test database: %v", err)
	}

	conn, err := pgx.Connect(ctx, fmt.Sprintf(testDSNFormat, testDBName))
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })

	if _, err := conn.Exec(ctx, "DROP SCHEMA public CASCADE; CREATE SCHEMA public"); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	applyMigrations(t, ctx, conn)

	return &testDB{Queries: New(conn), conn: conn}
}

// ensureTestDatabase creates the test database if it does not exist yet by
// connecting to the regular database first (CREATE DATABASE cannot run inside
// the database being created).
func ensureTestDatabase(ctx context.Context) error {
	admin, err := pgx.Connect(ctx, fmt.Sprintf(testDSNFormat, maintenanceDB))
	if err != nil {
		return fmt.Errorf("connect maintenance database: %w", err)
	}
	defer admin.Close(ctx)

	var exists bool
	if err := admin.QueryRow(ctx,
		"SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", testDBName,
	).Scan(&exists); err != nil {
		return fmt.Errorf("check test database: %w", err)
	}
	if exists {
		return nil
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+testDBName); err != nil {
		return fmt.Errorf("create test database: %w", err)
	}
	return nil
}

// applyMigrations runs the Up section of every goose migration in order.
func applyMigrations(t *testing.T, ctx context.Context, conn *pgx.Conn) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(migrationsSubdir, "*.sql"))
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if len(paths) == 0 {
		t.Fatal("no migration files found")
	}
	sort.Strings(paths)

	for _, path := range paths {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read migration %s: %v", path, err)
		}
		up, _, _ := strings.Cut(string(content), "-- +goose Down")
		if _, err := conn.Exec(ctx, up); err != nil {
			t.Fatalf("apply migration %s: %v", filepath.Base(path), err)
		}
	}
}
