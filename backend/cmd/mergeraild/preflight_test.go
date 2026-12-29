package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPreflightOnlyMuxAndStore(t *testing.T) {
	t.Setenv("MERGERAIL_PREFLIGHT_ONLY", "true")
	if !isPreflightOnlyEnv() {
		t.Fatal("expected MERGERAIL_PREFLIGHT_ONLY=true to enable preflight mode")
	}

	dbPath := filepath.Join(t.TempDir(), "preflight.db")
	st, err := openPreflightStore(context.Background(), preflightConfig{
		StorageDriver: "sqlite",
		SQLitePath:    dbPath,
	})
	if err != nil {
		t.Fatalf("openPreflightStore: %v", err)
	}
	mux := newPreflightMux(st, "v0.25.0-preflight")

	recHealth := httptest.NewRecorder()
	mux.ServeHTTP(recHealth, httptest.NewRequest(http.MethodGet, "/api/v1/health", nil))
	if recHealth.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/health, got %d", recHealth.Code)
	}
	var healthBody map[string]any
	if err := json.Unmarshal(recHealth.Body.Bytes(), &healthBody); err != nil {
		t.Fatal(err)
	}
	if healthBody["status"] != "ok" || healthBody["version"] != "v0.25.0-preflight" {
		t.Fatalf("unexpected health body: %+v", healthBody)
	}

	recReady := httptest.NewRecorder()
	mux.ServeHTTP(recReady, httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil))
	if recReady.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/ready, got %d (%s)", recReady.Code, recReady.Body.String())
	}
	if recReady.Header().Get("X-MergeRail-DB-OK") != "true" {
		t.Fatalf("expected X-MergeRail-DB-OK=true, got %q", recReady.Header().Get("X-MergeRail-DB-OK"))
	}
	var readyBody map[string]any
	if err := json.Unmarshal(recReady.Body.Bytes(), &readyBody); err != nil {
		t.Fatal(err)
	}
	if readyBody["status"] != "ready" || readyBody["preflight_only"] != true {
		t.Fatalf("unexpected ready body: %+v", readyBody)
	}

	// Closing DB causes /api/v1/ready to report 503 with X-MergeRail-DB-OK=false.
	_ = st.Close()
	recDown := httptest.NewRecorder()
	mux.ServeHTTP(recDown, httptest.NewRequest(http.MethodGet, "/api/v1/ready", nil))
	if recDown.Code != http.StatusServiceUnavailable || recDown.Header().Get("X-MergeRail-DB-OK") != "false" {
		t.Fatalf("expected 503 with DB-OK=false after store close, got %d header=%q", recDown.Code, recDown.Header().Get("X-MergeRail-DB-OK"))
	}
}
