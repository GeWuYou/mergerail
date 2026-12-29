package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func TestPasskeyStoreDuplicateCredentialAndMissingRenameMapping(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTest(t)

	u, err := st.CreateUser(ctx, domain.User{
		Username: "pkuser",
		Role:     "viewer",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	pk := domain.PasskeyCredential{
		UserID:       u.ID,
		Name:         "Laptop Key",
		CredentialID: "cred-unique-1",
		PublicKey:    []byte("pk-bytes"),
	}
	if _, err := st.CreatePasskey(ctx, pk); err != nil {
		t.Fatalf("first CreatePasskey: %v", err)
	}
	if _, err := st.CreatePasskey(ctx, pk); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("expected domain.ErrVersionConflict on duplicate credential_id, got %v", err)
	}

	if _, err := st.RenamePasskey(ctx, "01955f2e-0000-7000-8000-000000000999", u.ID, true, "New Name"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected domain.ErrNotFound on missing passkey rename, got %v", err)
	}
}

func TestMigration026PasskeyUserHandleBackfill(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "passkey-mig026.db")

	st, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open initial sqlite: %v", err)
	}
	u, err := st.CreateUser(ctx, domain.User{
		Username: "miguser",
		Role:     "admin",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	mig013At := time.Date(2026, 12, 20, 14, 47, 34, 0, time.UTC)
	if _, err := st.DB().ExecContext(ctx,
		`UPDATE schema_migrations SET applied_at = ? WHERE version = '013_uuidv7_identifiers.sql'`,
		mig013At.Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("update migration 013 timestamp: %v", err)
	}
	if _, err := st.CreatePasskey(ctx, domain.PasskeyCredential{
		UserID:       u.ID,
		Name:         "Pre-013 Key",
		CredentialID: "cred-pre-013",
		PublicKey:    []byte("pk-pre"),
		CreatedAt:    mig013At.Add(-24 * time.Hour),
	}); err != nil {
		t.Fatalf("CreatePasskey pre-013: %v", err)
	}
	if _, err := st.CreatePasskey(ctx, domain.PasskeyCredential{
		UserID:       u.ID,
		Name:         "Post-013 Key",
		CredentialID: "cred-post-013",
		PublicKey:    []byte("pk-post"),
		CreatedAt:    mig013At.Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("CreatePasskey post-013: %v", err)
	}

	// Simulate pre-026 schema and re-open to run embedded 026_passkey_user_handle.sql.
	if _, err := st.DB().ExecContext(ctx, `ALTER TABLE user_passkeys DROP COLUMN user_handle`); err != nil {
		t.Fatalf("drop user_handle column: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM schema_migrations WHERE version = '026_passkey_user_handle.sql'`); err != nil {
		t.Fatalf("delete 026 migration record: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close sqlite before re-migration: %v", err)
	}

	st2, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("re-open sqlite to run migration 026: %v", err)
	}
	defer func() { _ = st2.Close() }()

	pre, err := st2.GetPasskeyByCredentialID(ctx, "cred-pre-013")
	if err != nil || pre == nil {
		t.Fatalf("GetPasskeyByCredentialID pre-013: %+v err=%v", pre, err)
	}
	if pre.UserHandle != "" {
		t.Fatalf("expected pre-013 passkey user_handle to stay empty for self-heal, got %q", pre.UserHandle)
	}

	post, err := st2.GetPasskeyByCredentialID(ctx, "cred-post-013")
	if err != nil || post == nil {
		t.Fatalf("GetPasskeyByCredentialID post-013: %+v err=%v", post, err)
	}
	wantPost := "mr:uid:" + u.ID
	if post.UserHandle != wantPost {
		t.Fatalf("expected post-013 passkey user_handle=%q, got %q", wantPost, post.UserHandle)
	}
}
