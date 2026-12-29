package backupfile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DecryptBytesWithKeys attempts decryption with primaryKey first, falling back to fallbackKeys
// in order. It works seamlessly with both current envelopes carrying KeyID and legacy v1 envelopes
// without KeyID.
func DecryptBytesWithKeys(envelope []byte, primaryKey string, fallbackKeys []string) (plaintext []byte, meta EnvelopeMeta, usedKeyID string, usedFallback bool, err error) {
	if strings.TrimSpace(primaryKey) == "" && len(fallbackKeys) == 0 {
		return nil, EnvelopeMeta{}, "", false, errors.New("encryption key is required")
	}
	var firstErr error
	if strings.TrimSpace(primaryKey) != "" {
		plain, m, decErr := DecryptBytes(envelope, primaryKey)
		if decErr == nil {
			return plain, m, ComputeKeyID(primaryKey), false, nil
		}
		firstErr = decErr
	}
	seen := map[string]struct{}{}
	if primaryKey != "" {
		seen[primaryKey] = struct{}{}
	}
	for _, candidate := range fallbackKeys {
		if strings.TrimSpace(candidate) == "" {
			continue
		}
		if _, dup := seen[candidate]; dup {
			continue
		}
		seen[candidate] = struct{}{}
		plain, m, decErr := DecryptBytes(envelope, candidate)
		if decErr == nil {
			return plain, m, ComputeKeyID(candidate), true, nil
		}
		if firstErr == nil {
			firstErr = decErr
		}
	}
	if firstErr == nil {
		firstErr = errors.New("encryption key is required")
	}
	return nil, EnvelopeMeta{}, "", false, firstErr
}

// DecryptFileWithKeys reads an encrypted backup envelope from srcPath, decrypts and verifies it
// using primaryKey or any fallbackKey, and writes dstPath atomically with 0600 permissions.
func DecryptFileWithKeys(srcPath, dstPath, primaryKey string, fallbackKeys []string) (EnvelopeMeta, bool, error) {
	raw, err := os.ReadFile(filepath.Clean(srcPath)) //nolint:gosec // G304: managed offsite backup path
	if err != nil {
		return EnvelopeMeta{}, false, fmt.Errorf("read encrypted backup: %w", err)
	}
	plain, meta, _, usedFallback, err := DecryptBytesWithKeys(raw, primaryKey, fallbackKeys)
	if err != nil {
		return EnvelopeMeta{}, false, err
	}
	if err := writeFileAtomic(dstPath, plain, 0o600); err != nil {
		return EnvelopeMeta{}, false, err
	}
	return meta, usedFallback, nil
}

// RotateEnvelopeBytes idempotently re-encrypts an MRBK envelope from a fallback key onto primaryKey
// with a fresh DEK, salt, and GCM nonces. If envelope already decrypts with primaryKey, it returns
// (envelope, false, nil) without modification.
func RotateEnvelopeBytes(envelope []byte, primaryKey string, fallbackKeys []string) ([]byte, bool, error) {
	if strings.TrimSpace(primaryKey) == "" {
		return nil, false, errors.New("primary encryption key is required")
	}
	plain, meta, _, usedFallback, err := DecryptBytesWithKeys(envelope, primaryKey, fallbackKeys)
	if err != nil {
		return nil, false, err
	}
	if !usedFallback {
		return envelope, false, nil
	}
	reencrypted, err := EncryptBytes(plain, primaryKey, EnvelopeMeta{
		Filename:  meta.Filename,
		CreatedAt: meta.CreatedAt,
	})
	if err != nil {
		return nil, false, fmt.Errorf("re-encrypt backup envelope with primary key: %w", err)
	}
	return reencrypted, true, nil
}

func countDistinctFallbackKeys(primaryKey string, fallbackKeys []string) int {
	seen := map[string]struct{}{}
	if primaryKey != "" {
		seen[primaryKey] = struct{}{}
	}
	count := 0
	for _, k := range fallbackKeys {
		if strings.TrimSpace(k) == "" {
			continue
		}
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		count++
	}
	return count
}
