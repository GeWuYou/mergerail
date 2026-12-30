package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestUpdaterManifestServer(t *testing.T, srvDigest, updDigest string) *httptest.Server {
	t.Helper()
	manifestBytes, _ := json.Marshal(map[string]any{
		"schema_version": 1,
		"version":        "0.25.0",
		"release_tag":    "v0.25.0",
		"channel":        "stable",
		"images": map[string]any{
			"server": map[string]any{
				"image":     "ghcr.io/gewuyou/mergerail",
				"tag":       "v0.25.0",
				"digest":    srvDigest,
				"reference": "ghcr.io/gewuyou/mergerail@" + srvDigest,
			},
			"updater": map[string]any{
				"image":     "ghcr.io/gewuyou/mergerail-updater",
				"tag":       "v0.25.0",
				"digest":    updDigest,
				"reference": "ghcr.io/gewuyou/mergerail-updater@" + updDigest,
			},
		},
	})
	manifestSum := sha256.Sum256(manifestBytes)
	manifestSha := hex.EncodeToString(manifestSum[:]) + "  release-manifest.json\n"

	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/GeWuYou/mergerail/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"tag_name": "v0.25.0",
				"html_url": "https://github.com/GeWuYou/mergerail/releases/tag/v0.25.0",
				"assets": []map[string]any{
					{"name": manifestAssetName, "browser_download_url": ghSrv.URL + "/assets/manifest.json"},
					{"name": manifestShaAssetName, "browser_download_url": ghSrv.URL + "/assets/manifest.sha256"},
				},
			}})
		case "/assets/manifest.json":
			_, _ = w.Write(manifestBytes)
		case "/assets/manifest.sha256":
			_, _ = w.Write([]byte(manifestSha))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ghSrv.Close)
	return ghSrv
}

func TestDiscoveryParsesUpdaterManifestAndApplySelfUpdate(t *testing.T) {
	srvDigest := "sha256:" + strings.Repeat("1", 64)
	updDigest := "sha256:" + strings.Repeat("2", 64)
	ghSrv := newTestUpdaterManifestServer(t, srvDigest, updDigest)

	token := "exec-secret-token"
	var gotApplySelfPayload ApplyPayload
	var gotApplyStrategy string
	execSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = w.Write([]byte(`{"status":"ok","version":"v0.30.0","capabilities":["apply","apply_self","blue_green"],"self_update_supported":true}`))
		case "/apply":
			var p ApplyPayload
			_ = json.NewDecoder(r.Body).Decode(&p)
			gotApplyStrategy = p.Strategy
			w.WriteHeader(http.StatusAccepted)
		case "/apply-self":
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("X-MergeRail-Signature") != "sha256="+SignPayload(body, token) {
				http.Error(w, "bad sig", http.StatusUnauthorized)
				return
			}
			_ = json.Unmarshal(body, &gotApplySelfPayload)
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	defer execSrv.Close()

	svc := NewService(Options{
		Build:         BuildInfo{Version: "v0.24.0"},
		CheckEnabled:  true,
		GitHubAPIBase: ghSrv.URL,
		ExecutorURL:   execSrv.URL + "/apply",
		ExecutorToken: token,
		ExecutorMode:  "sidecar",
		StateDir:      t.TempDir(),
		HTTPClient:    execSrv.Client(),
	})

	info := svc.GetInfo(context.Background(), 0)
	if !info.ManifestVerified || !info.UpdaterManifestVerified || info.UpdaterImageRef != "ghcr.io/gewuyou/mergerail-updater@"+updDigest {
		t.Fatalf("expected verified server & updater manifests: %+v", info)
	}
	if _, err := svc.Apply(context.Background(), ApplyRequest{Strategy: "invalid"}, 0); !errors.Is(err, ErrInvalidStrategy) {
		t.Fatalf("expected ErrInvalidStrategy, got %v", err)
	}

	op, err := svc.ApplyUpdaterSelfUpdate(context.Background(), ApplyUpdaterRequest{})
	if err != nil || op.TargetVersion != "0.25.0" || gotApplySelfPayload.ImageRef != info.UpdaterImageRef {
		t.Fatalf("unexpected ApplyUpdaterSelfUpdate: op=%+v payload=%+v err=%v", op, gotApplySelfPayload, err)
	}

	_ = svc.WriteStatus(OperationStatus{State: StateIdle, FromVersion: "v0.24.0"})
	opSrv, err := svc.Apply(context.Background(), ApplyRequest{}, 0)
	if err != nil || opSrv.Strategy != StrategyBlueGreen || gotApplyStrategy != StrategyBlueGreen {
		t.Fatalf("expected default blue_green strategy, op=%+v strategy=%q err=%v", opSrv, gotApplyStrategy, err)
	}
}

func TestSidecarSelfUpdateCapabilityGatingAnd404Mapping(t *testing.T) {
	srvDigest := "sha256:" + strings.Repeat("1", 64)
	updDigest := "sha256:" + strings.Repeat("2", 64)
	ghSrv := newTestUpdaterManifestServer(t, srvDigest, updDigest)

	t.Run("legacy v0.29.0 sidecar blocks before mutating status.json", func(t *testing.T) {
		applySelfCalls := 0
		execSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/health":
				_, _ = w.Write([]byte(`{"status":"ok","version":"v0.29.0"}`))
			case "/apply-self":
				applySelfCalls++
				http.NotFound(w, r)
			default:
				http.NotFound(w, r)
			}
		}))
		defer execSrv.Close()

		stateDir := t.TempDir()
		svc := NewService(Options{
			Build:         BuildInfo{Version: "v0.30.0"},
			CheckEnabled:  true,
			GitHubAPIBase: ghSrv.URL,
			ExecutorURL:   execSrv.URL + "/apply",
			ExecutorToken: "secret",
			ExecutorMode:  "sidecar",
			StateDir:      stateDir,
			HTTPClient:    execSrv.Client(),
		})
		info := svc.GetInfo(context.Background(), 0)
		if info.ExecutorSelfUpdateSupported {
			t.Fatalf("expected v0.29.0 sidecar to report ExecutorSelfUpdateSupported=false, got %+v", info)
		}
		if _, err := svc.ApplyUpdaterSelfUpdate(context.Background(), ApplyUpdaterRequest{}); !errors.Is(err, ErrExecutorSelfUpdateUnsupported) {
			t.Fatalf("expected ErrExecutorSelfUpdateUnsupported, got %v", err)
		}
		if applySelfCalls != 0 {
			t.Fatalf("expected 0 /apply-self calls when pre-flight rejects legacy sidecar, got %d", applySelfCalls)
		}
		if st := svc.ReadStatus(); st.State != StateIdle {
			t.Fatalf("expected status.json to stay idle, got %+v", st)
		}
	})

	t.Run("v0.30.0 sidecar without capabilities infers support and maps unexpected 404 cleanly", func(t *testing.T) {
		execSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/health":
				_, _ = w.Write([]byte(`{"status":"ok","version":"v0.30.0"}`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer execSrv.Close()

		svc := NewService(Options{
			Build:         BuildInfo{Version: "v0.30.0"},
			CheckEnabled:  true,
			GitHubAPIBase: ghSrv.URL,
			ExecutorURL:   execSrv.URL + "/apply",
			ExecutorToken: "secret",
			ExecutorMode:  "sidecar",
			StateDir:      t.TempDir(),
			HTTPClient:    execSrv.Client(),
		})
		info := svc.GetInfo(context.Background(), 0)
		if !info.ExecutorSelfUpdateSupported {
			t.Fatalf("expected v0.30.0 sidecar to infer ExecutorSelfUpdateSupported=true")
		}
		if _, err := svc.ApplyUpdaterSelfUpdate(context.Background(), ApplyUpdaterRequest{}); !errors.Is(err, ErrExecutorSelfUpdateUnsupported) {
			t.Fatalf("expected HTTP 404 on /apply-self to map to ErrExecutorSelfUpdateUnsupported, got %v", err)
		}
	})
}
