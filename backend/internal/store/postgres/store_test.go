package postgres

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

func TestPostgresMigrationsAndValidationUnit(t *testing.T) {
	files, err := MigrationFiles()
	if err != nil {
		t.Fatalf("MigrationFiles: %v", err)
	}
	if len(files) < 3 || files[0] != "001_init.sql" || files[1] != "002_passkey_user_handle.sql" || files[2] != "003_indexes_and_constraints.sql" {
		t.Fatalf("expected embedded 001_init.sql, 002_passkey_user_handle.sql and 003_indexes_and_constraints.sql migrations, got %v", files)
	}
	raw3, err := migrationsFS.ReadFile("migrations/003_indexes_and_constraints.sql")
	if err != nil {
		t.Fatalf("read 003_indexes_and_constraints.sql: %v", err)
	}
	for _, idx := range []string{
		"idx_pg_queue_items_state_updated_at",
		"idx_pg_queue_items_batch_id",
		"idx_pg_queue_items_open_repo_pr",
		"idx_pg_webhook_deliveries_created_repo_outcome",
		"idx_pg_ci_run_telemetry_repo_observed",
		"idx_pg_auth_sessions_family_user_expires",
		"idx_pg_api_tokens_user_id",
		"idx_pg_notification_deliveries_channel_created",
	} {
		if !strings.Contains(string(raw3), idx) {
			t.Fatalf("missing expected index %q in 003_indexes_and_constraints.sql", idx)
		}
	}
	raw, err := migrationsFS.ReadFile("migrations/001_init.sql")
	if err != nil {
		t.Fatalf("read 001_init.sql: %v", err)
	}
	sqlText := string(raw)
	for _, table := range []string{
		"CREATE TABLE IF NOT EXISTS instance_leases",
		"CREATE TABLE IF NOT EXISTS global_policy",
		"CREATE TABLE IF NOT EXISTS queue_items",
		"CREATE TABLE IF NOT EXISTS queue_batches",
		"CREATE TABLE IF NOT EXISTS security_audit_logs",
		"CREATE TABLE IF NOT EXISTS notification_channels",
		"CREATE TABLE IF NOT EXISTS roles",
		"CREATE TABLE IF NOT EXISTS role_permissions",
	} {
		if !strings.Contains(sqlText, table) {
			t.Fatalf("missing expected table DDL %q in 001_init.sql", table)
		}
	}

	if _, err := Open(context.Background(), "   "); err == nil {
		t.Fatal("expected error for empty postgres DSN")
	}
	if _, err := OpenDB(context.Background(), nil); err == nil {
		t.Fatal("expected error for nil *sql.DB")
	}

	// Compile-time and runtime interface assertions.
	var s *Store
	var _ store.Store = s
	var _ store.LeaseStore = s
	var _ store.KnownRepoChangeTracker = s
	var _ store.MetricsReader = s
	var _ store.HistoryMaintainer = s
}

func TestPostgresIntegrationSuite(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("MERGERAIL_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("MERGERAIL_TEST_POSTGRES_DSN not set; skipping live PostgreSQL integration test")
	}

	ctx := context.Background()
	st, err := Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Open postgres: %v", err)
	}
	defer func() { _ = st.Close() }()

	if err := st.Ping(ctx); err != nil {
		t.Fatalf("Ping postgres: %v", err)
	}

	// Test lease acquisition, contention, and DB-server NOW() fencing handover.
	t0 := time.Now().UTC()
	leaseKey := "test-lease-" + t0.Format("20060102150405.000000")
	l1, ok, err := st.AcquireOrRenewLease(ctx, leaseKey, "node-1", 150*time.Millisecond, time.Time{})
	if err != nil || !ok || l1.FencingToken != 1 {
		t.Fatalf("acquire node-1 failed: lease=%+v ok=%v err=%v", l1, ok, err)
	}
	_, ok2, err := st.AcquireOrRenewLease(ctx, leaseKey, "node-2", 150*time.Millisecond, time.Time{})
	if err != nil || ok2 {
		t.Fatalf("node-2 should not steal active lease: ok=%v err=%v", ok2, err)
	}
	time.Sleep(220 * time.Millisecond)
	l2, ok3, err := st.AcquireOrRenewLease(ctx, leaseKey, "node-2", 10*time.Second, time.Time{})
	if err != nil || !ok3 || l2.FencingToken != 2 {
		t.Fatalf("node-2 failover failed: lease=%+v ok=%v err=%v", l2, ok3, err)
	}
	validStale, err := st.CheckLeaseFencing(ctx, leaseKey, "node-1", l1.FencingToken, time.Time{})
	if err != nil || validStale {
		t.Fatalf("stale node-1 fencing check should be false: valid=%v err=%v", validStale, err)
	}
	validLeader, err := st.CheckLeaseFencing(ctx, leaseKey, "node-2", l2.FencingToken, time.Time{})
	if err != nil || !validLeader {
		t.Fatalf("active node-2 fencing check should be true: valid=%v err=%v", validLeader, err)
	}
	if err := st.ReleaseLease(ctx, leaseKey, "node-2"); err != nil {
		t.Fatalf("ReleaseLease: %v", err)
	}

	// Test policy round-trip + RBAC seed.
	roles, err := st.ListRoles(ctx)
	if err != nil || len(roles) < 3 {
		t.Fatalf("expected seeded built-in roles, got %d err=%v", len(roles), err)
	}
	gp := domain.DefaultGlobalPolicy()
	if err := st.SeedGlobalPolicy(ctx, gp); err != nil {
		t.Fatalf("SeedGlobalPolicy: %v", err)
	}
	gotGP, err := st.GetGlobalPolicy(ctx)
	if err != nil || gotGP.Version < 1 {
		t.Fatalf("GetGlobalPolicy: %+v err=%v", gotGP, err)
	}
}
