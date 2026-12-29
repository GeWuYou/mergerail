package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/updater"
)

type blueGreenDockerMock struct {
	mu              sync.Mutex
	stateDir        string
	events          []string
	greenCreateBody map[string]any
	finalCreateBody map[string]any
	greenContainer  string
	stagingExists   bool
	stagingPerm     os.FileMode
}

func (m *blueGreenDockerMock) serveHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/version":
		_, _ = w.Write([]byte(`{"ApiVersion":"1.51"}`))
	case r.Method == http.MethodPost && r.URL.Path == "/v1.51/images/create":
		m.events = append(m.events, "pull")
		_, _ = w.Write([]byte(`{"status":"Pull complete"}` + "\n"))
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tag"):
		w.WriteHeader(http.StatusCreated)
	case r.Method == http.MethodGet && r.URL.Path == "/v1.51/containers/mergerail/json":
		_, _ = w.Write([]byte(`{
			"Id":"blue1234567890",
			"Name":"/mergerail",
			"Image":"sha256:oldblue",
			"Config":{"Image":"ghcr.io/gewuyou/mergerail@sha256:old","Env":["MERGERAIL_SQLITE_PATH=/data/mergerail.db","MERGERAIL_LOG_LEVEL=info"]},
			"HostConfig":{"PortBindings":{"8090/tcp":[{"HostIp":"127.0.0.1","HostPort":"8090"}]},"RestartPolicy":{"Name":"unless-stopped"}},
			"NetworkSettings":{"Networks":{"forge":{"Aliases":["mergerail","blue12345678"]}}}
		}`))
	case r.Method == http.MethodPost && r.URL.Path == "/v1.51/containers/create":
		m.handleCreate(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/start"):
		m.handleStart(w, r)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stop"):
		m.recordGreenOrBlue(r.URL.Path, "stop_green", "stop_blue")
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1.51/containers/"):
		m.recordGreenOrBlue(r.URL.Path, "remove_green", "remove_rollback")
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/rename"):
		m.events = append(m.events, "rename_blue")
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet && (r.URL.Path == "/v1.51/containers/json" || r.URL.Path == "/v1.51/images/json"):
		_, _ = w.Write([]byte(`[]`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (m *blueGreenDockerMock) handleCreate(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	w.WriteHeader(http.StatusCreated)
	if strings.Contains(name, "-green-") {
		m.greenContainer = name
		m.greenCreateBody = body
		m.events = append(m.events, "create_green")
		_, _ = w.Write([]byte(`{"Id":"green123"}`))
		return
	}
	m.finalCreateBody = body
	m.events = append(m.events, "create_final")
	_, _ = w.Write([]byte(`{"Id":"final123"}`))
}

func (m *blueGreenDockerMock) handleStart(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.URL.Path, "-green-") {
		m.events = append(m.events, "start_green")
		if fi, err := os.Stat(filepath.Join(m.stateDir, "staging-verify.db")); err == nil {
			m.stagingExists = true
			m.stagingPerm = fi.Mode().Perm()
		}
	} else {
		m.events = append(m.events, "start_final")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (m *blueGreenDockerMock) recordGreenOrBlue(p, greenEv, blueEv string) {
	if strings.Contains(p, "-green-") {
		m.events = append(m.events, greenEv)
		return
	}
	m.events = append(m.events, blueEv)
}

func TestExecutorBlueGreenHappyPathAndZeroCollision(t *testing.T) {
	dataDir := t.TempDir()
	stateDir := filepath.Join(dataDir, "update")
	backupPath := filepath.Join(dataDir, "mergerail-pre-v0.25.0.db")
	if err := os.WriteFile(backupPath, []byte("sqlite-snapshot-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}

	mock := &blueGreenDockerMock{stateDir: stateDir}
	dockerSrv := httptest.NewServer(http.HandlerFunc(mock.serveHTTP))
	defer dockerSrv.Close()

	var greenHealthHits, greenReadyHits atomic.Int32
	greenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/health":
			greenHealthHits.Add(1)
			_, _ = w.Write([]byte(`{"status":"ok","version":"v0.25.0"}`))
		case "/api/v1/ready":
			greenReadyHits.Add(1)
			_, _ = w.Write([]byte(`{"status":"ready","db_ok":true,"forge_ok":true,"preflight_only":true}`))
		}
	}))
	defer greenSrv.Close()

	var blueStopped atomic.Bool
	liveHealthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/ready" {
			_, _ = w.Write([]byte(`{"status":"ready"}`))
			return
		}
		if blueStopped.Swap(true) {
			_, _ = w.Write([]byte(`{"status":"ok","version":"v0.25.0"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok","version":"v0.24.0"}`))
	}))
	defer liveHealthSrv.Close()

	digest := "sha256:" + strings.Repeat("1", 64)
	exec := &Executor{
		docker:           NewDockerClientWithHTTP(dockerSrv.URL, dockerSrv.Client()),
		healthClient:     greenSrv.Client(),
		targetContainer:  "mergerail",
		allowedImage:     "ghcr.io/gewuyou/mergerail",
		defaultStrategy:  updater.StrategyBlueGreen,
		healthURL:        liveHealthSrv.URL + "/api/v1/health",
		stateDir:         stateDir,
		healthTimeout:    2 * time.Second,
		pollInterval:     15 * time.Millisecond,
		greenHealthURLFn: func(string) string { return greenSrv.URL + "/api/v1/health" },
		logger:           slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	res := exec.Execute(context.Background(), updater.ApplyPayload{
		OperationID:   "op-bg-12345678",
		FromVersion:   "v0.24.0",
		TargetVersion: "0.25.0",
		TargetTag:     "v0.25.0",
		ImageRef:      "ghcr.io/gewuyou/mergerail@" + digest,
		ImageDigest:   digest,
		BackupPath:    backupPath,
	})
	if res.State != updater.StateSucceeded || res.Strategy != updater.StrategyBlueGreen {
		t.Fatalf("expected succeeded blue_green update, got %+v", res)
	}
	assertBlueGreenInvariants(t, mock, stateDir, greenHealthHits.Load(), greenReadyHits.Load())
}

func assertBlueGreenInvariants(t *testing.T, mock *blueGreenDockerMock, stateDir string, healthHits, readyHits int32) {
	t.Helper()
	if healthHits == 0 || readyHits == 0 {
		t.Fatalf("expected green /health and /ready probes, got health=%d ready=%d", healthHits, readyHits)
	}
	if !strings.HasPrefix(mock.greenContainer, "mergerail-green-") || !mock.stagingExists {
		t.Fatalf("unexpected green staging state: container=%q stagingExists=%v", mock.greenContainer, mock.stagingExists)
	}
	if runtime.GOOS != "windows" && mock.stagingPerm != 0o600 {
		t.Fatalf("expected staging-verify.db mode 0600, got %#o", mock.stagingPerm)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "staging-verify.db")); !os.IsNotExist(err) {
		t.Fatalf("expected staging-verify.db cleaned up, stat err=%v", err)
	}
	if _, hasPorts := mock.greenCreateBody["HostConfig"].(map[string]any)["PortBindings"]; hasPorts {
		t.Fatal("Green container must strip HostConfig.PortBindings")
	}
	if _, hasPorts := mock.finalCreateBody["HostConfig"].(map[string]any)["PortBindings"]; !hasPorts {
		t.Fatal("Final container must preserve HostConfig.PortBindings")
	}
	greenEnvRaw, _ := json.Marshal(mock.greenCreateBody["Env"])
	if !strings.Contains(string(greenEnvRaw), "MERGERAIL_PREFLIGHT_ONLY=true") ||
		!strings.Contains(string(greenEnvRaw), "MERGERAIL_SQLITE_PATH="+filepath.Join(stateDir, "staging-verify.db")) {
		t.Fatalf("Green Env missing preflight/staging overrides: %s", string(greenEnvRaw))
	}
	idxRemoveGreen := slices.Index(mock.events, "remove_green")
	idxStopBlue := slices.Index(mock.events, "stop_blue")
	if idxRemoveGreen == -1 || idxStopBlue == -1 || idxRemoveGreen > idxStopBlue {
		t.Fatalf("expected Green cleanup before stopping Blue, events=%v", mock.events)
	}
}

func TestExecutorBlueGreenAbortsBeforeStoppingBlueOnGreenFailure(t *testing.T) {
	stateDir := t.TempDir()
	var blueStopped, greenRemoved atomic.Bool

	dockerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/version":
			_, _ = w.Write([]byte(`{"ApiVersion":"1.51"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1.51/images/create":
			_, _ = w.Write([]byte(`{"status":"ok"}` + "\n"))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tag"):
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodGet && r.URL.Path == "/v1.51/containers/mergerail/json":
			_, _ = w.Write([]byte(`{"Id":"blue123","Image":"sha256:old","Config":{"Image":"old"},"HostConfig":{"PortBindings":{"8090/tcp":[{"HostPort":"8090"}]}},"NetworkSettings":{"Networks":{}}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v1.51/containers/create":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"green-bad"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/start"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/stop"):
			if !strings.Contains(r.URL.Path, "-green-") {
				blueStopped.Store(true)
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "-green-"):
			greenRemoved.Store(true)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer dockerSrv.Close()

	badGreenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" {
			_, _ = w.Write([]byte(`{"status":"ok","version":"v0.25.0"}`))
			return
		}
		w.Header().Set("X-MergeRail-DB-OK", "false")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer badGreenSrv.Close()

	liveHealthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","version":"v0.24.0"}`))
	}))
	defer liveHealthSrv.Close()

	digest := "sha256:" + strings.Repeat("2", 64)
	exec := &Executor{
		docker:           NewDockerClientWithHTTP(dockerSrv.URL, dockerSrv.Client()),
		healthClient:     badGreenSrv.Client(),
		targetContainer:  "mergerail",
		allowedImage:     "ghcr.io/gewuyou/mergerail",
		defaultStrategy:  updater.StrategyBlueGreen,
		healthURL:        liveHealthSrv.URL + "/api/v1/health",
		stateDir:         stateDir,
		healthTimeout:    120 * time.Millisecond,
		pollInterval:     20 * time.Millisecond,
		greenHealthURLFn: func(string) string { return badGreenSrv.URL + "/api/v1/health" },
		logger:           slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	res := exec.Execute(context.Background(), updater.ApplyPayload{
		OperationID:   "op-bg-fail",
		FromVersion:   "v0.24.0",
		TargetVersion: "0.25.0",
		TargetTag:     "v0.25.0",
		ImageRef:      "ghcr.io/gewuyou/mergerail@" + digest,
		ImageDigest:   digest,
	})
	if res.State != updater.StateFailed || res.FailedStage != string(updater.StateStagingGreen) {
		t.Fatalf("expected StateFailed at staging_green, got %+v", res)
	}
	if blueStopped.Load() || !greenRemoved.Load() {
		t.Fatalf("expected 0ms downtime (blueStopped=%v) and green cleaned up (greenRemoved=%v)", blueStopped.Load(), greenRemoved.Load())
	}
}

type selfUpdateDockerMock struct {
	mu               sync.Mutex
	helperName       string
	helperCreateBody map[string]any
	helperStarted    bool
}

func (m *selfUpdateDockerMock) serveHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/version":
		_, _ = w.Write([]byte(`{"ApiVersion":"1.51"}`))
	case r.Method == http.MethodPost && r.URL.Path == "/v1.51/images/create":
		_, _ = w.Write([]byte(`{"status":"Pull complete"}` + "\n"))
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/tag"):
		w.WriteHeader(http.StatusCreated)
	case r.Method == http.MethodGet && r.URL.Path == "/v1.51/containers/mergerail-updater/json":
		_, _ = w.Write([]byte(`{
			"Id":"upd123456789",
			"Name":"/mergerail-updater",
			"Image":"sha256:oldupdater",
			"Config":{"Image":"ghcr.io/gewuyou/mergerail-updater:v0.24.0","Env":["MERGERAIL_UPDATER_TOKEN=secret"]},
			"HostConfig":{"Binds":["/var/run/docker.sock:/var/run/docker.sock"],"RestartPolicy":{"Name":"unless-stopped"}},
			"NetworkSettings":{"Networks":{"forge":{"Aliases":["mergerail-updater"]}}}
		}`))
	case r.Method == http.MethodPost && r.URL.Path == "/v1.51/containers/create":
		m.helperName = r.URL.Query().Get("name")
		_ = json.NewDecoder(r.Body).Decode(&m.helperCreateBody)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"Id":"helper123"}`))
	case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/start"):
		m.helperStarted = true
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestUpdaterSelfUpdateEndpointHelperSpawnAndReplaceFlow(t *testing.T) {
	token := "self-update-secret"
	digest := "sha256:" + strings.Repeat("a", 64)
	validRef := "ghcr.io/gewuyou/mergerail-updater@" + digest

	mock := &selfUpdateDockerMock{}
	dockerSrv := httptest.NewServer(http.HandlerFunc(mock.serveHTTP))
	defer dockerSrv.Close()

	stateDir := t.TempDir()
	exec := &Executor{
		docker:           NewDockerClientWithHTTP(dockerSrv.URL, dockerSrv.Client()),
		healthClient:     &http.Client{Timeout: time.Second},
		targetContainer:  "mergerail",
		allowedImage:     "ghcr.io/gewuyou/mergerail",
		selfContainer:    "mergerail-updater",
		allowedSelfImage: "ghcr.io/gewuyou/mergerail-updater",
		selfHealthURL:    "http://mergerail-updater:8091/health",
		stateDir:         stateDir,
		logger:           slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	mux := newUpdaterMux(token, exec)
	badPayload, _ := json.Marshal(updater.ApplyPayload{
		OperationID:   "op-self-bad",
		TargetVersion: "0.25.0",
		ImageRef:      "ghcr.io/evil/updater@" + digest,
		ImageDigest:   digest,
	})
	reqBadImg := httptest.NewRequest(http.MethodPost, "/apply-self", bytes.NewReader(badPayload))
	reqBadImg.Header.Set("Authorization", "Bearer "+token)
	reqBadImg.Header.Set("X-MergeRail-Signature", "sha256="+updater.SignPayload(badPayload, token))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, reqBadImg)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for disallowed self image, got %d", rec.Code)
	}

	reqBadSig := httptest.NewRequest(http.MethodPost, "/apply-self", bytes.NewReader(badPayload))
	reqBadSig.Header.Set("Authorization", "Bearer "+token)
	reqBadSig.Header.Set("X-MergeRail-Signature", "sha256=deadbeef")
	recSig := httptest.NewRecorder()
	mux.ServeHTTP(recSig, reqBadSig)
	if recSig.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for bad HMAC on /apply-self, got %d", recSig.Code)
	}

	st := exec.ExecuteSelfUpdate(context.Background(), updater.ApplyPayload{
		OperationID:   "op-self-1",
		FromVersion:   "v0.24.0",
		TargetVersion: "0.25.0",
		TargetTag:     "v0.25.0",
		ImageRef:      validRef,
		ImageDigest:   digest,
	})
	if st.State != updater.StateRecreating || !mock.helperStarted || !strings.HasPrefix(mock.helperName, "mergerail-updater-helper-") {
		t.Fatalf("unexpected helper launch: st=%+v started=%v name=%q", st, mock.helperStarted, mock.helperName)
	}
	rp := mock.helperCreateBody["HostConfig"].(map[string]any)["RestartPolicy"].(map[string]any)
	if rp["Name"] != "no" {
		t.Fatalf("expected helper RestartPolicy=no, got %v", rp)
	}
	ep, ok := mock.helperCreateBody["Entrypoint"].([]any)
	if !ok || len(ep) != 1 || ep[0] != "/updater" {
		t.Fatalf("expected helper Entrypoint=[/updater], got %#v", mock.helperCreateBody["Entrypoint"])
	}
	cmdSlice, ok := mock.helperCreateBody["Cmd"].([]any)
	if !ok || len(cmdSlice) == 0 || cmdSlice[0] != "--self-replace-target" {
		t.Fatalf("expected helper Cmd[0]==--self-replace-target, got %#v", mock.helperCreateBody["Cmd"])
	}
	cmdJSON, _ := json.Marshal(mock.helperCreateBody["Cmd"])
	for _, wantFlag := range []string{
		"--self-replace-target", "mergerail-updater",
		"--self-replace-image", validRef,
		"--self-replace-tag", "v0.25.0",
		"--self-replace-op", "op-self-1",
		"--self-replace-state-dir", stateDir,
		"--self-replace-health-url", "http://mergerail-updater:8091/health",
	} {
		if !strings.Contains(string(cmdJSON), wantFlag) {
			t.Fatalf("helper Cmd missing %q: %s", wantFlag, string(cmdJSON))
		}
	}
}

func TestRunSelfReplaceAndCleanupExitedHelpers(t *testing.T) {
	var removedRollback, removedHelper, skippedRunningHelper atomic.Bool
	dockerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/version":
			_, _ = w.Write([]byte(`{"ApiVersion":"1.51"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1.51/containers/mergerail-updater/json":
			_, _ = w.Write([]byte(`{"Id":"upd123","Image":"sha256:oldupd","Config":{"Image":"old"},"HostConfig":{},"NetworkSettings":{"Networks":{}}}`))
		case r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/stop") || strings.HasSuffix(r.URL.Path, "/rename") || strings.HasSuffix(r.URL.Path, "/start")):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/v1.51/containers/create":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"Id":"newupd"}`))
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "-rollback-"):
			removedRollback.Store(true)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "mergerail-updater-helper-100"):
			removedHelper.Store(true)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && strings.Contains(r.URL.Path, "mergerail-updater-helper-200"):
			skippedRunningHelper.Store(true)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/v1.51/containers/json":
			_, _ = w.Write([]byte(`[
				{"Id":"h1","Names":["/mergerail-updater-helper-100"],"State":"exited"},
				{"Id":"h2","Names":["/mergerail-updater-helper-200"],"State":"running"}
			]`))
		case r.Method == http.MethodGet && r.URL.Path == "/v1.51/images/json":
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer dockerSrv.Close()

	healthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","version":"v0.25.0"}`))
	}))
	defer healthSrv.Close()

	stateDir := t.TempDir()
	digest := "sha256:" + strings.Repeat("b", 64)
	dockerClient := NewDockerClientWithHTTP(dockerSrv.URL, dockerSrv.Client())
	res := runSelfReplace(context.Background(), dockerClient, healthSrv.Client(), selfReplaceOptions{
		TargetContainer:  "mergerail-updater",
		ImageRef:         "ghcr.io/gewuyou/mergerail-updater@" + digest,
		TargetTag:        "v0.25.0",
		TargetVersion:    "0.25.0",
		FromVersion:      "v0.24.0",
		OperationID:      "op-self-replace",
		StateDir:         stateDir,
		HealthURL:        healthSrv.URL + "/health",
		AllowedSelfImage: "ghcr.io/gewuyou/mergerail-updater",
		Cleanup:          true,
	}, 2*time.Second, 15*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if res.State != updater.StateSucceeded || res.Progress != 100 || !removedRollback.Load() {
		t.Fatalf("expected self-replace succeeded and rollback removed, got %+v removedRollback=%v", res, removedRollback.Load())
	}

	exec := &Executor{
		docker:        dockerClient,
		selfContainer: "mergerail-updater",
		logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	exec.cleanupExitedHelperContainers(context.Background())
	if !removedHelper.Load() || skippedRunningHelper.Load() {
		t.Fatalf("unexpected helper cleanup: removedExited=%v removedRunning=%v", removedHelper.Load(), skippedRunningHelper.Load())
	}
}
