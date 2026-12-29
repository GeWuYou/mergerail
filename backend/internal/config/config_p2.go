package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// OTELConfig holds opt-in OpenTelemetry tracing settings.
type OTELConfig struct {
	Enabled     bool
	Endpoint    string
	ServiceName string
	SampleRate  float64
	Protocol    string // "otlphttp" | "stdout"
}

// StorageConfig holds persistence driver selection and HA leader-lease settings.
type StorageConfig struct {
	Driver      string // "sqlite" | "postgres"
	PostgresDSN string
	InstanceID  string
	LeaseTTLSec int
}

// OffsiteBackupConfig holds encrypted offsite backup destination and cron schedule settings.
type OffsiteBackupConfig struct {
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
}

// ChatOpsConfig holds signed two-way Slack & Feishu interactive callback settings.
type ChatOpsConfig struct {
	SlackSigningSecret      string
	FeishuVerificationToken string
	FeishuSigningSecret     string
	AllowedUsers            []string
	ReplayWindowSec         int
}

func loadP2Config(cfg *Config) error {
	otelEnabled, err := envBoolOrDefault("MERGERAIL_OTEL_ENABLED", false)
	if err != nil {
		return err
	}
	sampleRate, err := envFloat64OrDefault("MERGERAIL_OTEL_SAMPLE_RATE", 1.0)
	if err != nil {
		return err
	}
	otelProto := strings.ToLower(envOrDefault("MERGERAIL_OTEL_PROTOCOL", "otlphttp"))
	cfg.OTEL = OTELConfig{
		Enabled:     otelEnabled,
		Endpoint:    strings.TrimSpace(os.Getenv("MERGERAIL_OTEL_ENDPOINT")),
		ServiceName: envOrDefault("MERGERAIL_OTEL_SERVICE_NAME", "mergerail"),
		SampleRate:  sampleRate,
		Protocol:    otelProto,
	}

	leaseTTL, err := envIntOrDefault("MERGERAIL_LEASE_TTL_SEC", 30)
	if err != nil {
		return err
	}
	cfg.Storage = StorageConfig{
		Driver:      strings.ToLower(envOrDefault("MERGERAIL_STORAGE_DRIVER", "sqlite")),
		PostgresDSN: strings.TrimSpace(os.Getenv("MERGERAIL_POSTGRES_DSN")),
		InstanceID:  strings.TrimSpace(os.Getenv("MERGERAIL_INSTANCE_ID")),
		LeaseTTLSec: leaseTTL,
	}

	offsiteEnabled, err := envBoolOrDefault("MERGERAIL_OFFSITE_BACKUP_ENABLED", false)
	if err != nil {
		return err
	}
	retentionCount, err := envIntOrDefault("MERGERAIL_OFFSITE_BACKUP_RETENTION_COUNT", 14)
	if err != nil {
		return err
	}
	cfg.OffsiteBackup = OffsiteBackupConfig{
		Enabled:                offsiteEnabled,
		Provider:               strings.ToLower(strings.TrimSpace(os.Getenv("MERGERAIL_OFFSITE_BACKUP_PROVIDER"))),
		Endpoint:               strings.TrimSpace(os.Getenv("MERGERAIL_OFFSITE_BACKUP_ENDPOINT")),
		Region:                 strings.TrimSpace(os.Getenv("MERGERAIL_OFFSITE_BACKUP_REGION")),
		Bucket:                 strings.TrimSpace(os.Getenv("MERGERAIL_OFFSITE_BACKUP_BUCKET")),
		Prefix:                 strings.TrimSpace(os.Getenv("MERGERAIL_OFFSITE_BACKUP_PREFIX")),
		AccessKey:              strings.TrimSpace(os.Getenv("MERGERAIL_OFFSITE_BACKUP_ACCESS_KEY")),
		SecretKey:              strings.TrimSpace(os.Getenv("MERGERAIL_OFFSITE_BACKUP_SECRET_KEY")),
		EncryptionKey:          strings.TrimSpace(os.Getenv("MERGERAIL_OFFSITE_BACKUP_ENCRYPTION_KEY")),
		PreviousEncryptionKeys: parseSecretKeyList(os.Getenv("MERGERAIL_OFFSITE_BACKUP_PREVIOUS_ENCRYPTION_KEYS")),
		Schedule:               strings.TrimSpace(os.Getenv("MERGERAIL_OFFSITE_BACKUP_SCHEDULE")),
		RetentionCount:         retentionCount,
	}

	replayWindowSec, err := envIntOrDefault("MERGERAIL_CHATOPS_REPLAY_WINDOW_SEC", 300)
	if err != nil {
		return err
	}
	cfg.ChatOps = ChatOpsConfig{
		SlackSigningSecret:      strings.TrimSpace(os.Getenv("MERGERAIL_CHATOPS_SLACK_SIGNING_SECRET")),
		FeishuVerificationToken: strings.TrimSpace(os.Getenv("MERGERAIL_CHATOPS_FEISHU_VERIFICATION_TOKEN")),
		FeishuSigningSecret:     strings.TrimSpace(os.Getenv("MERGERAIL_CHATOPS_FEISHU_SIGNING_SECRET")),
		AllowedUsers:            envCSV("MERGERAIL_CHATOPS_ALLOWED_USERS"),
		ReplayWindowSec:         replayWindowSec,
	}
	return nil
}

func (c Config) validateP2Config() error {
	if err := c.validateOTELConfig(); err != nil {
		return err
	}
	if err := c.validateStorageConfig(); err != nil {
		return err
	}
	if err := c.validateOffsiteBackupConfig(); err != nil {
		return err
	}
	if c.ChatOps.ReplayWindowSec != 0 && (c.ChatOps.ReplayWindowSec < 30 || c.ChatOps.ReplayWindowSec > 3600) {
		return fmt.Errorf("MERGERAIL_CHATOPS_REPLAY_WINDOW_SEC must be in 30..3600: %d", c.ChatOps.ReplayWindowSec)
	}
	return nil
}

func (c Config) validateOTELConfig() error {
	proto := strings.ToLower(strings.TrimSpace(c.OTEL.Protocol))
	if proto != "" && proto != "otlphttp" && proto != "stdout" {
		return fmt.Errorf("MERGERAIL_OTEL_PROTOCOL must be otlphttp or stdout: %q", c.OTEL.Protocol)
	}
	if c.OTEL.SampleRate < 0 || c.OTEL.SampleRate > 1 {
		return fmt.Errorf("MERGERAIL_OTEL_SAMPLE_RATE must be in 0.0..1.0: %v", c.OTEL.SampleRate)
	}
	if c.OTEL.Endpoint != "" {
		if err := validateHTTPURL("MERGERAIL_OTEL_ENDPOINT", c.OTEL.Endpoint, false); err != nil {
			return err
		}
	}
	if c.OTEL.Enabled && (proto == "" || proto == "otlphttp") && c.OTEL.Endpoint == "" {
		return errors.New("MERGERAIL_OTEL_ENDPOINT is required when MERGERAIL_OTEL_ENABLED=true with protocol=otlphttp")
	}
	return nil
}

func (c Config) validateStorageConfig() error {
	driver := strings.ToLower(strings.TrimSpace(c.Storage.Driver))
	switch driver {
	case "", "sqlite":
	case "postgres":
		if strings.TrimSpace(c.Storage.PostgresDSN) == "" {
			return errors.New("MERGERAIL_POSTGRES_DSN is required when MERGERAIL_STORAGE_DRIVER=postgres")
		}
	default:
		return fmt.Errorf("MERGERAIL_STORAGE_DRIVER must be sqlite or postgres: %q", c.Storage.Driver)
	}
	if c.Storage.LeaseTTLSec != 0 && (c.Storage.LeaseTTLSec < 5 || c.Storage.LeaseTTLSec > 600) {
		return fmt.Errorf("MERGERAIL_LEASE_TTL_SEC must be in 5..600: %d", c.Storage.LeaseTTLSec)
	}
	return nil
}

func (c Config) validateOffsiteBackupConfig() error {
	if !c.OffsiteBackup.Enabled {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(c.OffsiteBackup.Provider)) {
	case "s3", "r2":
		if strings.TrimSpace(c.OffsiteBackup.Bucket) == "" {
			return errors.New("MERGERAIL_OFFSITE_BACKUP_BUCKET is required for s3/r2 offsite backups")
		}
		if c.OffsiteBackup.Endpoint != "" {
			if err := validateHTTPURL("MERGERAIL_OFFSITE_BACKUP_ENDPOINT", c.OffsiteBackup.Endpoint, false); err != nil {
				return err
			}
		}
	case "webdav":
		if err := validateHTTPURL("MERGERAIL_OFFSITE_BACKUP_ENDPOINT", c.OffsiteBackup.Endpoint, true); err != nil {
			return err
		}
	case "local":
		if strings.TrimSpace(c.OffsiteBackup.Endpoint) == "" {
			return errors.New("MERGERAIL_OFFSITE_BACKUP_ENDPOINT (directory path) is required for local offsite backups")
		}
	default:
		return fmt.Errorf("MERGERAIL_OFFSITE_BACKUP_PROVIDER must be s3, r2, webdav, or local: %q", c.OffsiteBackup.Provider)
	}
	if strings.TrimSpace(c.OffsiteBackup.EncryptionKey) == "" {
		return errors.New("MERGERAIL_OFFSITE_BACKUP_ENCRYPTION_KEY is required when offsite backups are enabled")
	}
	if c.OffsiteBackup.RetentionCount < 1 || c.OffsiteBackup.RetentionCount > 365 {
		return fmt.Errorf("MERGERAIL_OFFSITE_BACKUP_RETENTION_COUNT must be in 1..365: %d", c.OffsiteBackup.RetentionCount)
	}
	return nil
}

func envFloat64OrDefault(key string, fallback float64) (float64, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid float value %q: %w", key, raw, err)
	}
	return v, nil
}

// parseSecretKeyList parses comma- or newline-separated secret passphrases, trimming
// whitespace and deduplicating exact entries while preserving order.
func parseSecretKeyList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r'
	})
	seen := make(map[string]struct{}, len(parts))
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		if _, dup := seen[trimmed]; dup {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
