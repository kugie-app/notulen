// Package testutil provides helpers for tests that run against a real
// Postgres. Tests skip when Postgres is unreachable; CI sets TEST_DATABASE_URL.
// Each test creates its own business, so tests never share rows and need no
// cleanup.
package testutil

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kugie-app/notulen/apps/api/internal/db"
	"github.com/kugie-app/notulen/apps/api/internal/ledger"
	"github.com/kugie-app/notulen/apps/api/internal/tenancy"
)

// DSN returns the test database DSN.
func DSN() string {
	for _, k := range []string{"TEST_DATABASE_URL", "DATABASE_URL"} {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return "postgres://notulen:notulen@localhost:5441/notulen?sslmode=disable"
}

var (
	migrateOnce sync.Once
	migrateErr  error
)

// DB returns a pool on a migrated database, or skips the test.
func DB(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := db.Open(ctx, DSN())
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("postgres unreachable in CI: %v", err)
		}
		t.Skipf("skipping: Postgres not reachable: %v", err)
	}
	migrateOnce.Do(func() { migrateErr = db.Migrate(ctx, pool, db.MigrateUp) })
	if migrateErr != nil {
		pool.Close()
		t.Fatalf("migrate: %v", migrateErr)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Logger discards output.
func Logger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// Business creates a user, a PKP business with the default chart of accounts
// and an owner membership, and returns a context carrying that business.
func Business(t testing.TB, pool *pgxpool.Pool) (context.Context, tenancy.Business) {
	t.Helper()
	ctx := context.Background()
	userID := uuid.New()
	email := fmt.Sprintf("test-%s@example.test", userID)
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, name) VALUES ($1, $2, 'Test Owner')`, userID, email); err != nil {
		t.Fatalf("create user: %v", err)
	}
	var bizID uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO businesses (name, is_pkp, npwp, nitku, created_by) VALUES ('Test Usaha', true, '0012345678901234', '0012345678901234000000', $1) RETURNING id`, userID).Scan(&bizID); err != nil {
		t.Fatalf("create business: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO memberships (business_id, user_id, role) VALUES ($1, $2, 'owner')`, bizID, userID); err != nil {
		t.Fatalf("membership: %v", err)
	}
	if err := ledger.SeedChart(ctx, pool, bizID); err != nil {
		t.Fatalf("seed chart: %v", err)
	}
	b, err := tenancy.Load(ctx, pool, bizID, userID)
	if err != nil {
		t.Fatalf("load business: %v", err)
	}
	return tenancy.With(ctx, b), b
}

// Account returns the id of the account with code in the business.
func Account(t testing.TB, pool *pgxpool.Pool, businessID uuid.UUID, code string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT id FROM accounts WHERE business_id = $1 AND code = $2`, businessID, code).Scan(&id); err != nil {
		t.Fatalf("account %s: %v", code, err)
	}
	return id
}

// Balance returns debit minus credit on an account.
func Balance(t testing.TB, pool *pgxpool.Pool, businessID, accountID uuid.UUID) string {
	t.Helper()
	var s string
	if err := pool.QueryRow(context.Background(), `SELECT COALESCE(sum(debit - credit), 0)::numeric(20,2)::text FROM journal_lines WHERE business_id = $1 AND account_id = $2`, businessID, accountID).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}
