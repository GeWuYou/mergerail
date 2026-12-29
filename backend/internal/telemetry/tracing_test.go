package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestW3CTraceparentRoundTrip(t *testing.T) {
	raw := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	sc, ok := ParseTraceparent(raw)
	if !ok {
		t.Fatalf("expected valid traceparent")
	}
	if sc.TraceID != "4bf92f3577b34da6a3ce929d0e0e4736" || sc.SpanID != "00f067aa0ba902b7" || !sc.IsSampled() {
		t.Fatalf("unexpected parsed span context: %+v", sc)
	}
	if got := sc.FormatTraceparent(); got != raw {
		t.Fatalf("formatted %q != %q", got, raw)
	}
	if _, ok := ParseTraceparent("00-00000000000000000000000000000000-00f067aa0ba902b7-01"); ok {
		t.Fatal("zero trace id must be rejected")
	}
}

func TestTracerOTLPHTTPAndMiddlewarePropagation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var mu sync.Mutex
	var received []otlpExportRequest
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req otlpExportRequest
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("invalid OTLP JSON: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		received = append(received, req)
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer collector.Close()

	var upstreamTraceparent string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamTraceparent = r.Header.Get(HeaderTraceparent)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	tracer := NewTracer(Config{
		Enabled:     true,
		Endpoint:    collector.URL,
		ServiceName: "mergerail-test",
		SampleRate:  1.0,
		Protocol:    "otlphttp",
	})

	wrappedClient := WrapHTTPClient(&http.Client{Timeout: 3 * time.Second}, tracer, "forge-gitea")
	r := gin.New()
	r.Use(GinMiddleware(tracer))
	r.GET("/api/v1/ping", func(c *gin.Context) {
		req, _ := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, upstream.URL+"/api/v1/version", nil)
		resp, err := wrappedClient.Do(req)
		if err != nil {
			c.Status(http.StatusBadGateway)
			return
		}
		_ = resp.Body.Close()
		c.Status(http.StatusOK)
	})

	inParent := "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	req := httptest.NewRequest(http.MethodGet, "/api/v1/ping", nil)
	req.Header.Set(HeaderTraceparent, inParent)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(upstreamTraceparent, "4bf92f3577b34da6a3ce929d0e0e4736") {
		t.Fatalf("expected W3C trace ID propagated to upstream forge call, got %q", upstreamTraceparent)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := tracer.Shutdown(ctx); err != nil {
		t.Fatalf("tracer shutdown failed: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	totalSpans := 0
	for _, batch := range received {
		for _, rs := range batch.ResourceSpans {
			for _, ss := range rs.ScopeSpans {
				totalSpans += len(ss.Spans)
			}
		}
	}
	if totalSpans < 2 {
		t.Fatalf("expected at least 2 exported spans (server + forge client), got %d", totalSpans)
	}
}

func TestTracerStdoutExporter(t *testing.T) {
	var buf bytes.Buffer
	tracer := NewTracer(Config{
		Enabled:     true,
		ServiceName: "mergerail-stdout",
		SampleRate:  1.0,
		Protocol:    "stdout",
		Stdout:      &buf,
	})
	_, sp := tracer.Start(context.Background(), "scheduler.tick", SpanKindInternal, StringAttr("repo", "org/app"))
	sp.SetOK()
	sp.End()
	if err := tracer.Shutdown(context.Background()); err != nil {
		t.Fatalf("shutdown failed: %v", err)
	}
	if !strings.Contains(buf.String(), "scheduler.tick") || !strings.Contains(buf.String(), "mergerail-stdout") {
		t.Fatalf("expected stdout OTLP JSON span, got %q", buf.String())
	}
}

func TestTracerConcurrentEndAndShutdownNoPanic(t *testing.T) {
	tracer := NewTracer(Config{
		Enabled:     true,
		ServiceName: "mergerail-race",
		SampleRate:  1.0,
		Protocol:    "stdout",
		Stdout:      io.Discard,
	})

	var wg sync.WaitGroup
	for range 64 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				_, sp := tracer.Start(context.Background(), "work", SpanKindInternal)
				sp.End()
			}
		}()
	}
	time.Sleep(2 * time.Millisecond)
	if err := tracer.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	// Ending spans strictly after Shutdown must also never panic.
	_, postSpan := tracer.Start(context.Background(), "after-shutdown", SpanKindInternal)
	postSpan.End()
	wg.Wait()
}

func TestTracerSampleRateUniformityAndWrapHTTPClientTimeout(t *testing.T) {
	sampled := 0
	const trials = 1000
	for range trials {
		id := newHexID(16)
		if shouldSample(id, 0.1) {
			sampled++
		}
	}
	if sampled == 0 || sampled > 300 {
		t.Fatalf("expected ~10%% sampling over %d trials with sample_rate=0.1, got %d", trials, sampled)
	}

	tracer := NewTracer(Config{
		Enabled:    true,
		SampleRate: 1.0,
		Protocol:   "stdout",
		Stdout:     io.Discard,
	})
	defer func() { _ = tracer.Shutdown(context.Background()) }()
	wrapped := WrapHTTPClient(nil, tracer, "forge-github")
	if wrapped == nil || wrapped.Timeout <= 0 {
		t.Fatalf("expected WrapHTTPClient(nil, ...) to configure positive Timeout, got %+v", wrapped)
	}
}
