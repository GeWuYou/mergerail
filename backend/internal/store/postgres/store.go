// Package postgres implements an optional PostgreSQL HA persistence adapter for store.Store
// and store.LeaseStore using pgx/v5/stdlib with embedded forward-only SQL migrations.
package postgres

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
	_ "github.com/jackc/pgx/v5/stdlib" // Register pure-Go pgx PostgreSQL driver for database/sql.
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store implements store.Store and store.LeaseStore backed by PostgreSQL.
type Store struct {
	db                    *sql.DB
	secretKeyMu           sync.Mutex
	notificationSecretKey string
}

var (
	_ store.Store                  = (*Store)(nil)
	_ store.LeaseStore             = (*Store)(nil)
	_ store.KnownRepoChangeTracker = (*Store)(nil)
	_ store.MetricsReader          = (*Store)(nil)
	_ store.HistoryMaintainer      = (*Store)(nil)
)

// Open connects to PostgreSQL using pgx/v5/stdlib, verifies connectivity, and runs embedded migrations.
func Open(ctx context.Context, dsn string) (*Store, error) {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return nil, errors.New("postgres DSN is required")
	}
	db, err := sql.Open("pgx", trimmed)
	if err != nil {
		return nil, fmt.Errorf("open postgres pool: %w", err)
	}
	db.SetMaxOpenConns(16)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	st, err := OpenDB(ctx, db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return st, nil
}

// OpenDB wraps an existing *sql.DB handle (useful for custom connection pools or tests) and runs migrations.
func OpenDB(ctx context.Context, db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, errors.New("postgres db handle is nil")
	}
	if err := db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		return nil, fmt.Errorf("migrate postgres: %w", err)
	}
	return s, nil
}

// DB exposes the underlying *sql.DB handle.
func (s *Store) DB() *sql.DB { return s.db }

// MigrationFiles returns the sorted embedded PostgreSQL migration filenames for diagnostics and tests.
func MigrationFiles() ([]string, error) {
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

const pgMigrationAdvisoryLockKey int64 = 0x6d7261696c6d6967

func loadAppliedMigrationsConn(ctx context.Context, conn *sql.Conn) (map[string]struct{}, error) {
	rows, err := conn.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	applied := make(map[string]struct{})
	for rows.Next() {
		var v string
		if scanErr := rows.Scan(&v); scanErr != nil {
			return nil, scanErr
		}
		applied[v] = struct{}{}
	}
	return applied, rows.Err()
}

func (s *Store) migrate(ctx context.Context) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()

	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, pgMigrationAdvisoryLockKey); err != nil {
		return fmt.Errorf("acquire postgres migration advisory lock: %w", err)
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(unlockCtx, `SELECT pg_advisory_unlock($1)`, pgMigrationAdvisoryLockKey)
	}()

	if _, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	applied, err := loadAppliedMigrationsConn(ctx, conn)
	if err != nil {
		return err
	}

	names, err := MigrationFiles()
	if err != nil {
		return err
	}
	for _, name := range names {
		if _, ok := applied[name]; ok {
			continue
		}
		raw, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			return err
		}
		tx, err := conn.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(raw)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("apply postgres migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES ($1, $2)`, name, formatTime(time.Now().UTC())); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Ping verifies PostgreSQL connectivity.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// Close closes the PostgreSQL connection pool.
func (s *Store) Close() error { return s.db.Close() }

// Backup returns an actionable error on PostgreSQL because logical backups are handled via pg_dump/PITR.
func (s *Store) Backup(_ context.Context, _ string) error {
	return fmt.Errorf("%w: file-based SQLite VACUUM backup is not supported on postgres storage driver; use pg_dump or native PostgreSQL PITR", domain.ErrInvalidPolicy)
}

const fixedRFC3339NanoUTC = "2006-01-02T15:04:05.000000000Z"

func formatTime(t time.Time) string { return t.UTC().Format(fixedRFC3339NanoUTC) }

func normalizeCursorTime(s string) string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return ""
	}
	if t := parseTime(trimmed); !t.IsZero() {
		return formatTime(t)
	}
	return trimmed
}

func formatOptionalTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return formatTime(t)
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	if err != nil {
		t, _ = time.Parse(time.RFC3339, strings.TrimSpace(s))
	}
	return t
}

func parseOptionalTime(s string) time.Time {
	if strings.TrimSpace(s) == "" {
		return time.Time{}
	}
	return parseTime(s)
}

func parseOptionalTimePtr(s string) *time.Time {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	t := parseTime(s)
	return &t
}

func formatOptionalTimePtr(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return formatTime(*t)
}

func marshalJSONString(v any, fallback string) string {
	if v == nil {
		return fallback
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return fallback
	}
	return string(b)
}

func unmarshalStringSlice(raw string) []string {
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		return []string{}
	}
	return out
}

func unmarshalIntSlice(raw string) []int {
	var out []int
	_ = json.Unmarshal([]byte(raw), &out)
	if out == nil {
		return []int{}
	}
	return out
}

func unmarshalStringMap(raw string) map[string]string {
	if strings.TrimSpace(raw) == "" || strings.TrimSpace(raw) == "{}" {
		return nil
	}
	var out map[string]string
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func repoAllowed(repo string, allowedRepos []string) bool {
	if len(allowedRepos) == 0 {
		return true
	}
	return domain.MatchAnyRepoPattern(allowedRepos, repo)
}
