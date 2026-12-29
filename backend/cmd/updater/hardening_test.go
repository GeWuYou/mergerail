package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/updater"
)

func TestNormalizeHealthAndReadyURLs(t *testing.T) {
	tests := []struct {
		name       string
		healthIn   string
		readyIn    string
		wantHealth string
		wantReady  string
		wantWarn   bool
	}{
		{
			name:       "api v1 ready rewritten and preserved",
			healthIn:   "http://mergerail:8090/api/v1/ready",
			readyIn:    "",
			wantHealth: "http://mergerail:8090/api/v1/health",
			wantReady:  "http://mergerail:8090/api/v1/ready",
			wantWarn:   true,
		},
		{
			name:       "short ready rewritten with explicit ready preserved",
			healthIn:   "http://mergerail:8090/ready",
			readyIn:    "http://mergerail:8090/custom-ready",
			wantHealth: "http://mergerail:8090/health",
			wantReady:  "http://mergerail:8090/custom-ready",
			wantWarn:   true,
		},
		{
			name:       "standard health unchanged",
			healthIn:   "http://mergerail:8090/api/v1/health",
			readyIn:    "",
			wantHealth: "http://mergerail:8090/api/v1/health",
			wantReady:  "",
			wantWarn:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotH, gotR, warn := normalizeHealthAndReadyURLs(tc.healthIn, tc.readyIn)
			if gotH != tc.wantHealth || gotR != tc.wantReady {
				t.Fatalf("got (%q, %q), want (%q, %q)", gotH, gotR, tc.wantHealth, tc.wantReady)
			}
			if (warn != "") != tc.wantWarn {
				t.Fatalf("warn=%q, wantWarn=%v", warn, tc.wantWarn)
			}
		})
	}
}

func TestParseHealthTimeout(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if got := parseHealthTimeout("", logger); got != 90*time.Second {
		t.Fatalf("default timeout = %s, want 90s", got)
	}
	if got := parseHealthTimeout("45s", logger); got != 45*time.Second {
		t.Fatalf("parsed timeout = %s, want 45s", got)
	}
	if got := parseHealthTimeout("5s", logger); got != 15*time.Second {
		t.Fatalf("clamped timeout = %s, want 15s", got)
	}
	if got := parseHealthTimeout("not-a-duration", logger); got != 90*time.Second {
		t.Fatalf("invalid fallback timeout = %s, want 90s", got)
	}
}

func TestExecutorPreflightFailsFastBeforeStopOnReadyOr404(t *testing.T) {
	for _, tc := range []struct {
		name       string
		statusCode int
		body       string
		wantSubstr string
	}{
		{
			name:       "ready contract mismatch",
			statusCode: http.StatusOK,
			body:       `{"status":"ready","db_ok":true,"forge_ok":true}`,
			wantSubstr: "/api/v1/health",
		},
		{
			name:       "not found health url",
			statusCode: http.StatusNotFound,
			body:       `not found`,
			wantSubstr: "HTTP 404",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stopCalled atomic.Bool
			dockerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/version":
					_, _ = w.Write([]byte(`{"ApiVersion":"1.51"}`))
				case r.URL.Path == "/v1.51/images/create":
					_, _ = w.Write([]byte(`{"status":"Pull complete"}` + "\n"))
				case strings.HasSuffix(r.URL.Path, "/tag"):
					w.WriteHeader(http.StatusCreated)
				case r.URL.Path == "/v1.51/containers/mergerail/json":
					_, _ = w.Write([]byte(`{"Id":"abc123456789","Config":{"Image":"old"},"HostConfig":{},"NetworkSettings":{"Networks":{}}}`))
				case strings.HasSuffix(r.URL.Path, "/stop"):
					stopCalled.Store(true)
					w.WriteHeader(http.StatusNoContent)
				default:
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer dockerSrv.Close()

			healthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer healthSrv.Close()

			digest := "sha256:" + strings.Repeat("a", 64)
			exec := &Executor{
				docker:          NewDockerClientWithHTTP(dockerSrv.URL, dockerSrv.Client()),
				healthClient:    healthSrv.Client(),
				targetContainer: "mergerail",
				allowedImage:    "ghcr.io/gewuyou/mergerail",
				defaultStrategy: updater.StrategyRecreate,
				healthURL:       healthSrv.URL + "/api/v1/health",
				stateDir:        t.TempDir(),
				logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
			}

			res := exec.Execute(context.Background(), updater.ApplyPayload{
				OperationID:   "op-preflight",
				FromVersion:   "v0.23.0",
				TargetVersion: "0.24.0",
				TargetTag:     "v0.24.0",
				ImageRef:      "ghcr.io/gewuyou/mergerail@" + digest,
				ImageDigest:   digest,
			})
			if stopCalled.Load() {
				t.Fatal("StopContainer must NOT be called when pre-flight health check fails")
			}
			if res.State != updater.StateFailed {
				t.Fatalf("expected StateFailed, got %+v", res)
			}
			if res.FailedStage != string(updater.StateRecreating) {
				t.Fatalf("expected FailedStage=recreating, got %q", res.FailedStage)
			}
			if res.Progress != 55 {
				t.Fatalf("expected preserved stage progress 55, got %d", res.Progress)
			}
			if !strings.Contains(res.Error, tc.wantSubstr) {
				t.Fatalf("expected error containing %q, got %q", tc.wantSubstr, res.Error)
			}
		})
	}
}

func TestExecutorProbeReadyDecouplesForgeOutage(t *testing.T) {
	// 503 with DB-OK=true and Forge-OK=false -> accepted without rollback.
	srvForgeDown := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/health":
			_, _ = w.Write([]byte(`{"status":"ok","version":"v0.24.0"}`))
		case "/api/v1/ready":
			w.Header().Set("X-MergeRail-DB-OK", "true")
			w.Header().Set("X-MergeRail-Forge-OK", "false")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"not_ready"}`))
		}
	}))
	defer srvForgeDown.Close()

	exec := &Executor{
		healthClient:  srvForgeDown.Client(),
		healthURL:     srvForgeDown.URL + "/api/v1/health",
		healthTimeout: time.Second,
		pollInterval:  10 * time.Millisecond,
		logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := exec.waitForHealthyVersion(context.Background(), "0.24.0"); err != nil {
		t.Fatalf("expected DB-ready + Forge-down 503 to be accepted, got %v", err)
	}

	// 503 with DB-OK=false -> still fails so rollback happens.
	srvDBDown := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/health":
			_, _ = w.Write([]byte(`{"status":"ok","version":"v0.24.0"}`))
		case "/api/v1/ready":
			w.Header().Set("X-MergeRail-DB-OK", "false")
			w.Header().Set("X-MergeRail-Forge-OK", "true")
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srvDBDown.Close()

	execDBDown := &Executor{
		healthClient:  srvDBDown.Client(),
		healthURL:     srvDBDown.URL + "/api/v1/health",
		healthTimeout: 80 * time.Millisecond,
		pollInterval:  15 * time.Millisecond,
		logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if err := execDBDown.waitForHealthyVersion(context.Background(), "0.24.0"); err == nil {
		t.Fatal("expected DB-down 503 to fail verification")
	}
}

func TestBuildCreatePayloadNetworkModeMacAndLabels(t *testing.T) {
	// 1. Host / none / container: modes skip NetworkingConfig and extraNets.
	for _, mode := range []string{"host", "none", "container:other"} {
		inspect := ContainerInspect{
			ID:         "1111222233334444",
			Config:     map[string]any{"Image": "old"},
			HostConfig: map[string]any{"NetworkMode": mode},
		}
		inspect.NetworkSettings.Networks = map[string]EndpointConfig{
			"bridge": {Aliases: []string{"mergerail"}},
		}
		body, extras := buildCreatePayload(inspect, "new@sha256:abc")
		if _, hasNet := body["NetworkingConfig"]; hasNet || len(extras) != 0 {
			t.Fatalf("NetworkMode=%q must skip NetworkingConfig/extras, got body=%v extras=%v", mode, body["NetworkingConfig"], extras)
		}
	}

	// 2. Named NetworkMode is selected as primary; MacAddress & OCI labels stripped without mutating inspect.
	origLabels := map[string]any{
		"com.docker.compose.service":        "mergerail",
		"org.opencontainers.image.title":    "stale-title",
		"org.opencontainers.image.revision": "old-sha",
	}
	inspect := ContainerInspect{
		ID: "1111222233334444",
		Config: map[string]any{
			"Hostname":   "111122223333",
			"MacAddress": "02:42:ac:11:00:02",
			"Labels":     origLabels,
		},
		HostConfig: map[string]any{"NetworkMode": "z_primary"},
	}
	inspect.NetworkSettings.Networks = map[string]EndpointConfig{
		"a_extra":   {Aliases: []string{"extra-alias"}},
		"z_primary": {Aliases: []string{"mergerail", "111122223333"}},
	}

	body, extras := buildCreatePayload(inspect, "new@sha256:def")
	if _, hasMac := body["MacAddress"]; hasMac {
		t.Fatal("expected deprecated MacAddress to be stripped")
	}
	labels, ok := body["Labels"].(map[string]any)
	if !ok {
		t.Fatalf("expected cleaned Labels map, got %T", body["Labels"])
	}
	if labels["com.docker.compose.service"] != "mergerail" {
		t.Fatalf("expected compose label preserved, got %v", labels)
	}
	if _, hasOCI := labels["org.opencontainers.image.title"]; hasOCI {
		t.Fatalf("expected stale OCI label stripped, got %v", labels)
	}
	if _, mutated := origLabels["org.opencontainers.image.title"]; !mutated {
		t.Fatal("buildCreatePayload must not mutate inspect.Config Labels in place")
	}

	netCfg := body["NetworkingConfig"].(map[string]any)
	eps := netCfg["EndpointsConfig"].(map[string]EndpointConfig)
	if _, hasPrimary := eps["z_primary"]; !hasPrimary {
		t.Fatalf("expected z_primary as primary network, got %v", eps)
	}
	if len(extras) != 1 || extras[0].name != "a_extra" {
		t.Fatalf("expected a_extra in extras, got %+v", extras)
	}
}

func TestExecutorRollbackPreservesStageProgressFailedStageAndFileMode(t *testing.T) {
	dockerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/version":
			_, _ = w.Write([]byte(`{"ApiVersion":"1.51"}`))
		case r.URL.Path == "/v1.51/images/create":
			_, _ = w.Write([]byte(`{"status":"ok"}` + "\n"))
		case strings.HasSuffix(r.URL.Path, "/tag"):
			w.WriteHeader(http.StatusCreated)
		case r.URL.Path == "/v1.51/containers/mergerail/json":
			_, _ = w.Write([]byte(`{"Id":"abc123456789","Config":{"Image":"old"},"HostConfig":{},"NetworkSettings":{"Networks":{}}}`))
		case strings.HasSuffix(r.URL.Path, "/stop"), strings.HasSuffix(r.URL.Path, "/rename"), strings.HasSuffix(r.URL.Path, "/start"):
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/v1.51/containers/create":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"badnew"}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer dockerSrv.Close()

	badHealth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badHealth.Close()

	stateDir := t.TempDir()
	digest := "sha256:" + strings.Repeat("7", 64)
	exec := &Executor{
		docker:          NewDockerClientWithHTTP(dockerSrv.URL, dockerSrv.Client()),
		healthClient:    badHealth.Client(),
		targetContainer: "mergerail",
		allowedImage:    "ghcr.io/gewuyou/mergerail",
		defaultStrategy: updater.StrategyRecreate,
		healthURL:       badHealth.URL,
		stateDir:        stateDir,
		healthTimeout:   100 * time.Millisecond,
		pollInterval:    20 * time.Millisecond,
		logger:          slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	res := exec.Execute(context.Background(), updater.ApplyPayload{
		OperationID:   "op-rb-stage",
		FromVersion:   "v0.23.0",
		TargetVersion: "0.24.0",
		TargetTag:     "v0.24.0",
		ImageRef:      "ghcr.io/gewuyou/mergerail@" + digest,
		ImageDigest:   digest,
	})
	if res.State != updater.StateRolledBack {
		t.Fatalf("expected rolled_back, got %+v", res)
	}
	if res.FailedStage != string(updater.StateVerifying) {
		t.Fatalf("expected FailedStage=verifying, got %q", res.FailedStage)
	}
	if res.Progress != 80 {
		t.Fatalf("expected preserved verifying progress=80 (not 100), got %d", res.Progress)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(stateDir, "status.json"))
		if err != nil {
			t.Fatalf("stat status.json: %v", err)
		}
		if fi.Mode().Perm() != 0o640 {
			t.Fatalf("expected status.json mode 0640, got %#o", fi.Mode().Perm())
		}
	}
}

func TestResolveTargetDBPathPrefersSQLitePathAndFallsBackToDBPath(t *testing.T) {
	exec := &Executor{stateDir: "/data/updater"}

	got := exec.resolveTargetDBPath(ContainerInspect{
		Config: map[string]any{
			"Env": []any{
				"MERGERAIL_DB_PATH=/legacy/old.db",
				"MERGERAIL_SQLITE_PATH=/custom/mergerail.db",
			},
		},
	})
	if got != "/custom/mergerail.db" {
		t.Fatalf("expected MERGERAIL_SQLITE_PATH to take precedence, got %q", got)
	}

	fallback := exec.resolveTargetDBPath(ContainerInspect{
		Config: map[string]any{
			"Env": []string{"MERGERAIL_DB_PATH=/legacy/old.db"},
		},
	})
	if fallback != "/legacy/old.db" {
		t.Fatalf("expected fallback to MERGERAIL_DB_PATH, got %q", fallback)
	}
}
