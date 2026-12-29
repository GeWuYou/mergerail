package backupfile

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/jackc/pgx/v5"
)

var allowedPGDumpBaseEnv = []string{
	"PATH",
	"HOME",
	"TMPDIR",
	"TZ",
	"LC_ALL",
	"LANG",
	"PGSSLROOTCERT",
	"PGSSLCERT",
	"PGSSLKEY",
	"PGSSLCRL",
	"PGSSLCRLDIR",
	"PGSSLSNI",
}

func isPostgresOffsiteDriver(driver string) bool {
	return strings.EqualFold(strings.TrimSpace(driver), "postgres")
}

func isPostgresBackupArchive(key, metaFilename, driver string) bool {
	if isPostgresOffsiteDriver(driver) {
		return true
	}
	lowerMeta := strings.ToLower(strings.TrimSpace(metaFilename))
	if strings.HasSuffix(lowerMeta, ".pgdump") {
		return true
	}
	lowerKey := strings.ToLower(strings.TrimSpace(key))
	return strings.HasSuffix(lowerKey, ".pgdump") || strings.Contains(lowerKey, ".pgdump.")
}

func verifyPostgresBackup(ctx context.Context, dumpPath, pgRestoreBin string) error {
	clean := filepath.Clean(strings.TrimSpace(dumpPath))
	if clean == "" || clean == "." {
		return fmt.Errorf("postgres backup path is required")
	}
	binName := strings.TrimSpace(pgRestoreBin)
	if binName == "" {
		binName = "pg_restore"
	}
	binPath, err := exec.LookPath(binName)
	if err != nil {
		return fmt.Errorf("pg_restore binary not found in PATH; install postgresql-client to verify PostgreSQL backups: %w", err)
	}
	cmd := exec.CommandContext(ctx, binPath, "--list", clean) //nolint:gosec // G204: invokes resolved pg_restore binary with explicit argv and no shell
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if len(detail) > 512 {
			detail = detail[:512] + "..."
		}
		if detail != "" {
			return fmt.Errorf("pg_restore --list failed: %w: %s", err, detail)
		}
		return fmt.Errorf("pg_restore --list failed: %w", err)
	}
	if strings.TrimSpace(stdout.String()) == "" {
		return fmt.Errorf("pg_restore --list produced empty archive table of contents")
	}
	return nil
}

func resolvePostgresOffsiteRestoreTarget(workDir, targetDB, targetPath string, now time.Time) (restoreDir, dstPath string, err error) {
	baseDir := strings.TrimSpace(workDir)
	if baseDir == "" {
		if cleanDB := strings.TrimSpace(targetDB); cleanDB != "" && cleanDB != ":memory:" && !strings.HasPrefix(cleanDB, "file:") {
			baseDir = filepath.Dir(filepath.Clean(cleanDB))
		}
	}
	if baseDir == "" {
		return "", "", fmt.Errorf("%w: cannot stage PostgreSQL offsite restore without a managed work directory; pass verify_only=true", domain.ErrInvalidPolicy)
	}
	rawTarget := strings.TrimSpace(targetPath)
	var filename string
	if rawTarget == "" {
		filename = fmt.Sprintf("restored-%s.pgdump", now.UTC().Format("20060102-150405.000"))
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
	restoreDir = filepath.Join(filepath.Clean(baseDir), "restored")
	dstPath = filepath.Join(restoreDir, filename)
	rel, relErr := filepath.Rel(restoreDir, dstPath)
	if relErr != nil || rel == "." || rel == ".." || strings.Contains(rel, string(filepath.Separator)) {
		return "", "", fmt.Errorf("%w: invalid restore target filename", domain.ErrInvalidPolicy)
	}
	return restoreDir, dstPath, nil
}

func (m *OffsiteManager) createOffsitePlainSnapshot(ctx context.Context, tmpDir, stamp string) (string, string, error) {
	if isPostgresOffsiteDriver(m.cfg.StorageDriver) {
		plainName := fmt.Sprintf("mergerail-backup-%s.pgdump", stamp)
		plainPath := filepath.Join(tmpDir, plainName)
		if err := dumpPostgresBackup(ctx, m.cfg.PostgresDSN, plainPath, m.cfg.PGDumpBin); err != nil {
			return "", "", err
		}
		return plainName, plainPath, nil
	}
	plainName := fmt.Sprintf("mergerail-backup-%s.db", stamp)
	plainPath := filepath.Join(tmpDir, plainName)
	if err := m.creator.Backup(ctx, plainPath); err != nil {
		return "", "", err
	}
	return plainName, plainPath, nil
}

func dumpPostgresBackup(ctx context.Context, dsn, destPath, pgDumpBin string) error {
	trimmedDSN := strings.TrimSpace(dsn)
	if trimmedDSN == "" {
		return fmt.Errorf("%w: postgres DSN is required for PostgreSQL offsite backups", domain.ErrInvalidPolicy)
	}
	binName := strings.TrimSpace(pgDumpBin)
	if binName == "" {
		binName = "pg_dump"
	}
	binPath, err := exec.LookPath(binName)
	if err != nil {
		return fmt.Errorf("pg_dump binary not found in PATH; install postgresql-client to enable PostgreSQL offsite backups: %w", err)
	}

	connCfg, err := pgx.ParseConfig(trimmedDSN)
	if err != nil {
		return fmt.Errorf("%w: parse postgres DSN for pg_dump: %s",
			domain.ErrInvalidPolicy, scrubPGSecrets(err.Error(), trimmedDSN))
	}

	args := []string{
		"--format=custom",
		"--no-owner",
		"--no-privileges",
		"--file=" + destPath,
	}
	cmd := exec.CommandContext(ctx, binPath, args...) //nolint:gosec // G204: invokes resolved pg_dump binary with explicit argv and no shell
	cmd.Env = buildScrubbedPGDumpEnv(connCfg, trimmedDSN)

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		detail = scrubPGSecrets(detail, connCfg.Password, trimmedDSN)
		if len(detail) > 512 {
			detail = detail[:512] + "..."
		}
		if detail != "" {
			return fmt.Errorf("pg_dump failed: %w: %s", err, detail)
		}
		return fmt.Errorf("pg_dump failed: %s", scrubPGSecrets(err.Error(), connCfg.Password, trimmedDSN))
	}
	return nil
}

func buildScrubbedPGDumpEnv(connCfg *pgx.ConnConfig, rawDSN string) []string {
	env := make([]string, 0, len(allowedPGDumpBaseEnv)+6)
	for _, key := range allowedPGDumpBaseEnv {
		if val, ok := os.LookupEnv(key); ok && val != "" {
			env = append(env, key+"="+val)
		}
	}
	if host := strings.TrimSpace(connCfg.Host); host != "" {
		env = append(env, "PGHOST="+host)
	}
	if connCfg.Port > 0 {
		env = append(env, "PGPORT="+strconv.FormatUint(uint64(connCfg.Port), 10))
	}
	if user := strings.TrimSpace(connCfg.User); user != "" {
		env = append(env, "PGUSER="+user)
	}
	if database := strings.TrimSpace(connCfg.Database); database != "" {
		env = append(env, "PGDATABASE="+database)
	}
	if connCfg.Password != "" {
		env = append(env, "PGPASSWORD="+connCfg.Password)
	}
	if sslMode := resolvePGSSLMode(rawDSN, connCfg); sslMode != "" {
		env = append(env, "PGSSLMODE="+sslMode)
	}
	for _, spec := range [][2]string{
		{"sslrootcert", "PGSSLROOTCERT"},
		{"sslcert", "PGSSLCERT"},
		{"sslkey", "PGSSLKEY"},
		{"sslcrl", "PGSSLCRL"},
	} {
		if val := extractDSNParam(rawDSN, spec[0]); val != "" {
			env = append(env, spec[1]+"="+val)
		}
	}
	return env
}

func extractDSNParam(rawDSN, key string) string {
	trimmed := strings.TrimSpace(rawDSN)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		if u, err := url.Parse(trimmed); err == nil {
			return strings.TrimSpace(u.Query().Get(key))
		}
		return ""
	}
	for _, token := range splitLibpqTokens(trimmed) {
		k, v, ok := strings.Cut(token, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), key) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func resolvePGSSLMode(rawDSN string, connCfg *pgx.ConnConfig) string {
	if mode := extractDSNSSLMode(rawDSN); mode != "" {
		return mode
	}
	if connCfg != nil {
		if mode := normalizePGSSLMode(connCfg.RuntimeParams["sslmode"]); mode != "" {
			return mode
		}
		if connCfg.TLSConfig != nil && len(connCfg.Fallbacks) == 0 {
			if connCfg.TLSConfig.InsecureSkipVerify {
				return "require"
			}
			return "verify-full"
		}
	}
	return ""
}

func extractDSNSSLMode(rawDSN string) string {
	trimmed := strings.TrimSpace(rawDSN)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") {
		if u, err := url.Parse(trimmed); err == nil {
			return normalizePGSSLMode(u.Query().Get("sslmode"))
		}
		return ""
	}
	for _, token := range splitLibpqTokens(trimmed) {
		k, v, ok := strings.Cut(token, "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), "sslmode") {
			return normalizePGSSLMode(v)
		}
	}
	return ""
}

func splitLibpqTokens(s string) []string {
	var out []string
	var cur strings.Builder
	inQuotes := false
	escaped := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && inQuotes {
			escaped = true
			continue
		}
		if ch == '\'' {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes && (ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r') {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(ch)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func normalizePGSSLMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func scrubPGSecrets(text string, secrets ...string) string {
	out := text
	for _, secret := range secrets {
		if secret != "" {
			out = strings.ReplaceAll(out, secret, "[REDACTED]")
		}
	}
	return out
}
