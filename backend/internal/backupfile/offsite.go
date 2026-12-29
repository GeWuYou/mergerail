package backupfile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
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
	Enabled        bool
	Provider       string // "s3" | "r2" | "webdav" | "local"
	Endpoint       string
	Region         string
	Bucket         string
	Prefix         string
	AccessKey      string
	SecretKey      string
	EncryptionKey  string
	Schedule       string
	RetentionCount int
	HTTPClient     *http.Client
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
	if cleaned == "" || strings.Contains(cleaned, "..") {
		return "", errors.New("invalid offsite backup object key")
	}
	return cleaned, nil
}
