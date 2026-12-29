package backupfile

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// BackupCreator captures a consistent point-in-time SQLite backup at destPath.
type BackupCreator interface {
	Backup(ctx context.Context, destPath string) error
}

// OffsitePushResult reports one completed encrypted offsite backup upload and retention prune.
type OffsitePushResult struct {
	Key          string    `json:"key"`
	SizeBytes    int64     `json:"size_bytes"`
	PlainBytes   int64     `json:"plain_bytes"`
	PrunedCount  int       `json:"pruned_count"`
	UploadedAt   time.Time `json:"uploaded_at"`
	Provider     string    `json:"provider"`
	Encrypted    bool      `json:"encrypted"`
	SHA256Digest string    `json:"sha256_digest"`
}

// OffsiteRestoreResult reports one verified encrypted offsite backup download/restore.
type OffsiteRestoreResult struct {
	Key              string    `json:"key"`
	VerifiedOnly     bool      `json:"verified_only"`
	QuickCheck       string    `json:"quick_check"`
	PlainBytes       int64     `json:"plain_bytes"`
	RestoredTo       string    `json:"restored_to,omitempty"`
	SafetyBackupPath string    `json:"safety_backup_path,omitempty"`
	CompletedAt      time.Time `json:"completed_at"`
}

// OffsiteManager coordinates encrypted offsite backups, retention pruning, verified restores,
// and optional scheduled cron execution.
type OffsiteManager struct {
	cfg      OffsiteConfig
	backend  OffsiteBackend
	creator  BackupCreator
	workDir  string
	targetDB string
	logger   *slog.Logger
	now      func() time.Time

	mu              sync.Mutex
	lastRunAt       time.Time
	lastSuccessAt   time.Time
	lastError       string
	lastUploadedKey string
	lastCronSlot    int64

	wg sync.WaitGroup
}

// NewOffsiteManager builds an OffsiteManager from cfg. When cfg.Enabled is false, returns a disabled manager.
func NewOffsiteManager(cfg OffsiteConfig, creator BackupCreator, workDir, targetDB string, logger *slog.Logger) (*OffsiteManager, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.RetentionCount <= 0 {
		cfg.RetentionCount = 14
	}
	mgr := &OffsiteManager{
		cfg:      cfg,
		creator:  creator,
		workDir:  workDir,
		targetDB: targetDB,
		logger:   logger,
		now:      func() time.Time { return time.Now().UTC() },
	}
	if !cfg.Enabled {
		return mgr, nil
	}
	backend, err := NewOffsiteBackend(cfg)
	if err != nil {
		return nil, err
	}
	mgr.backend = backend
	return mgr, nil
}

// WithBackend overrides the storage backend (primarily for tests).
func (m *OffsiteManager) WithBackend(b OffsiteBackend) *OffsiteManager {
	m.backend = b
	m.cfg.Enabled = b != nil
	return m
}

// Enabled reports whether offsite backups are active.
func (m *OffsiteManager) Enabled() bool {
	return m != nil && m.cfg.Enabled && m.backend != nil
}

// Status returns a redacted operational status snapshot.
func (m *OffsiteManager) Status() domain.OffsiteBackupStatus {
	if m == nil {
		return domain.OffsiteBackupStatus{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	st := domain.OffsiteBackupStatus{
		Enabled:           m.Enabled(),
		Provider:          m.cfg.Provider,
		Bucket:            m.cfg.Bucket,
		Prefix:            normalizeOffsitePrefix(m.cfg.Prefix),
		Schedule:          m.cfg.Schedule,
		RetentionCount:    m.cfg.RetentionCount,
		Encrypted:         strings.TrimSpace(m.cfg.EncryptionKey) != "",
		KeyID:             ComputeKeyID(m.cfg.EncryptionKey),
		PreviousKeysCount: countDistinctFallbackKeys(m.cfg.EncryptionKey, m.cfg.PreviousEncryptionKeys),
		LastError:         m.lastError,
		LastUploadedKey:   m.lastUploadedKey,
	}
	if !m.lastRunAt.IsZero() {
		t := m.lastRunAt
		st.LastRunAt = &t
	}
	if !m.lastSuccessAt.IsZero() {
		t := m.lastSuccessAt
		st.LastSuccessAt = &t
	}
	return st
}

// Start launches the optional scheduled cron backup loop until ctx is cancelled.
func (m *OffsiteManager) Start(ctx context.Context) {
	if !m.Enabled() || strings.TrimSpace(m.cfg.Schedule) == "" {
		return
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				now := m.now().UTC()
				if !m.shouldRunCronAt(now) {
					continue
				}
				runCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
				res, err := m.Push(runCtx)
				cancel()
				if err != nil {
					m.logger.Warn("scheduled offsite backup failed", "provider", m.cfg.Provider, "error", err)
				} else {
					m.logger.Info("scheduled offsite backup uploaded",
						"provider", res.Provider, "key", res.Key, "size_bytes", res.SizeBytes, "pruned", res.PrunedCount)
				}
			}
		}
	}()
}

// Wait waits for the cron runner goroutine to exit.
func (m *OffsiteManager) Wait(ctx context.Context) error {
	if m == nil {
		return nil
	}
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Push snapshots the configured database, encrypts with AES-256-GCM, uploads to the offsite backend, and prunes old archives.
func (m *OffsiteManager) Push(ctx context.Context) (OffsitePushResult, error) {
	if !m.Enabled() {
		return OffsitePushResult{}, fmt.Errorf("%w: offsite backups are not configured", domain.ErrInvalidPolicy)
	}
	if !isPostgresOffsiteDriver(m.cfg.StorageDriver) && m.creator == nil {
		return OffsitePushResult{}, fmt.Errorf("%w: backup source store unavailable", domain.ErrServiceUnavailable)
	}
	now := m.now().UTC()
	m.mu.Lock()
	m.lastRunAt = now
	m.mu.Unlock()

	tmpDir, err := os.MkdirTemp(m.workDir, "mergerail-offsite-*")
	if err != nil {
		m.recordFailure(err)
		return OffsitePushResult{}, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	stamp := now.Format("20060102-150405.000")
	plainName, plainPath, err := m.createOffsitePlainSnapshot(ctx, tmpDir, stamp)
	if err != nil {
		m.recordFailure(err)
		return OffsitePushResult{}, err
	}
	encPath := filepath.Join(tmpDir, plainName+".mrbackup.enc")
	plainInfo, err := os.Stat(plainPath)
	if err != nil {
		m.recordFailure(err)
		return OffsitePushResult{}, err
	}
	meta := EnvelopeMeta{Filename: plainName, CreatedAt: now}
	encSize, err := EncryptFile(plainPath, encPath, m.cfg.EncryptionKey, meta)
	if err != nil {
		m.recordFailure(err)
		return OffsitePushResult{}, err
	}

	prefix := normalizeOffsitePrefix(m.cfg.Prefix)
	objectKey := prefix + plainName + ".mrbackup.enc"

	encDigest, err := sha256FileHex(encPath)
	if err != nil {
		m.recordFailure(err)
		return OffsitePushResult{}, err
	}

	f, err := os.Open(encPath) //nolint:gosec // G304: freshly created temp encrypted backup
	if err != nil {
		m.recordFailure(err)
		return OffsitePushResult{}, err
	}
	putErr := m.backend.Put(ctx, objectKey, f, encSize)
	_ = f.Close()
	if putErr != nil {
		m.recordFailure(putErr)
		return OffsitePushResult{}, putErr
	}

	pruned := m.pruneOffsite(ctx, prefix)
	m.mu.Lock()
	m.lastSuccessAt = now
	m.lastError = ""
	m.lastUploadedKey = objectKey
	m.mu.Unlock()

	return OffsitePushResult{
		Key:          objectKey,
		SizeBytes:    encSize,
		PlainBytes:   plainInfo.Size(),
		PrunedCount:  pruned,
		UploadedAt:   now,
		Provider:     m.backend.Name(),
		Encrypted:    true,
		SHA256Digest: encDigest,
	}, nil
}

// List lists encrypted offsite backup objects under the configured prefix.
func (m *OffsiteManager) List(ctx context.Context) ([]domain.OffsiteBackupObject, error) {
	if !m.Enabled() {
		return []domain.OffsiteBackupObject{}, nil
	}
	return m.backend.List(ctx, normalizeOffsitePrefix(m.cfg.Prefix))
}

// Restore downloads key from offsite storage, decrypts the AES-256-GCM envelope, verifies SQLite
// integrity via PRAGMA quick_check, and when verifyOnly is false stages the verified copy inside
// the managed <db-dir>/restored/ directory without mutating the active live SQLite file.
func (m *OffsiteManager) Restore(ctx context.Context, key string, verifyOnly bool, targetPath string) (OffsiteRestoreResult, error) {
	if !m.Enabled() {
		return OffsiteRestoreResult{}, fmt.Errorf("%w: offsite backups are not configured", domain.ErrInvalidPolicy)
	}
	cleanKey, err := sanitizeOffsiteKey(key)
	if err != nil {
		return OffsiteRestoreResult{}, fmt.Errorf("%w: %w", domain.ErrInvalidPolicy, err)
	}
	if prefix := normalizeOffsitePrefix(m.cfg.Prefix); prefix != "" && !strings.HasPrefix(cleanKey, prefix) {
		return OffsiteRestoreResult{}, fmt.Errorf("%w: backup key must reside under configured offsite prefix %q", domain.ErrInvalidPolicy, prefix)
	}

	now := m.now().UTC()
	tmpDir, err := os.MkdirTemp(m.workDir, "mergerail-restore-*")
	if err != nil {
		return OffsiteRestoreResult{}, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	encPath := filepath.Join(tmpDir, "download.mrbackup.enc")
	if err := m.downloadOffsiteArchive(ctx, cleanKey, encPath); err != nil {
		return OffsiteRestoreResult{}, err
	}
	plainPath := filepath.Join(tmpDir, "restored.backup")
	meta, _, err := DecryptFileWithKeys(encPath, plainPath, m.cfg.EncryptionKey, m.cfg.PreviousEncryptionKeys)
	if err != nil {
		return OffsiteRestoreResult{}, fmt.Errorf("%w: %w", domain.ErrInvalidPolicy, err)
	}
	return m.verifyAndStageOffsiteBackup(ctx, cleanKey, meta, plainPath, verifyOnly, targetPath, now)
}

func (m *OffsiteManager) downloadOffsiteArchive(ctx context.Context, cleanKey, encPath string) error {
	rc, err := m.backend.Get(ctx, cleanKey)
	if err != nil {
		return err
	}
	encOut, err := os.Create(encPath) //nolint:gosec // G304: managed temp restore directory
	if err != nil {
		_ = rc.Close()
		return err
	}
	_, copyErr := io.Copy(encOut, rc)
	_ = rc.Close()
	closeErr := encOut.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func (m *OffsiteManager) verifyAndStageOffsiteBackup(
	ctx context.Context,
	cleanKey string,
	meta EnvelopeMeta,
	plainPath string,
	verifyOnly bool,
	targetPath string,
	now time.Time,
) (OffsiteRestoreResult, error) {
	pgArchive := isPostgresBackupArchive(cleanKey, meta.Filename, m.cfg.StorageDriver)
	var restoreDir, stagedDst string
	if !verifyOnly {
		var err error
		if pgArchive {
			restoreDir, stagedDst, err = resolvePostgresOffsiteRestoreTarget(m.workDir, m.targetDB, targetPath, now)
		} else {
			restoreDir, stagedDst, err = resolveOffsiteRestoreTarget(m.targetDB, targetPath, now)
		}
		if err != nil {
			return OffsiteRestoreResult{}, err
		}
	}
	if err := m.verifyPlainBackup(ctx, plainPath, pgArchive); err != nil {
		return OffsiteRestoreResult{}, err
	}

	res := OffsiteRestoreResult{
		Key:          cleanKey,
		VerifiedOnly: verifyOnly,
		QuickCheck:   "ok",
		PlainBytes:   meta.PlaintextSize,
		CompletedAt:  now,
	}
	if verifyOnly {
		return res, nil
	}
	if err := stageRestoredDatabase(plainPath, restoreDir, stagedDst); err != nil {
		return OffsiteRestoreResult{}, err
	}
	res.RestoredTo = stagedDst
	return res, nil
}

func (m *OffsiteManager) verifyPlainBackup(ctx context.Context, plainPath string, pgArchive bool) error {
	if pgArchive {
		if err := verifyPostgresBackup(ctx, plainPath, m.cfg.PGRestoreBin); err != nil {
			return fmt.Errorf("offsite postgres backup integrity check failed: %w", err)
		}
		return nil
	}
	if err := VerifyQuickCheck(ctx, plainPath); err != nil {
		return fmt.Errorf("offsite backup integrity check failed: %w", err)
	}
	return nil
}

func (m *OffsiteManager) pruneOffsite(ctx context.Context, prefix string) int {
	if m.cfg.RetentionCount <= 0 {
		return 0
	}
	objs, err := m.backend.List(ctx, prefix)
	if err != nil || len(objs) <= m.cfg.RetentionCount {
		return 0
	}
	pruned := 0
	for _, old := range objs[m.cfg.RetentionCount:] {
		if delErr := m.backend.Delete(ctx, old.Key); delErr != nil {
			m.logger.Warn("prune old offsite backup failed", "key", old.Key, "error", delErr)
			continue
		}
		pruned++
	}
	return pruned
}

func (m *OffsiteManager) recordFailure(err error) {
	if err == nil {
		return
	}
	m.mu.Lock()
	m.lastError = err.Error()
	m.mu.Unlock()
}

func (m *OffsiteManager) shouldRunCronAt(now time.Time) bool {
	sched := strings.TrimSpace(m.cfg.Schedule)
	if sched == "" {
		return false
	}
	slot := now.Truncate(time.Minute).Unix()
	m.mu.Lock()
	alreadyRanSlot := m.lastCronSlot == slot
	lastRun := m.lastRunAt
	m.mu.Unlock()

	if dur, err := time.ParseDuration(sched); err == nil && dur >= time.Minute {
		if lastRun.IsZero() || now.Sub(lastRun) >= dur {
			m.mu.Lock()
			m.lastCronSlot = slot
			m.mu.Unlock()
			return true
		}
		return false
	}
	if alreadyRanSlot {
		return false
	}
	if !MatchCronExpression(sched, now) {
		return false
	}
	m.mu.Lock()
	m.lastCronSlot = slot
	m.mu.Unlock()
	return true
}

// MatchCronExpression evaluates standard 5-field UTC cron expressions ("min hour dom month dow")
// plus @hourly, @daily, and @weekly presets.
func MatchCronExpression(expr string, now time.Time) bool {
	s := strings.ToLower(strings.TrimSpace(expr))
	switch s {
	case "@hourly":
		s = "0 * * * *"
	case "@daily", "@midnight":
		s = "0 0 * * *"
	case "@weekly":
		s = "0 0 * * 0"
	}
	fields := strings.Fields(s)
	if len(fields) != 5 {
		return false
	}
	utc := now.UTC()
	return matchCronField(fields[0], utc.Minute(), 0, 59) &&
		matchCronField(fields[1], utc.Hour(), 0, 23) &&
		matchCronField(fields[2], utc.Day(), 1, 31) &&
		matchCronField(fields[3], int(utc.Month()), 1, 12) &&
		matchCronField(fields[4], int(utc.Weekday()), 0, 6)
}

func matchCronField(field string, val, minV, maxV int) bool {
	for _, rawPart := range strings.Split(field, ",") {
		if matchCronPart(strings.TrimSpace(rawPart), val, minV, maxV) {
			return true
		}
	}
	return false
}

func matchCronPart(part string, val, minV, maxV int) bool {
	if part == "*" {
		return true
	}
	step := 1
	if base, stepStr, hasStep := strings.Cut(part, "/"); hasStep {
		n, err := strconv.Atoi(stepStr)
		if err != nil || n <= 0 {
			return false
		}
		step = n
		part = base
	}
	if part == "*" {
		return (val-minV)%step == 0
	}
	if loStr, hiStr, hasRange := strings.Cut(part, "-"); hasRange {
		lo, err1 := strconv.Atoi(loStr)
		hi, err2 := strconv.Atoi(hiStr)
		return err1 == nil && err2 == nil && lo >= minV && hi <= maxV && val >= lo && val <= hi && (val-lo)%step == 0
	}
	exact, err := strconv.Atoi(part)
	return err == nil && exact == val
}
