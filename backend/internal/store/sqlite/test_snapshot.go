package sqlite

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// TestTB captures the minimal testing.TB subset used by test database helpers
// without importing the testing package into production binaries.
type TestTB interface {
	Helper()
	TempDir() string
	Cleanup(func())
	Fatalf(format string, args ...any)
}

var (
	testSnapshotOnce  sync.Once
	testSnapshotBytes []byte
	testSnapshotErr   error
)

func loadTestSnapshot() ([]byte, error) {
	testSnapshotOnce.Do(func() {
		testSnapshotBytes, testSnapshotErr = buildTestSnapshot()
	})
	return testSnapshotBytes, testSnapshotErr
}

func buildTestSnapshot() ([]byte, error) {
	dir, err := os.MkdirTemp("", "mergerail-sqlite-snapshot-*")
	if err != nil {
		return nil, fmt.Errorf("create sqlite snapshot temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	const templateName = "template.db"
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(dir, templateName))
	if err != nil {
		return nil, fmt.Errorf("migrate sqlite snapshot: %w", err)
	}
	if _, err := st.writeDB.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("checkpoint sqlite snapshot: %w", err)
	}
	if err := st.Close(); err != nil {
		return nil, fmt.Errorf("close sqlite snapshot: %w", err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open sqlite snapshot root: %w", err)
	}
	defer func() { _ = root.Close() }()

	data, err := root.ReadFile(templateName)
	if err != nil {
		return nil, fmt.Errorf("read sqlite snapshot: %w", err)
	}
	return data, nil
}

// OpenTest creates an isolated, pre-migrated WAL SQLite store inside tb.TempDir()
// and registers automatic cleanup. Migration tests should continue calling Open directly.
func OpenTest(tb TestTB) *Store {
	tb.Helper()
	return OpenTestPath(tb, filepath.Join(tb.TempDir(), "test.db"))
}

// OpenTestPath materializes the pre-migrated SQLite snapshot at dbPath, opens it,
// and registers automatic cleanup on tb.
func OpenTestPath(tb TestTB, dbPath string) *Store {
	tb.Helper()
	data, err := loadTestSnapshot()
	if err != nil {
		tb.Fatalf("prepare sqlite test snapshot: %v", err)
	}
	cleanPath := filepath.Clean(dbPath)
	dir := filepath.Dir(cleanPath)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		tb.Fatalf("create sqlite test dir: %v", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		tb.Fatalf("open sqlite test root: %v", err)
	}
	writeErr := root.WriteFile(filepath.Base(cleanPath), data, 0o600)
	_ = root.Close()
	if writeErr != nil {
		tb.Fatalf("write sqlite test snapshot: %v", writeErr)
	}
	st, err := Open(context.Background(), cleanPath)
	if err != nil {
		tb.Fatalf("open sqlite test store: %v", err)
	}
	tb.Cleanup(func() { _ = st.Close() })
	return st
}
