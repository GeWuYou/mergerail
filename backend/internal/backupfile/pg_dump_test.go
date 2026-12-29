package backupfile

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDumpPostgresBackupMissingBinaryActionableError(t *testing.T) {
	err := dumpPostgresBackup(
		context.Background(),
		"postgres://mruser:mrpass@db.internal:5432/mergerail?sslmode=require",
		filepath.Join(t.TempDir(), "out.pgdump"),
		"mergerail-definitely-missing-pg-dump-bin",
	)
	if err == nil {
		t.Fatal("expected error when pg_dump binary is missing")
	}
	wantSubstr := "pg_dump binary not found in PATH; install postgresql-client to enable PostgreSQL offsite backups"
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Fatalf("expected actionable missing-binary message containing %q, got %q", wantSubstr, err.Error())
	}
}

func writeFakePGDumpScript(t *testing.T, dir, captureFile, mockPayload string) string {
	t.Helper()
	fakeBin := filepath.Join(dir, "fake-pg-dump")
	script := fmt.Sprintf(`#!/bin/sh
set -eu
out=""
{
  printf 'ARGS:%%s\n' "$*"
  printf 'PGHOST=%%s\n' "${PGHOST:-}"
  printf 'PGPORT=%%s\n' "${PGPORT:-}"
  printf 'PGUSER=%%s\n' "${PGUSER:-}"
  printf 'PGDATABASE=%%s\n' "${PGDATABASE:-}"
  printf 'PGPASSWORD=%%s\n' "${PGPASSWORD:-}"
  printf 'PGSSLMODE=%%s\n' "${PGSSLMODE:-}"
  printf 'UNRELATED_SECRET=%%s\n' "${UNRELATED_SECRET:-}"
} > %q
for arg in "$@"; do
  case "$arg" in
    --file=*) out="${arg#--file=}" ;;
  esac
done
printf %q > "$out"
`, captureFile, mockPayload)
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake pg_dump: %v", err)
	}
	return fakeBin
}

func assertFakePGDumpCapture(t *testing.T, captureFile, pgPass string) {
	t.Helper()
	capturedBytes, err := os.ReadFile(captureFile)
	if err != nil {
		t.Fatalf("read captured fake pg_dump output: %v", err)
	}
	captured := string(capturedBytes)
	if !strings.Contains(captured, "--format=custom --no-owner --no-privileges --file=") {
		t.Fatalf("expected standard pg_dump args, got:\n%s", captured)
	}
	firstLine, _, _ := strings.Cut(captured, "\n")
	if strings.Contains(firstLine, pgPass) || strings.Contains(firstLine, "postgres://") {
		t.Fatalf("DSN or password leaked into pg_dump argv: %q", firstLine)
	}
	for _, wantLine := range []string{
		"PGHOST=pg.example.internal",
		"PGPORT=5433",
		"PGUSER=mrbot",
		"PGDATABASE=mergerail_prod",
		"PGPASSWORD=" + pgPass,
		"PGSSLMODE=require",
		"UNRELATED_SECRET=",
	} {
		if !strings.Contains(captured, wantLine+"\n") {
			t.Fatalf("expected %q in fake pg_dump env capture, got:\n%s", wantLine, captured)
		}
	}
	if strings.Contains(captured, "must-not-leak-into-pgdump") {
		t.Fatalf("unrelated host secret leaked into pg_dump env:\n%s", captured)
	}
}

func TestPGDumpOffsitePushScrubsEnvAndRoundTripsEncryptedArchive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake pg_dump script test")
	}

	tmp := t.TempDir()
	captureFile := filepath.Join(tmp, "captured.txt")
	const mockPayload = "PGDMP-mock-postgres-custom-backup-payload-v1\n"
	fakeBin := writeFakePGDumpScript(t, tmp, captureFile, mockPayload)

	t.Setenv("UNRELATED_SECRET", "must-not-leak-into-pgdump")

	const pgPass = "s3cr3t-pg-pass-xyz"
	mgr, err := NewOffsiteManager(OffsiteConfig{
		Enabled:        true,
		Provider:       "local",
		Endpoint:       filepath.Join(tmp, "offsite"),
		Prefix:         "ha-cluster",
		EncryptionKey:  "offsite-master-key",
		RetentionCount: 3,
		StorageDriver:  "postgres",
		PostgresDSN:    "postgres://mrbot:" + pgPass + "@pg.example.internal:5433/mergerail_prod?sslmode=require",
		PGDumpBin:      fakeBin,
	}, nil, tmp, "", nil)
	if err != nil {
		t.Fatalf("NewOffsiteManager(postgres): %v", err)
	}
	mgr.now = func() time.Time { return time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC) }

	res, err := mgr.Push(context.Background())
	if err != nil {
		t.Fatalf("OffsiteManager.Push(postgres) failed: %v", err)
	}
	if !strings.HasSuffix(res.Key, ".pgdump.mrbackup.enc") || !strings.HasPrefix(res.Key, "ha-cluster/") {
		t.Fatalf("unexpected postgres offsite object key: %q", res.Key)
	}
	if res.PlainBytes != int64(len(mockPayload)) || !res.Encrypted || len(res.SHA256Digest) != 64 {
		t.Fatalf("unexpected push result: %+v", res)
	}

	assertFakePGDumpCapture(t, captureFile, pgPass)

	// Verify encrypted offsite object decrypts back to the exact pg_dump output bytes.
	rc, err := mgr.backend.Get(context.Background(), res.Key)
	if err != nil {
		t.Fatalf("LocalBackend.Get(%s): %v", res.Key, err)
	}
	encData, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil {
		t.Fatalf("read encrypted object: %v", err)
	}
	plain, meta, err := DecryptBytes(encData, "offsite-master-key")
	if err != nil {
		t.Fatalf("DecryptBytes: %v", err)
	}
	if string(plain) != mockPayload || !strings.HasSuffix(meta.Filename, ".pgdump") {
		t.Fatalf("decrypted round-trip mismatch: plain=%q meta=%+v", string(plain), meta)
	}
}

func TestDumpPostgresBackupScrubsPasswordFromStderrAndSupportsLibpqDSN(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake pg_dump script test")
	}

	tmp := t.TempDir()
	fakeBin := filepath.Join(tmp, "failing-pg-dump")
	const pgPass = "TopSecret#991"
	script := `#!/bin/sh
echo "pg_dump: connection failed using password ${PGPASSWORD} sslmode=${PGSSLMODE}" >&2
exit 2
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	err := dumpPostgresBackup(
		context.Background(),
		"host=db.local port=5432 user=admin password='"+pgPass+"' dbname=mr sslmode=verify-full",
		filepath.Join(tmp, "fail.pgdump"),
		fakeBin,
	)
	if err == nil {
		t.Fatal("expected error from failing fake pg_dump")
	}
	if strings.Contains(err.Error(), pgPass) {
		t.Fatalf("password leaked into returned error: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "[REDACTED]") || !strings.Contains(err.Error(), "sslmode=verify-full") {
		t.Fatalf("expected redacted password and preserved sslmode diagnostic, got %q", err.Error())
	}
}

func TestPGDumpPreservesSSLVarsAndOffsiteRestoreVerifiesViaPGRestore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake pg_dump/pg_restore script test")
	}

	tmp := t.TempDir()
	captureFile := filepath.Join(tmp, "captured-ssl.txt")
	fakeDump := filepath.Join(tmp, "fake-pg-dump")
	dumpScript := fmt.Sprintf(`#!/bin/sh
set -eu
{
  printf 'PGSSLROOTCERT=%%s\n' "${PGSSLROOTCERT:-}"
  printf 'PGSSLCERT=%%s\n' "${PGSSLCERT:-}"
  printf 'PGSSLKEY=%%s\n' "${PGSSLKEY:-}"
} > %q
for arg in "$@"; do
  case "$arg" in
    --file=*) printf 'PGDMP-custom-archive\n' > "${arg#--file=}" ;;
  esac
done
`, captureFile)
	if err := os.WriteFile(fakeDump, []byte(dumpScript), 0o755); err != nil {
		t.Fatal(err)
	}

	fakeRestore := filepath.Join(tmp, "fake-pg-restore")
	restoreScript := `#!/bin/sh
set -eu
if [ "$1" != "--list" ] || [ ! -s "$2" ]; then
  echo "invalid pg_restore args" >&2
  exit 2
fi
echo "; Archive created"
echo "1; 1259 16384 TABLE public queue_items"
`
	if err := os.WriteFile(fakeRestore, []byte(restoreScript), 0o755); err != nil {
		t.Fatal(err)
	}

	caPath, certPath, keyPath := writeTestTLSCerts(t, tmp)
	t.Setenv("PGSSLROOTCERT", caPath)
	t.Setenv("PGSSLCERT", certPath)
	t.Setenv("PGSSLKEY", keyPath)

	mgr, err := NewOffsiteManager(OffsiteConfig{
		Enabled:        true,
		Provider:       "local",
		Endpoint:       filepath.Join(tmp, "offsite"),
		Prefix:         "pg-backups",
		EncryptionKey:  "pg-master-key",
		RetentionCount: 3,
		StorageDriver:  "postgres",
		PostgresDSN:    "postgres://mr:pw@db.example:5432/mr?sslmode=verify-full",
		PGDumpBin:      fakeDump,
		PGRestoreBin:   fakeRestore,
	}, nil, tmp, "", nil)
	if err != nil {
		t.Fatalf("NewOffsiteManager: %v", err)
	}
	pushRes, err := mgr.Push(context.Background())
	if err != nil {
		t.Fatalf("Push: %v", err)
	}
	captured, err := os.ReadFile(captureFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PGSSLROOTCERT=" + caPath, "PGSSLCERT=" + certPath, "PGSSLKEY=" + keyPath} {
		if !strings.Contains(string(captured), want) {
			t.Fatalf("expected %q preserved in pg_dump env, got:\n%s", want, string(captured))
		}
	}

	// Verify-only AND staged restore must dispatch to pg_restore --list (not SQLite PRAGMA quick_check).
	verifyRes, err := mgr.Restore(context.Background(), pushRes.Key, true, "")
	if err != nil || !verifyRes.VerifiedOnly || verifyRes.QuickCheck != "ok" {
		t.Fatalf("Restore(verifyOnly=true) failed: res=%+v err=%v", verifyRes, err)
	}
	stageRes, err := mgr.Restore(context.Background(), pushRes.Key, false, "")
	if err != nil || stageRes.VerifiedOnly || !strings.HasSuffix(stageRes.RestoredTo, ".pgdump") {
		t.Fatalf("Restore(verifyOnly=false) failed: res=%+v err=%v", stageRes, err)
	}
}

func writeTestTLSCerts(t *testing.T, dir string) (caPath, certPath, keyPath string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "db.example"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		IsCA:                  true,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	caPath = filepath.Join(dir, "ca.pem")
	certPath = filepath.Join(dir, "client.pem")
	keyPath = filepath.Join(dir, "client.key")
	if err := os.WriteFile(caPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
	return caPath, certPath, keyPath
}
