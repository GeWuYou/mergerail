package sqlite_test

import (
	"context"
	"errors"
	"testing"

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
