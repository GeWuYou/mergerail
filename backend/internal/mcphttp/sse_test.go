package mcphttp_test

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/mcphttp"
	"github.com/GeWuYou/mergerail/internal/mcpserver"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/realtime"
	"github.com/GeWuYou/mergerail/internal/router"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/gin-gonic/gin"
)

func TestMCPGetSSEStreamDeliversResourceUpdates(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	fc := stubForge{}
	pm, err := policy.NewManager(ctx, st, fc, nil)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := scheduler.NewEngine(st, fc, pm, nil, logger)
	broker := realtime.NewBroker()
	defer broker.Close()

	authSvc, err := auth.NewService(ctx, st, auth.Options{
		AdminToken: "admin-secret",
		PublicURL:  "https://mq.example.com",
		ForgeURL:   "http://gitea:3000",
	})
	if err != nil {
		t.Fatal(err)
	}
	apiSrv := handler.NewServer("v1.0.0-test", "http://gitea:3000", "admin-secret", st, pm, eng, nil).
		WithAuthService(authSvc).
		WithRealtimeBroker(broker)
	mcpSrv := mcpserver.New(handler.NewMCPBackend(apiSrv), "v1.0.0-test")
	mcpHandler := mcphttp.NewHandler(mcpSrv, authSvc, logger).WithRealtimeBroker(broker)

	engine := router.New(apiSrv, nil, httpresponse.NewWriter(logger), router.Options{
		MCPHandler: mcpHandler,
	})
	srv := httptest.NewServer(engine)
	defer srv.Close()

	reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, srv.URL+"/mcp", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer admin-secret")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("GET /mcp SSE failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected 200 text/event-stream, got %d ct=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	scanner := bufio.NewScanner(resp.Body)
	if !scanner.Scan() || !strings.Contains(scanner.Text(), "connected") {
		t.Fatalf("expected initial : connected comment, got %q err=%v", scanner.Text(), scanner.Err())
	}

	broker.Publish(realtime.TopicQueues)
	foundNotif := false
	for scanner.Scan() {
		line := scanner.Text()
		if strings.Contains(line, `"notifications/resources/updated"`) && strings.Contains(line, `"mergerail://queues"`) {
			foundNotif = true
			cancel()
			break
		}
	}
	if !foundNotif {
		t.Fatal("expected notifications/resources/updated for mergerail://queues on GET /mcp SSE stream")
	}
}
