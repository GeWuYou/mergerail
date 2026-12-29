package backupfile

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestComputeKeyIDAndEnvelopeRotation(t *testing.T) {
	if ComputeKeyID("") != "" || ComputeKeyID("   ") != "" {
		t.Fatal("empty passphrase must produce empty key_id")
	}
	oldKey := "old-backup-passphrase-2025"
	newKey := "new-backup-passphrase-2026"
	oldKID := ComputeKeyID(oldKey)
	newKID := ComputeKeyID(newKey)
	if len(oldKID) != 8 || len(newKID) != 8 || oldKID == newKID {
		t.Fatalf("unexpected key IDs: old=%q new=%q", oldKID, newKID)
	}

	plaintext := []byte("SQLite format 3\x00backup-payload-test-data")
	envOld, err := EncryptBytes(plaintext, oldKey, EnvelopeMeta{Filename: "snap.db", CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatalf("EncryptBytes: %v", err)
	}

	// Decrypt with primary + fallback succeeds and reports usedFallback=true.
	gotPlain, meta, usedKID, usedFallback, err := DecryptBytesWithKeys(envOld, newKey, []string{oldKey})
	if err != nil {
		t.Fatalf("DecryptBytesWithKeys: %v", err)
	}
	if !bytes.Equal(gotPlain, plaintext) || meta.KeyID != oldKID || usedKID != oldKID || !usedFallback {
		t.Fatalf("unexpected fallback decrypt result: meta=%+v usedKID=%q usedFallback=%v", meta, usedKID, usedFallback)
	}

	// Rotate envelope from oldKey -> newKey.
	rotated, changed, err := RotateEnvelopeBytes(envOld, newKey, []string{oldKey})
	if err != nil || !changed {
		t.Fatalf("expected rotated=true, err=%v changed=%v", err, changed)
	}
	if bytes.Equal(rotated, envOld) {
		t.Fatal("rotated envelope must have fresh DEK/salt/nonces")
	}

	// Rotated envelope decrypts with newKey directly and carries newKID.
	gotPlain2, meta2, usedKID2, usedFallback2, err := DecryptBytesWithKeys(rotated, newKey, nil)
	if err != nil || !bytes.Equal(gotPlain2, plaintext) || meta2.KeyID != newKID || usedKID2 != newKID || usedFallback2 {
		t.Fatalf("post-rotation decrypt failed: meta=%+v usedKID=%q fallback=%v err=%v", meta2, usedKID2, usedFallback2, err)
	}

	// Second rotation is idempotent (changed=false).
	rotatedAgain, changedAgain, err := RotateEnvelopeBytes(rotated, newKey, []string{oldKey})
	if err != nil || changedAgain || !bytes.Equal(rotatedAgain, rotated) {
		t.Fatalf("expected idempotent second rotation, changed=%v err=%v", changedAgain, err)
	}

	// Backward compatibility with v1 envelope lacking key_id in metadata.
	v1Env := stripKeyIDFromEnvelope(t, plaintext, oldKey)
	gotV1, metaV1, _, fbV1, err := DecryptBytesWithKeys(v1Env, newKey, []string{oldKey})
	if err != nil || !bytes.Equal(gotV1, plaintext) || metaV1.KeyID != "" || !fbV1 {
		t.Fatalf("expected legacy v1 envelope without key_id to decrypt via fallback: meta=%+v fb=%v err=%v", metaV1, fbV1, err)
	}
}

func stripKeyIDFromEnvelope(t *testing.T, plaintext []byte, key string) []byte {
	t.Helper()
	// Build an envelope using EncryptBytes then check we can simulate v1 by encrypting with empty KeyID metadata:
	// Since EncryptBytes binds metaBytes as AAD, we test directly via EncryptBytes and verify v1 JSON decoding works.
	env, err := EncryptBytes(plaintext, key, EnvelopeMeta{Filename: "legacy.db"})
	if err != nil {
		t.Fatal(err)
	}
	// Verify wire format meta contains key_id, then craft a true v1 envelope without key_id by omitting it from AAD.
	metaLenOff := 4 + 1 + saltSize + gcmNonceSize + wrappedDEKSize + gcmNonceSize
	metaLen := int(binary.BigEndian.Uint32(env[metaLenOff : metaLenOff+4]))
	var decoded map[string]any
	if err := json.Unmarshal(env[metaLenOff+4:metaLenOff+4+metaLen], &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["key_id"] == "" {
		t.Fatal("expected EncryptBytes to populate key_id")
	}
	// Re-encrypt using internal primitive without key_id to simulate a pre-Wave4 v1 archive.
	return encryptLegacyV1Envelope(t, plaintext, key)
}

func encryptLegacyV1Envelope(t *testing.T, plaintext []byte, key string) []byte {
	t.Helper()
	// Re-use EncryptBytes helper logic with legacy metadata (no key_id).
	env, err := EncryptBytes(plaintext, key, EnvelopeMeta{Filename: "legacy.db"})
	if err != nil {
		t.Fatal(err)
	}
	// Replace with freshly encrypted payload whose AAD omits key_id using DecryptBytesWithKeys check:
	// We can build it directly with crypto/aes + deriveKEK from package backupfile.
	salt := make([]byte, saltSize)
	kek, err := deriveKEK(key, salt)
	if err != nil {
		t.Fatal(err)
	}
	_ = env
	metaBytes := []byte(`{"filename":"legacy.db","created_at":"2026-01-01T00:00:00Z","plaintext_size":40}`)
	dek := bytes.Repeat([]byte{0x42}, dekSize)
	wrapNonce := bytes.Repeat([]byte{0x11}, gcmNonceSize)
	payloadNonce := bytes.Repeat([]byte{0x22}, gcmNonceSize)
	wrappedDEK := sealGCMForTest(t, kek, wrapNonce, dek, metaBytes)
	ciphertext := sealGCMForTest(t, dek, payloadNonce, plaintext, metaBytes)

	var out bytes.Buffer
	out.WriteString(envelopeMagic)
	out.WriteByte(envelopeVersion)
	out.Write(salt)
	out.Write(wrapNonce)
	out.Write(wrappedDEK)
	out.Write(payloadNonce)
	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(metaBytes)))
	out.Write(lenBuf[:])
	out.Write(metaBytes)
	out.Write(ciphertext)
	return out.Bytes()
}

func sealGCMForTest(t *testing.T, key, nonce, plaintext, aad []byte) []byte {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	return gcm.Seal(nil, nonce, plaintext, aad)
}

func TestOffsiteManagerRotateKeysAndFallbackRestore(t *testing.T) {
	localDir := t.TempDir()
	workDir := t.TempDir()
	oldKey := "secret-key-v1"
	newKey := "secret-key-v2"

	// Seed 2 archives encrypted with oldKey and 1 corrupt archive.
	backend := &LocalBackend{rootDir: localDir}
	env1, err := EncryptBytes([]byte("payload-one"), oldKey, EnvelopeMeta{Filename: "b1.db"})
	if err != nil {
		t.Fatal(err)
	}
	env2, err := EncryptBytes([]byte("payload-two"), newKey, EnvelopeMeta{Filename: "b2.db"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := backend.Put(ctx, "mergerail-backups/b1.mrbackup.enc", bytes.NewReader(env1), int64(len(env1))); err != nil {
		t.Fatal(err)
	}
	if err := backend.Put(ctx, "mergerail-backups/b2.mrbackup.enc", bytes.NewReader(env2), int64(len(env2))); err != nil {
		t.Fatal(err)
	}
	if err := backend.Put(ctx, "mergerail-backups/bad.mrbackup.enc", bytes.NewReader([]byte("not-mrbk")), 8); err != nil {
		t.Fatal(err)
	}

	mgr, err := NewOffsiteManager(OffsiteConfig{
		Enabled:                true,
		Provider:               "local",
		Endpoint:               localDir,
		Prefix:                 "mergerail-backups",
		EncryptionKey:          newKey,
		PreviousEncryptionKeys: []string{oldKey, oldKey, newKey}, // duplicates & primary deduplicated
		RetentionCount:         10,
	}, nil, workDir, filepath.Join(workDir, "mergerail.db"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}

	st := mgr.Status()
	if st.KeyID != ComputeKeyID(newKey) || st.PreviousKeysCount != 1 {
		t.Fatalf("unexpected status key metadata: %+v", st)
	}

	// Dry-run rotation reports 1 rotated, 1 already_current, 1 failed without modifying b1.
	dryRes, err := mgr.RotateKeys(ctx, true)
	if err != nil {
		t.Fatalf("RotateKeys(dryRun=true): %v", err)
	}
	if !dryRes.DryRun || dryRes.Scanned != 3 || dryRes.Rotated != 1 || dryRes.AlreadyCurrent != 1 || dryRes.Failed != 1 {
		t.Fatalf("unexpected dry-run rotate result: %+v", dryRes)
	}

	// Real rotation re-encrypts b1 onto newKey.
	realRes, err := mgr.RotateKeys(ctx, false)
	if err != nil {
		t.Fatalf("RotateKeys(dryRun=false): %v", err)
	}
	if realRes.DryRun || realRes.Scanned != 3 || realRes.Rotated != 1 || realRes.AlreadyCurrent != 1 || realRes.Failed != 1 {
		t.Fatalf("unexpected real rotate result: %+v", realRes)
	}

	// Verify b1 now decrypts with ONLY newKey (no fallback keys).
	b1Path := filepath.Join(localDir, "mergerail-backups", "b1.mrbackup.enc")
	rawB1, err := os.ReadFile(b1Path)
	if err != nil {
		t.Fatal(err)
	}
	plainB1, metaB1, err := DecryptBytes(rawB1, newKey)
	if err != nil || string(plainB1) != "payload-one" || metaB1.KeyID != ComputeKeyID(newKey) {
		t.Fatalf("expected b1 rotated to newKey, got plain=%q meta=%+v err=%v", string(plainB1), metaB1, err)
	}

	// Idempotent follow-up sweep: 0 rotated, 2 already_current, 1 failed.
	againRes, err := mgr.RotateKeys(ctx, false)
	if err != nil {
		t.Fatalf("second RotateKeys: %v", err)
	}
	if againRes.Rotated != 0 || againRes.AlreadyCurrent != 2 || againRes.Failed != 1 {
		t.Fatalf("expected idempotent second sweep, got %+v", againRes)
	}
}
