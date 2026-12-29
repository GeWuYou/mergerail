package backupfile

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// OffsiteRotateResult summarizes an offsite MRBK encryption key rotation sweep.
type OffsiteRotateResult struct {
	DryRun         bool      `json:"dry_run"`
	KeyID          string    `json:"key_id"`
	Scanned        int       `json:"scanned"`
	Rotated        int       `json:"rotated"`
	AlreadyCurrent int       `json:"already_current"`
	Failed         int       `json:"failed"`
	FailedKeys     []string  `json:"failed_keys,omitempty"`
	CompletedAt    time.Time `json:"completed_at"`
}

// RotateKeys scans all encrypted offsite backup archives under the configured prefix,
// decrypting any envelopes encrypted under PreviousEncryptionKeys and re-encrypting them
// with fresh DEKs/nonces under the current primary EncryptionKey.
// When dryRun is true, archives are verified and counted without uploading replacements.
func (m *OffsiteManager) RotateKeys(ctx context.Context, dryRun bool) (OffsiteRotateResult, error) {
	if !m.Enabled() {
		return OffsiteRotateResult{}, fmt.Errorf("%w: offsite backups are not configured", domain.ErrInvalidPolicy)
	}
	if strings.TrimSpace(m.cfg.EncryptionKey) == "" {
		return OffsiteRotateResult{}, fmt.Errorf("%w: primary offsite backup encryption key is not configured", domain.ErrInvalidPolicy)
	}

	prefix := normalizeOffsitePrefix(m.cfg.Prefix)
	objs, err := m.backend.List(ctx, prefix)
	if err != nil {
		return OffsiteRotateResult{}, err
	}

	res := OffsiteRotateResult{
		DryRun:      dryRun,
		KeyID:       ComputeKeyID(m.cfg.EncryptionKey),
		CompletedAt: m.now().UTC(),
	}
	for _, obj := range objs {
		res.Scanned++
		raw, getErr := m.readOffsiteObject(ctx, obj.Key)
		if getErr != nil {
			res.Failed++
			res.FailedKeys = append(res.FailedKeys, obj.Key)
			m.logger.Warn("offsite key rotation failed to download archive", "key", obj.Key, "error", getErr)
			continue
		}
		rotated, changed, rotErr := RotateEnvelopeBytes(raw, m.cfg.EncryptionKey, m.cfg.PreviousEncryptionKeys)
		if rotErr != nil {
			res.Failed++
			res.FailedKeys = append(res.FailedKeys, obj.Key)
			m.logger.Warn("offsite key rotation failed to decrypt/re-encrypt archive", "key", obj.Key, "error", rotErr)
			continue
		}
		if !changed {
			res.AlreadyCurrent++
			continue
		}
		if !dryRun {
			if putErr := m.backend.Put(ctx, obj.Key, bytes.NewReader(rotated), int64(len(rotated))); putErr != nil {
				res.Failed++
				res.FailedKeys = append(res.FailedKeys, obj.Key)
				m.logger.Warn("offsite key rotation failed to upload re-encrypted archive", "key", obj.Key, "error", putErr)
				continue
			}
		}
		res.Rotated++
	}
	res.CompletedAt = m.now().UTC()
	return res, nil
}

func (m *OffsiteManager) readOffsiteObject(ctx context.Context, key string) ([]byte, error) {
	rc, err := m.backend.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	return io.ReadAll(rc)
}
