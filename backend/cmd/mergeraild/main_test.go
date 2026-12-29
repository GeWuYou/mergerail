package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/config"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/realtime"
	"github.com/GeWuYou/mergerail/internal/resolver"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/gin-gonic/gin"
)

func TestBuildConflictResolver(t *testing.T) {
	caps := forge.DefaultCapabilities(forge.TypeGitLab)

	defaultRes := buildConflictResolver(config.Config{
		ForgeURL:    "https://gitlab.example.com/api/v4",
		ForgeToken:  "tok",
		GitCacheDir: t.TempDir(),
	}, caps, nil)
	if defaultRes.Name() != "noop" {
		t.Fatalf("expected noop resolver by default, got %q", defaultRes.Name())
	}

	optInFlag := buildConflictResolver(config.Config{
		ForgeURL:             "https://api.github.com",
		ForgeToken:           "tok",
		GitCacheDir:          t.TempDir(),
		AutoResolveLockfiles: true,
	}, forge.DefaultCapabilities(forge.TypeGitHub), nil)
	lr, ok := optInFlag.(*resolver.DeterministicLockfileResolver)
	if !ok || !lr.Enabled || lr.BaseURL != "https://github.com" {
		t.Fatalf("expected enabled lockfile resolver with normalized GitHub URL, got %T %+v", optInFlag, optInFlag)
	}

	explicitMode := buildConflictResolver(config.Config{
		ForgeURL:         "https://gitlab.example.com/api/v4",
		ForgeToken:       "tok",
		GitCacheDir:      t.TempDir(),
		ConflictResolver: "lockfile",
	}, caps, nil)
	lr, ok = explicitMode.(*resolver.DeterministicLockfileResolver)
	if !ok || !lr.Enabled || lr.BaseURL != "https://gitlab.example.com" || lr.GitAuthUsername != "oauth2" || lr.PRRefFormat != "refs/merge-requests/%d/head" {
		t.Fatalf("unexpected GitLab lockfile resolver wiring: %T %+v", explicitMode, explicitMode)
	}

	explicitNoop := buildConflictResolver(config.Config{
		ForgeURL:             "https://gitea.example.com",
		ForgeToken:           "tok",
		GitCacheDir:          t.TempDir(),
		ConflictResolver:     "noop",
		AutoResolveLockfiles: true,
	}, forge.DefaultCapabilities(forge.TypeGitea), nil)
	if explicitNoop.Name() != "noop" {
		t.Fatalf("expected explicit noop to override auto-resolve bool, got %q", explicitNoop.Name())
	}
}

func TestRunRestoreBackup(t *testing.T) {
	dir := t.TempDir()
	seedDB := filepath.Join(dir, "seed.db")
	targetDB := filepath.Join(dir, "live.db")
	backupDB := filepath.Join(dir, "mergerail-backup-test.db")

	ctx := context.Background()
	st, err := sqlite.Open(ctx, seedDB)
	if err != nil {
		t.Fatalf("sqlite.Open: %v", err)
	}
	if err := st.Backup(ctx, backupDB); err != nil {
		_ = st.Close()
		t.Fatalf("Backup: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	t.Setenv("MERGERAIL_SQLITE_PATH", targetDB)

	if code := runRestoreBackup(filepath.Join(dir, "missing.db")); code == 0 {
		t.Fatal("expected non-zero exit code for missing backup")
	}
	if code := runRestoreBackup(backupDB); code != 0 {
		t.Fatalf("expected exit code 0 for valid backup restore, got %d", code)
	}
	if _, err := os.Stat(targetDB); err != nil {
		t.Fatalf("expected restored target DB to exist, err=%v", err)
	}
}

func TestAssembleHTTPStrictForgeWebhookBindingAndTrustedProxies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { _ = auth.SetTrustedProxies([]string{"127.0.0.1", "::1"}) })

	ctx := context.Background()
	st := sqlite.OpenTest(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	rtBroker := realtime.NewBroker()
	defer rtBroker.Close()

	cfg := config.Config{
		HTTPAddr:            ":0",
		ForgeType:           forge.TypeGitHub,
		ForgeURL:            "https://api.github.com",
		ForgeToken:          "tok",
		WebhookSecret:       "github-webhook-secret",
		TrustedProxies:      []string{"10.20.0.0/16"},
		AccessTokenTTLMin:   15,
		RefreshTokenTTLDays: 7,
		SQLitePath:          filepath.Join(t.TempDir(), "test.db"),
		LogLevel:            "info",
		UpdateChannel:       "stable",
		UpdateExecutorMode:  "disabled",
	}

	pm, err := policy.NewManager(ctx, st, nil, nil)
	if err != nil {
		t.Fatalf("policy.NewManager: %v", err)
	}
	eng := scheduler.NewEngine(st, nil, pm, nil, logger)
	httpSrv, wh, pgFanout, err := assembleHTTP(ctx, cfg, st, pm, eng, nil, nil, nil, rtBroker, nil, nil, httpresponse.NewWriter(logger), logger)
	if err != nil {
		t.Fatalf("assembleHTTP: %v", err)
	}
	if pgFanout != nil {
		t.Fatalf("expected nil pgFanout for sqlite storage driver, got %+v", pgFanout)
	}
	defer func() { _ = wh.Shutdown(ctx) }()

	// 1. Strict GitHub binding accepts X-Hub-Signature-256 and rejects GitLab X-Gitlab-Token.
	body := []byte(`{"action":"opened","repository":{"full_name":"acme/app"},"sender":{"login":"alice"}}`)
	mac := hmac.New(sha256.New, []byte(cfg.WebhookSecret))
	mac.Write(body)
	ghSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	ghReq := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
	ghReq.Header.Set("X-GitHub-Event", "pull_request")
	ghReq.Header.Set("X-Hub-Signature-256", ghSig)
	ghRec := httptest.NewRecorder()
	httpSrv.Handler.ServeHTTP(ghRec, ghReq)
	if ghRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 for valid GitHub webhook, got %d", ghRec.Code)
	}

	glReq := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
	glReq.Header.Set("X-Gitlab-Event", "Merge Request Hook")
	glReq.Header.Set("X-Gitlab-Token", cfg.WebhookSecret)
	glRec := httptest.NewRecorder()
	httpSrv.Handler.ServeHTTP(glRec, glReq)
	if glRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for GitLab webhook against GitHub-bound handler, got %d", glRec.Code)
	}

	// 2. TrustedProxies wired into auth.IsRequestHTTPS controls HSTS on forwarded proto.
	trustedReq := httptest.NewRequest(http.MethodGet, "http://internal:8090/api/v1/health", nil)
	trustedReq.RemoteAddr = "10.20.1.5:1234"
	trustedReq.Header.Set("X-Forwarded-Proto", "https")
	trustedRec := httptest.NewRecorder()
	httpSrv.Handler.ServeHTTP(trustedRec, trustedReq)
	if trustedRec.Header().Get("Strict-Transport-Security") == "" {
		t.Fatal("expected HSTS header for trusted proxy with X-Forwarded-Proto=https")
	}

	untrustedReq := httptest.NewRequest(http.MethodGet, "http://internal:8090/api/v1/health", nil)
	untrustedReq.RemoteAddr = "198.51.100.5:1234"
	untrustedReq.Header.Set("X-Forwarded-Proto", "https")
	untrustedRec := httptest.NewRecorder()
	httpSrv.Handler.ServeHTTP(untrustedRec, untrustedReq)
	if untrustedRec.Header().Get("Strict-Transport-Security") != "" {
		t.Fatal("expected NO HSTS header for untrusted peer spoofing X-Forwarded-Proto=https")
	}
}
