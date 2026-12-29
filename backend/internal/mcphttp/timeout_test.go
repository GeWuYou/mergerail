package mcphttp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/mcphttp"
	"github.com/GeWuYou/mergerail/internal/mcpserver"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/gin-gonic/gin"
)

type slowMCPBackend struct {
	mcpserver.Backend
	delay time.Duration
}

func (b slowMCPBackend) CreateSystemBackup(ctx context.Context) (generated.SystemBackupResponse, error) {
	select {
	case <-time.After(b.delay):
		return generated.SystemBackupResponse{Filename: "slow-backup.db", SizeBytes: 4096}, nil
	case <-ctx.Done():
		return generated.SystemBackupResponse{}, ctx.Err()
	}
}

func (b slowMCPBackend) CreateDiagnosticsBundle(ctx context.Context, _ generated.DiagnosticsBundleRequest) (generated.DiagnosticsBundleResponse, error) {
	select {
	case <-time.After(b.delay):
		return generated.DiagnosticsBundleResponse{Version: "v1.10.0", Window: "7d", Redacted: true}, nil
	case <-ctx.Done():
		return generated.DiagnosticsBundleResponse{}, ctx.Err()
	}
}

func (b slowMCPBackend) SimulatePolicy(ctx context.Context, req generated.PolicySimulateRequest) (generated.PolicySimulationResponse, error) {
	select {
	case <-time.After(b.delay):
		return generated.PolicySimulationResponse{RepoFullName: req.Repo, BaseBranch: "main"}, nil
	case <-ctx.Done():
		return generated.PolicySimulationResponse{}, ctx.Err()
	}
}

func TestMCPHTTPLongRunningToolsExtendWriteDeadline(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	authSvc, err := auth.NewService(ctx, st, auth.Options{
		AdminToken: "admin-secret",
		PublicURL:  "https://mq.example.com",
		ForgeURL:   "http://gitea:3000",
	})
	if err != nil {
		t.Fatalf("auth service: %v", err)
	}

	mcpSrv := mcpserver.New(slowMCPBackend{delay: 160 * time.Millisecond}, "v1.10.0-test")
	mcpHandler := mcphttp.NewHandler(mcpSrv, authSvc, logger)
	engine := gin.New()
	mcpHandler.RegisterRoutes(engine)

	// Server WriteTimeout (60ms) is deliberately shorter than backend work (160ms).
	ts := httptest.NewUnstartedServer(engine)
	ts.Config.WriteTimeout = 60 * time.Millisecond
	ts.Start()
	defer ts.Close()

	calls := []struct {
		name string
		body string
		want string
	}{
		{
			name: "mq_backup_database",
			body: `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"mq_backup_database","arguments":{}}}`,
			want: "slow-backup.db",
		},
		{
			name: "mq_create_diagnostics_bundle",
			body: `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"mq_create_diagnostics_bundle","arguments":{"window":"7d"}}}`,
			want: "v1.10.0",
		},
		{
			name: "mq_simulate_policy",
			body: `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"mq_simulate_policy","arguments":{"repo":"acme/app"}}}`,
			want: "acme/app",
		},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/mcp", bytes.NewBufferString(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer admin-secret")
			req.Header.Set("Content-Type", "application/json")

			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatalf("POST /mcp for %s failed (write deadline not extended?): %v", tc.name, err)
			}
			defer func() { _ = resp.Body.Close() }()
			raw, _ := io.ReadAll(resp.Body)
			if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), tc.want) {
				t.Fatalf("%s expected 200 containing %q, got %d body=%s", tc.name, tc.want, resp.StatusCode, string(raw))
			}
			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("invalid JSON response: %v", err)
			}
		})
	}
}
