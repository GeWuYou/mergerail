package backupfile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// OffsiteBackend abstracts pluggable offsite backup object storage (S3, R2, WebDAV, local).
type OffsiteBackend interface {
	Name() string
	Put(ctx context.Context, key string, r io.Reader, size int64) error
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	List(ctx context.Context, prefix string) ([]domain.OffsiteBackupObject, error)
	Delete(ctx context.Context, key string) error
}

// OffsiteConfig configures one offsite encrypted backup destination and schedule.
type OffsiteConfig struct {
	Enabled                bool
	Provider               string // "s3" | "r2" | "webdav" | "local"
	Endpoint               string
	Region                 string
	Bucket                 string
	Prefix                 string
	AccessKey              string
	SecretKey              string
	EncryptionKey          string
	PreviousEncryptionKeys []string
	Schedule               string
	RetentionCount         int
	StorageDriver          string // "sqlite" | "postgres"
	PostgresDSN            string
	PGDumpBin              string // optional override for tests; defaults to "pg_dump"
	PGRestoreBin           string // optional override for tests; defaults to "pg_restore"
	HTTPClient             *http.Client
}

// NewOffsiteBackend constructs the configured OffsiteBackend implementation.
func NewOffsiteBackend(cfg OffsiteConfig) (OffsiteBackend, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	switch provider {
	case "s3", "r2":
		region := strings.TrimSpace(cfg.Region)
		if region == "" {
			if provider == "r2" {
				region = "auto"
			} else {
				region = "us-east-1"
			}
		}
		endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
		if endpoint == "" && provider == "s3" {
			endpoint = fmt.Sprintf("https://s3.%s.amazonaws.com", region)
		}
		if endpoint == "" {
			return nil, errors.New("offsite endpoint is required for r2")
		}
		if strings.TrimSpace(cfg.Bucket) == "" {
			return nil, errors.New("offsite bucket is required")
		}
		return &S3Backend{
			provider:  provider,
			endpoint:  endpoint,
			region:    region,
			bucket:    strings.TrimSpace(cfg.Bucket),
			accessKey: strings.TrimSpace(cfg.AccessKey),
			secretKey: strings.TrimSpace(cfg.SecretKey),
			client:    client,
			now:       time.Now,
		}, nil
	case "webdav":
		endpoint := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
		if endpoint == "" {
			return nil, errors.New("webdav endpoint is required")
		}
		return &WebDAVBackend{
			endpoint: endpoint,
			username: strings.TrimSpace(cfg.AccessKey),
			password: strings.TrimSpace(cfg.SecretKey),
			client:   client,
		}, nil
	case "local":
		dir := strings.TrimSpace(cfg.Endpoint)
		if dir == "" {
			return nil, errors.New("local offsite directory is required")
		}
		return &LocalBackend{rootDir: dir}, nil
	default:
		return nil, fmt.Errorf("unsupported offsite backup provider %q", cfg.Provider)
	}
}

func normalizeOffsitePrefix(prefix string) string {
	p := strings.Trim(strings.ReplaceAll(strings.TrimSpace(prefix), "\\", "/"), "/")
	if p == "" {
		return "mergerail-backups/"
	}
	return p + "/"
}

func sanitizeOffsiteKey(key string) (string, error) {
	cleaned := strings.TrimLeft(strings.ReplaceAll(strings.TrimSpace(key), "\\", "/"), "/")
	if cleaned == "" || strings.Contains(cleaned, "..") || strings.ContainsRune(cleaned, '\x00') {
		return "", errors.New("invalid offsite backup object key")
	}
	return cleaned, nil
}

func sha256FileHex(path string) (string, error) {
	f, err := os.Open(filepath.Clean(path)) //nolint:gosec // G304: managed temp backup path
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// resolveOffsiteRestoreTarget validates caller-supplied targetPath and resolves a safe staged
// file path strictly inside <filepath.Dir(targetDB)>/restored/ without ever targeting targetDB.
func resolveOffsiteRestoreTarget(targetDB, targetPath string, now time.Time) (restoreDir, dstPath string, err error) {
	cleanDB := strings.TrimSpace(targetDB)
	if cleanDB == "" || cleanDB == ":memory:" || strings.HasPrefix(cleanDB, "file:") {
		return "", "", fmt.Errorf("%w: cannot stage offsite restore without a file-backed MERGERAIL_SQLITE_PATH; pass verify_only=true", domain.ErrInvalidPolicy)
	}
	rawTarget := strings.TrimSpace(targetPath)
	var filename string
	if rawTarget == "" {
		filename = fmt.Sprintf("restored-%s.db", now.UTC().Format("20060102-150405.000"))
	} else {
		if filepath.IsAbs(rawTarget) ||
			strings.ContainsAny(rawTarget, `/\`) ||
			strings.Contains(rawTarget, "..") ||
			strings.ContainsRune(rawTarget, '\x00') ||
			rawTarget == "." ||
			filepath.Base(rawTarget) != rawTarget ||
			filepath.Clean(rawTarget) != rawTarget {
			return "", "", fmt.Errorf("%w: target_path must be empty or a bare filename without path separators or traversal", domain.ErrInvalidPolicy)
		}
		filename = rawTarget
	}
	restoreDir = filepath.Join(filepath.Dir(filepath.Clean(cleanDB)), "restored")
	dstPath = filepath.Join(restoreDir, filename)
	rel, relErr := filepath.Rel(restoreDir, dstPath)
	if relErr != nil || rel == "." || rel == ".." || strings.Contains(rel, string(filepath.Separator)) {
		return "", "", fmt.Errorf("%w: invalid restore target filename", domain.ErrInvalidPolicy)
	}
	return restoreDir, dstPath, nil
}

func stageRestoredDatabase(plainPath, restoreDir, dstPath string) error {
	if err := os.MkdirAll(restoreDir, 0o700); err != nil {
		return fmt.Errorf("create managed restore directory %s: %w", restoreDir, err)
	}
	if err := os.Chmod(restoreDir, 0o700); err != nil { //nolint:gosec // G302: managed restore directory requires owner-only 0700 traverse perms
		return fmt.Errorf("chmod managed restore directory %s: %w", restoreDir, err)
	}
	if err := copyFileAtomic(plainPath, dstPath, 0o600); err != nil {
		return fmt.Errorf("stage restored backup into %s: %w", dstPath, err)
	}
	return nil
}
