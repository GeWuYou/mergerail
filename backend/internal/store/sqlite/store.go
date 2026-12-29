// Package sqlite implements MergeRail's persistent store backed by pure-Go SQLite in WAL mode.
package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
	_ "modernc.org/sqlite" // Register pure-Go SQLite driver for database/sql.
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

// Store implements store.Store backed by pure-Go SQLite in WAL mode with dual read/write pools.
type Store struct {
	writeDB               *sql.DB
	readDB                *sql.DB
	dbPath                string
	secretKeyMu           sync.Mutex
	notificationSecretKey string
}

var _ store.Store = (*Store)(nil)
var _ store.KnownRepoChangeTracker = (*Store)(nil)
var _ store.WALCheckpointer = (*Store)(nil)
var _ store.HistoryMaintainer = (*Store)(nil)
var _ store.MetricsReader = (*Store)(nil)
var _ store.StorageStatsProvider = (*Store)(nil)

const (
	sqliteReadPoolMaxOpen = 8
	sqliteReadPoolMaxIdle = 4
)

var (
	sqliteWritePragmas = []string{
		"journal_mode(WAL)",
		"busy_timeout(5000)",
		"foreign_keys(ON)",
		"synchronous(NORMAL)",
	}
	sqliteReadPragmas = []string{
		"busy_timeout(5000)",
		"query_only(ON)",
	}
)

func isInMemorySQLitePath(dbPath string) bool {
	lower := strings.ToLower(strings.TrimSpace(dbPath))
	return lower == ":memory:" || strings.Contains(lower, ":memory:") || strings.Contains(lower, "mode=memory")
}

func buildSQLiteDSN(dbPath string, pragmas []string) string {
	dsn := strings.TrimSpace(dbPath)
	lower := strings.ToLower(dsn)
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	var b strings.Builder
	b.WriteString(dsn)
	for _, pragma := range pragmas {
		param := "_pragma=" + pragma
		if strings.Contains(lower, strings.ToLower(param)) {
			continue
		}
		b.WriteString(sep)
		b.WriteString(param)
		sep = "&"
	}
	return b.String()
}

// Open initializes the SQLite database with serialized writeDB (MaxOpenConns=1) and concurrent
// read-only readDB (MaxOpenConns=8, query_only=ON), enables WAL & foreign keys, and runs migrations.
func Open(ctx context.Context, dbPath string) (*Store, error) {
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, fmt.Errorf("create sqlite directory %s: %w", dir, err)
			}
		}
	}
	writeDSN := buildSQLiteDSN(dbPath, sqliteWritePragmas)
	writeDB, err := sql.Open("sqlite", writeDSN)
	if err != nil {
		return nil, fmt.Errorf("open sqlite write pool: %w", err)
	}
	// Serializing write connections eliminates SQLITE_BUSY under concurrent webhook + reconciler goroutines.
	writeDB.SetMaxOpenConns(1)
	writeDB.SetMaxIdleConns(1)

	if err := writeDB.PingContext(ctx); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("ping sqlite write pool: %w", err)
	}
	s := &Store{writeDB: writeDB, readDB: writeDB, dbPath: dbPath}
	if s.isFileBacked() {
		_ = os.Chmod(dbPath, 0o600)
		_ = os.Chmod(dbPath+"-wal", 0o600)
		_ = os.Chmod(dbPath+"-shm", 0o600)
	}
	s.enableIncrementalAutoVacuumIfEmpty(ctx)
	if err := s.migrate(ctx); err != nil {
		_ = writeDB.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	if !isInMemorySQLitePath(dbPath) {
		readDSN := buildSQLiteDSN(dbPath, sqliteReadPragmas)
		readDB, err := sql.Open("sqlite", readDSN)
		if err != nil {
			_ = writeDB.Close()
			return nil, fmt.Errorf("open sqlite read pool: %w", err)
		}
		readDB.SetMaxOpenConns(sqliteReadPoolMaxOpen)
		readDB.SetMaxIdleConns(sqliteReadPoolMaxIdle)
		if err := readDB.PingContext(ctx); err != nil {
			_ = readDB.Close()
			_ = writeDB.Close()
			return nil, fmt.Errorf("ping sqlite read pool: %w", err)
		}
		s.readDB = readDB
	}
	return s, nil
}

// DB exposes the underlying write SQL handle for schema inspection tools (e.g. id-check).
func (s *Store) DB() *sql.DB { return s.writeDB }

// ReadDB exposes the read-only SQL pool for diagnostics and tests.
func (s *Store) ReadDB() *sql.DB { return s.readDB }

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.writeDB.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	applied, err := s.loadAppliedMigrations(ctx)
	if err != nil {
		return err
	}
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		if _, ok := applied[entry.Name()]; ok {
			continue
		}
		if err := s.applyMigrationVersion(ctx, entry.Name()); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) loadAppliedMigrations(ctx context.Context) (map[string]struct{}, error) {
	rows, err := s.writeDB.QueryContext(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	applied := make(map[string]struct{})
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, err
		}
		applied[version] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return applied, nil
}

func (s *Store) applyMigrationVersion(ctx context.Context, version string) error {
	if version == migration013Version {
		if err := s.applyMigration013(ctx, version); err != nil {
			return fmt.Errorf("apply migration %s: %w", version, err)
		}
		return nil
	}
	raw, err := migrationsFS.ReadFile("migrations/" + version)
	if err != nil {
		return err
	}
	tx, err := s.writeDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, string(raw)); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("apply migration %s: %w", version, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, version, formatTime(time.Now().UTC())); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Ping verifies database connectivity across both pools using the provided context.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.writeDB.PingContext(ctx); err != nil {
		return err
	}
	if s.readDB != nil && s.readDB != s.writeDB {
		return s.readDB.PingContext(ctx)
	}
	return nil
}

// Close releases both read and write SQLite database pools.
func (s *Store) Close() error {
	var readErr error
	if s.readDB != nil && s.readDB != s.writeDB {
		readErr = s.readDB.Close()
	}
	writeErr := s.writeDB.Close()
	return errors.Join(readErr, writeErr)
}

// CheckpointWAL runs a passive WAL checkpoint so long-lived instances keep the WAL file bounded.
func (s *Store) CheckpointWAL(ctx context.Context) error {
	_, err := s.writeDB.ExecContext(ctx, `PRAGMA wal_checkpoint(PASSIVE)`)
	return err
}

// Optimize refreshes SQLite query planner statistics without blocking readers.
func (s *Store) Optimize(ctx context.Context) error {
	_, err := s.writeDB.ExecContext(ctx, `PRAGMA optimize`)
	return err
}

// Backup creates a consistent WAL-safe SQLite snapshot at destPath using VACUUM INTO
// and verifies backup integrity via read-only PRAGMA quick_check before returning success.
func (s *Store) Backup(ctx context.Context, destPath string) error {
	clean := filepath.Clean(strings.TrimSpace(destPath))
	if clean == "" || clean == "." {
		return errors.New("backup destination path is required")
	}
	if err := os.MkdirAll(filepath.Dir(clean), 0o750); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}
	if err := os.Remove(clean); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("clear existing backup file: %w", err)
	}
	if _, err := s.writeDB.ExecContext(ctx, `VACUUM INTO ?`, clean); err != nil {
		return fmt.Errorf("sqlite vacuum backup: %w", err)
	}
	if err := os.Chmod(clean, 0o600); err != nil {
		_ = os.Remove(clean)
		return fmt.Errorf("chmod sqlite backup: %w", err)
	}
	if err := verifyBackupIntegrity(ctx, clean); err != nil {
		_ = os.Remove(clean)
		return err
	}
	return nil
}

func verifyBackupIntegrity(ctx context.Context, backupPath string) error {
	checkDB, err := sql.Open("sqlite", backupPath+"?mode=ro&_pragma=query_only(ON)&_pragma=busy_timeout(5000)")
	if err != nil {
		return fmt.Errorf("open backup for integrity check: %w", err)
	}
	defer func() { _ = checkDB.Close() }()
	checkDB.SetMaxOpenConns(1)

	rows, err := checkDB.QueryContext(ctx, `PRAGMA quick_check`)
	if err != nil {
		return fmt.Errorf("backup quick_check query: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var results []string
	for rows.Next() {
		var line string
		if scanErr := rows.Scan(&line); scanErr != nil {
			return fmt.Errorf("backup quick_check scan: %w", scanErr)
		}
		results = append(results, strings.TrimSpace(line))
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("backup quick_check rows: %w", err)
	}
	if len(results) == 0 {
		return errors.New("backup quick_check returned no rows")
	}
	for _, r := range results {
		if !strings.EqualFold(r, "ok") {
			return fmt.Errorf("backup quick_check failed: %s", strings.Join(results, "; "))
		}
	}
	return nil
}

// StorageStats reports the current SQLite main database and WAL file sizes in bytes.
func (s *Store) StorageStats(ctx context.Context) (store.StorageStats, error) {
	if s.isFileBacked() {
		var out store.StorageStats
		if fi, err := os.Stat(s.dbPath); err == nil {
			out.DBBytes = fi.Size()
		} else if !errors.Is(err, os.ErrNotExist) {
			return out, err
		}
		if fi, err := os.Stat(s.dbPath + "-wal"); err == nil {
			out.WALBytes = fi.Size()
		}
		return out, nil
	}
	pageCount, pageSize, _, err := s.readDBPageStats(ctx)
	if err != nil {
		return store.StorageStats{}, err
	}
	return store.StorageStats{DBBytes: pageCount * pageSize, WALBytes: 0}, nil
}

func marshalCIObservation(obs domain.CIObservation) string {
	if obs.Reason == "" {
		return ""
	}
	b, _ := json.Marshal(obs)
	return string(b)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func formatOptionalTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return formatTime(t)
}

func parseOptionalTime(s string) time.Time {
	if strings.TrimSpace(s) == "" {
		return time.Time{}
	}
	return parseTime(s)
}

func marshalInts(v []int) string {
	if len(v) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

const fixedRFC3339NanoUTC = "2006-01-02T15:04:05.000000000Z"

func formatTime(t time.Time) string {
	return t.UTC().Format(fixedRFC3339NanoUTC)
}

func parseTime(s string) time.Time {
	trimmed := strings.TrimSpace(s)
	t, err := time.Parse(time.RFC3339Nano, trimmed)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, trimmed)
	}
	return t
}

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
