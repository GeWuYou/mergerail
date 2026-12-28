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
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type stubBackupStore struct {
	calledPath string
}

func (s *stubBackupStore) Backup(_ context.Context, destPath string) error {
	s.calledPath = destPath
	if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
		return err
	}
	return os.WriteFile(destPath, []byte("sqlite-backup"), 0o600)
}

func newTestReleaseFixtureServer(t *testing.T, digest string) *httptest.Server {
	t.Helper()
	manifest := ReleaseManifest{
		SchemaVersion: 1,
		Version:       "0.2.0",
		ReleaseTag:    "v0.2.0",
		Channel:       "stable",
	}
	manifest.Images.Server = ManifestImage{
		Image:     "ghcr.io/gewuyou/mergerail",
		Tag:       "v0.2.0",
		Digest:    digest,
		Reference: "ghcr.io/gewuyou/mergerail@" + digest,
	}
	manifestBytes, _ := json.Marshal(manifest)
	sum := sha256.Sum256(manifestBytes)
	shaText := hex.EncodeToString(sum[:]) + "  release-manifest.json\n"

	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/GeWuYou/mergerail/releases":
			rels := []githubRelease{
				{
					TagName:     "v0.3.0-beta.1",
					Prerelease:  true,
					Body:        "beta",
					PublishedAt: time.Now().UTC(),
				},
				{
					TagName:     "v0.2.0",
					Prerelease:  false,
					HTMLURL:     "https://github.com/GeWuYou/mergerail/releases/tag/v0.2.0",
					Body:        "## What's Changed\n- Aruhaia-grade UI redesign",
					PublishedAt: time.Now().UTC(),
					Assets: []githubAsset{
						{Name: manifestAssetName, BrowserDownloadURL: ghSrv.URL + "/assets/release-manifest.json"},
						{Name: manifestShaAssetName, BrowserDownloadURL: ghSrv.URL + "/assets/release-manifest.json.sha256"},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(rels)
		case "/assets/release-manifest.json":
			_, _ = w.Write(manifestBytes)
		case "/assets/release-manifest.json.sha256":
			_, _ = w.Write([]byte(shaText))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	return ghSrv
}

func assertCleanupPolicyPropagation(t *testing.T, svc *Service, receivedPayload *ApplyPayload) {
	t.Helper()
	ctx := context.Background()
	if err := svc.WriteStatus(OperationStatus{State: StateIdle}); err != nil {
		t.Fatalf("reset status: %v", err)
	}

	svc.ApplyRuntimeConfig(true, "stable", false)
	if svc.GetInfo(ctx, 0).CleanupOldArtifacts {
		t.Fatal("expected CleanupOldArtifacts=false after ApplyRuntimeConfig")
	}
	if _, err := svc.Apply(ctx, ApplyRequest{TargetVersion: "0.2.0"}, 0); err != nil {
		t.Fatalf("apply with runtime cleanup=false: %v", err)
	}
	if receivedPayload.CleanupOldArtifacts == nil || *receivedPayload.CleanupOldArtifacts {
		t.Fatalf("expected payload cleanup_old_artifacts=false from runtime config, got %+v", receivedPayload.CleanupOldArtifacts)
	}

	if err := svc.WriteStatus(OperationStatus{State: StateIdle}); err != nil {
		t.Fatalf("reset status: %v", err)
	}

	overrideTrue := true
	if _, err := svc.Apply(ctx, ApplyRequest{TargetVersion: "0.2.0", CleanupOldArtifacts: &overrideTrue}, 0); err != nil {
		t.Fatalf("apply with per-request cleanup override=true: %v", err)
	}
	if receivedPayload.CleanupOldArtifacts == nil || !*receivedPayload.CleanupOldArtifacts {
		t.Fatalf("expected per-request override cleanup_old_artifacts=true, got %+v", receivedPayload.CleanupOldArtifacts)
	}
}

func TestUpdaterDiscoveryVerificationAndApply(t *testing.T) {
	digest := "sha256:" + strings.Repeat("a", 64)
	ghSrv := newTestReleaseFixtureServer(t, digest)
	defer ghSrv.Close()

	var receivedSig string
	var receivedAuth string
	var receivedPayload ApplyPayload
	execSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/health" {
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "v0.1.0"})
			return
		}
		receivedAuth = r.Header.Get("Authorization")
		receivedSig = r.Header.Get("X-MergeRail-Signature")
		raw, _ := io.ReadAll(r.Body)
		if "sha256="+SignPayload(raw, "shared-secret") != receivedSig {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.Unmarshal(raw, &receivedPayload)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer execSrv.Close()

	tmpDir := t.TempDir()
	bStore := &stubBackupStore{}
	svc := NewService(Options{
		Build: BuildInfo{
			Version:   "v0.1.0",
			GitCommit: "abc1234",
			BuildTime: "2026-12-19T00:00:00Z",
		},
		CheckEnabled:  true,
		Repo:          "GeWuYou/mergerail",
		Channel:       "stable",
		GitHubAPIBase: ghSrv.URL,
		ExecutorURL:   execSrv.URL,
		ExecutorToken: "shared-secret",
		ExecutorMode:  "sidecar",
		StateDir:      filepath.Join(tmpDir, "update"),
		BackupDir:     filepath.Join(tmpDir, "backups"),
		Store:         bStore,
	})

	ctx := context.Background()
	info := svc.GetInfo(ctx, 1)
	if !info.UpdateAvailable || info.LatestVersion != "0.2.0" || !info.ManifestVerified || !info.CanApply || !info.CleanupOldArtifacts {
		t.Fatalf("unexpected update info: %+v", info)
	}

	// Busy queue rejected unless forced.
	if _, err := svc.Apply(ctx, ApplyRequest{TargetVersion: "0.2.0"}, 1); !errors.Is(err, ErrQueueBusy) {
		t.Fatalf("expected ErrQueueBusy, got %v", err)
	}

	// Forced apply succeeds, runs SQLite backup, and dispatches HMAC-signed payload.
	op, err := svc.Apply(ctx, ApplyRequest{TargetVersion: "0.2.0", ForceWhenBusy: true}, 1)
	if err != nil {
		t.Fatalf("apply update: %v", err)
	}
	if op.State != StatePulling || op.TargetVersion != "0.2.0" {
		t.Fatalf("unexpected operation status: %+v", op)
	}
	if bStore.calledPath == "" {
		t.Fatal("expected pre-update sqlite backup to run")
	}
	if receivedAuth != "Bearer shared-secret" || receivedPayload.ImageDigest != digest {
		t.Fatalf("executor received unexpected payload: auth=%q payload=%+v", receivedAuth, receivedPayload)
	}
	if receivedPayload.CleanupOldArtifacts == nil || !*receivedPayload.CleanupOldArtifacts {
		t.Fatalf("expected default cleanup_old_artifacts=true in payload, got %+v", receivedPayload.CleanupOldArtifacts)
	}

	assertCleanupPolicyPropagation(t, svc, &receivedPayload)
}

func TestUpdaterTamperedManifestRejected(t *testing.T) {
	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/GeWuYou/mergerail/releases":
			_ = json.NewEncoder(w).Encode([]githubRelease{
				{
					TagName: "v0.2.0",
					Assets: []githubAsset{
						{Name: manifestAssetName, BrowserDownloadURL: ghSrv.URL + "/m"},
						{Name: manifestShaAssetName, BrowserDownloadURL: ghSrv.URL + "/s"},
					},
				},
			})
		case "/m":
			_, _ = w.Write([]byte(`{"schema_version":1}`))
		case "/s":
			_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  release-manifest.json\n"))
		}
	}))
	defer ghSrv.Close()

	svc := NewService(Options{
		Build:         BuildInfo{Version: "v0.1.0"},
		CheckEnabled:  true,
		GitHubAPIBase: ghSrv.URL,
		ExecutorURL:   "http://updater:8091/apply",
		ExecutorMode:  "sidecar",
		StateDir:      t.TempDir(),
	})
	info := svc.GetInfo(context.Background(), 0)
	if info.ManifestVerified || info.CanApply {
		t.Fatalf("tampered manifest must not verify: %+v", info)
	}
}

func TestUpdaterStatusChangeAndUpdateAvailableCallbacks(t *testing.T) {
	digest := "sha256:" + strings.Repeat("b", 64)
	manifest := ReleaseManifest{
		SchemaVersion: 1,
		Version:       "0.2.0",
		ReleaseTag:    "v0.2.0",
		Channel:       "stable",
	}
	manifest.Images.Server = ManifestImage{
		Image:     "ghcr.io/gewuyou/mergerail",
		Tag:       "v0.2.0",
		Digest:    digest,
		Reference: "ghcr.io/gewuyou/mergerail@" + digest,
	}
	manifestBytes, _ := json.Marshal(manifest)
	sum := sha256.Sum256(manifestBytes)
	shaText := hex.EncodeToString(sum[:]) + "  release-manifest.json\n"

	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/GeWuYou/mergerail/releases":
			_ = json.NewEncoder(w).Encode([]githubRelease{
				{
					TagName: "v0.2.0",
					HTMLURL: "https://github.com/GeWuYou/mergerail/releases/tag/v0.2.0",
					Assets: []githubAsset{
						{Name: manifestAssetName, BrowserDownloadURL: ghSrv.URL + "/m"},
						{Name: manifestShaAssetName, BrowserDownloadURL: ghSrv.URL + "/s"},
					},
				},
			})
		case "/m":
			_, _ = w.Write(manifestBytes)
		case "/s":
			_, _ = w.Write([]byte(shaText))
		}
	}))
	defer ghSrv.Close()

	execSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/health" {
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "v0.1.0"})
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer execSrv.Close()

	statusChanges := 0
	updateAvailable := 0
	svc := NewService(Options{
		Build:         BuildInfo{Version: "v0.1.0"},
		CheckEnabled:  true,
		GitHubAPIBase: ghSrv.URL,
		ExecutorURL:   execSrv.URL,
		ExecutorMode:  "sidecar",
		StateDir:      t.TempDir(),
		CheckCooldown: time.Hour,
	}).WithStatusChangeCallback(func() {
		statusChanges++
	}).WithUpdateAvailableCallback(func(_, _, _ string) {
		updateAvailable++
	})

	ctx := context.Background()
	svc.ForceCheck(ctx, 0)
	if statusChanges != 1 || updateAvailable != 1 {
		t.Fatalf("after first ForceCheck: statusChanges=%d updateAvailable=%d, want 1, 1", statusChanges, updateAvailable)
	}
	// Second ForceCheck within cooldown must not trigger status change.
	svc.ForceCheck(ctx, 0)
	if statusChanges != 1 {
		t.Fatalf("cooldown ForceCheck should not fire statusChanges, got %d", statusChanges)
	}

	if _, err := svc.Apply(ctx, ApplyRequest{TargetVersion: "0.2.0"}, 0); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if statusChanges < 3 {
		t.Fatalf("expected Apply to fire statusChanges for BackingUp + Pulling, got %d", statusChanges)
	}
}

func TestWriteStatusConcurrentRace(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "update")
	svc := NewService(Options{
		Build:    BuildInfo{Version: "v0.12.0"},
		StateDir: stateDir,
	})

	var wg sync.WaitGroup
	errCh := make(chan error, 16*15)
	for g := range 16 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 15 {
				st := OperationStatus{
					OperationID:   "op-race",
					State:         StatePulling,
					Progress:      (id + i) % 100,
					FromVersion:   "v0.12.0",
					TargetVersion: "v0.13.0",
					Message:       "concurrent write",
				}
				if err := svc.WriteStatus(st); err != nil {
					errCh <- err
					return
				}
				_ = svc.ReadStatus()
			}
		}(g)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatalf("concurrent WriteStatus failed: %v", err)
	}

	got := svc.ReadStatus()
	if got.OperationID != "op-race" || got.State != StatePulling {
		t.Fatalf("unexpected final status after concurrent writes: %+v", got)
	}
	matches, err := filepath.Glob(filepath.Join(stateDir, "status.json.*.tmp"))
	if err != nil {
		t.Fatalf("glob temp files: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected zero leftover temp status files, got %v", matches)
	}
}

func TestExecutorSidecarVersionProbeCacheAndDrift(t *testing.T) {
	var hits atomic.Int32
	sidecarVer := "v0.10.0"
	var verMu sync.Mutex
	sidecarSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		verMu.Lock()
		v := sidecarVer
		verMu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": v})
	}))
	defer sidecarSrv.Close()

	svc := NewService(Options{
		Build:        BuildInfo{Version: "v0.12.0"},
		CheckEnabled: false,
		ExecutorMode: "sidecar",
		ExecutorURL:  sidecarSrv.URL + "/apply",
		StateDir:     t.TempDir(),
	})

	info1 := svc.GetInfo(context.Background(), 0)
	if info1.ExecutorVersion != "v0.10.0" || !info1.ExecutorUpdateRecommended {
		t.Fatalf("expected sidecar drift recommended for v0.10.0 < v0.12.0, got %+v", info1)
	}
	// Second immediate call must use 60s in-memory cache without re-probing.
	info2 := svc.GetInfo(context.Background(), 0)
	if info2.ExecutorVersion != "v0.10.0" || !info2.ExecutorUpdateRecommended {
		t.Fatalf("expected cached sidecar drift info, got %+v", info2)
	}
	if gotHits := hits.Load(); gotHits != 1 {
		t.Fatalf("expected exactly 1 /health probe within cache TTL, got %d", gotHits)
	}

	// Matching version clears update recommendation after cache expiry.
	verMu.Lock()
	sidecarVer = "v0.12.0"
	verMu.Unlock()
	svc.mu.Lock()
	svc.execHealth.checkedAt = time.Now().UTC().Add(-2 * time.Minute)
	svc.mu.Unlock()

	info3 := svc.GetInfo(context.Background(), 0)
	if info3.ExecutorVersion != "v0.12.0" || info3.ExecutorUpdateRecommended {
		t.Fatalf("expected no drift recommendation when versions match, got %+v", info3)
	}
	if gotHits := hits.Load(); gotHits != 2 {
		t.Fatalf("expected 2nd /health probe after cache expiry, got %d", gotHits)
	}
}

func TestUpdaterSidecarUnhealthyDisablesCanApply(t *testing.T) {
	digest := "sha256:" + strings.Repeat("c", 64)
	ghSrv := newTestReleaseFixtureServer(t, digest)
	defer ghSrv.Close()

	var healthy atomic.Bool
	sidecarSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		if !healthy.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "v0.1.0"})
	}))
	defer sidecarSrv.Close()

	svc := NewService(Options{
		Build:         BuildInfo{Version: "v0.1.0"},
		CheckEnabled:  true,
		GitHubAPIBase: ghSrv.URL,
		ExecutorMode:  "sidecar",
		ExecutorURL:   sidecarSrv.URL + "/apply",
		StateDir:      t.TempDir(),
	})

	info := svc.GetInfo(context.Background(), 0)
	if !info.UpdateAvailable || !info.ManifestVerified {
		t.Fatalf("expected verified update available, got %+v", info)
	}
	if info.CanApply {
		t.Fatalf("expected CanApply=false when sidecar /health fails, got %+v", info)
	}
	if info.ExecutorError == "" || info.CheckError == "" {
		t.Fatalf("expected clear reason in ExecutorError and CheckError, got exec=%q check=%q", info.ExecutorError, info.CheckError)
	}

	// Once sidecar recovers and cache expires, CanApply becomes true again.
	healthy.Store(true)
	svc.mu.Lock()
	svc.execHealth.checkedAt = time.Now().UTC().Add(-time.Minute)
	svc.mu.Unlock()

	info2 := svc.GetInfo(context.Background(), 0)
	if !info2.CanApply || info2.ExecutorError != "" || info2.CheckError != "" {
		t.Fatalf("expected CanApply=true and cleared error after sidecar recovery, got %+v", info2)
	}
}

func makeSignedManifestFixture(tag, channel, publishedAt, digest string) ([]byte, string) {
	manifest := ReleaseManifest{
		SchemaVersion: 1,
		Version:       strings.TrimPrefix(tag, "v"),
		ReleaseTag:    tag,
		Channel:       channel,
		PublishedAt:   publishedAt,
	}
	manifest.Images.Server = ManifestImage{
		Image:     "ghcr.io/gewuyou/mergerail",
		Tag:       tag,
		Digest:    digest,
		Reference: "ghcr.io/gewuyou/mergerail@" + digest,
	}
	raw, _ := json.Marshal(manifest)
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]) + "  release-manifest.json\n"
}

func newTestWebFallbackServer(
	t *testing.T,
	stableManifest []byte,
	stableSha string,
	betaManifest []byte,
	betaSha string,
	leakedAuth *atomic.Bool,
) *httptest.Server {
	t.Helper()
	var webSrv *httptest.Server
	webSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" && leakedAuth != nil {
			leakedAuth.Store(true)
		}
		switch r.URL.Path {
		case "/GeWuYou/mergerail/releases/latest":
			http.Redirect(w, r, webSrv.URL+"/GeWuYou/mergerail/releases/tag/v0.14.0", http.StatusFound)
		case "/GeWuYou/mergerail/releases.atom":
			w.Header().Set("Content-Type", "application/atom+xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <entry>
    <id>tag:github.com,2008:Repository/1/v0.15.0-beta.1</id>
    <updated>2026-12-28T12:00:00Z</updated>
    <link rel="alternate" type="text/html" href="` + webSrv.URL + `/GeWuYou/mergerail/releases/tag/v0.15.0-beta.1"/>
    <title>v0.15.0-beta.1</title>
  </entry>
  <entry>
    <id>tag:github.com,2008:Repository/1/v0.14.0</id>
    <updated>2026-12-28T10:30:00Z</updated>
    <link rel="alternate" type="text/html" href="` + webSrv.URL + `/GeWuYou/mergerail/releases/tag/v0.14.0"/>
    <title>v0.14.0</title>
  </entry>
</feed>`))
		case "/GeWuYou/mergerail/releases/download/v0.14.0/release-manifest.json":
			_, _ = w.Write(stableManifest)
		case "/GeWuYou/mergerail/releases/download/v0.14.0/release-manifest.json.sha256":
			_, _ = w.Write([]byte(stableSha))
		case "/GeWuYou/mergerail/releases/download/v0.15.0-beta.1/release-manifest.json":
			_, _ = w.Write(betaManifest)
		case "/GeWuYou/mergerail/releases/download/v0.15.0-beta.1/release-manifest.json.sha256":
			_, _ = w.Write([]byte(betaSha))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(webSrv.Close)
	return webSrv
}

func TestUpdaterAPIRateLimitFallbackStableAndBeta(t *testing.T) {
	stableDigest := "sha256:" + strings.Repeat("d", 64)
	betaDigest := "sha256:" + strings.Repeat("e", 64)
	stablePublished := "2026-12-28T10:30:00Z"
	stableManifest, stableSha := makeSignedManifestFixture("v0.14.0", "stable", stablePublished, stableDigest)
	betaManifest, betaSha := makeSignedManifestFixture("v0.15.0-beta.1", "beta", "2026-12-28T12:00:00Z", betaDigest)

	var apiStatus atomic.Int32
	apiStatus.Store(http.StatusForbidden)
	rateLimitedAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(int(apiStatus.Load()))
		_, _ = w.Write([]byte(`{"message":"API rate limit exceeded"}`))
	}))
	defer rateLimitedAPI.Close()

	var leakedAuth atomic.Bool
	webSrv := newTestWebFallbackServer(t, stableManifest, stableSha, betaManifest, betaSha, &leakedAuth)

	execSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "v0.13.0"})
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer execSrv.Close()

	svc := NewService(Options{
		Build:         BuildInfo{Version: "v0.13.0"},
		CheckEnabled:  true,
		Channel:       "stable",
		GitHubToken:   "secret-api-token",
		GitHubAPIBase: rateLimitedAPI.URL,
		GitHubWebBase: webSrv.URL,
		ExecutorMode:  "sidecar",
		ExecutorURL:   execSrv.URL + "/apply",
		StateDir:      t.TempDir(),
	})

	info := svc.GetInfo(context.Background(), 0)
	if info.CheckError != "" || !info.UpdateAvailable || info.LatestTag != "v0.14.0" || info.LatestVersion != "0.14.0" {
		t.Fatalf("unexpected stable fallback version info: %+v", info)
	}
	if !info.ManifestVerified || info.ImageDigest != stableDigest || info.ImageRef != "ghcr.io/gewuyou/mergerail@"+stableDigest || !info.CanApply {
		t.Fatalf("expected verified manifest and imageRef/imageDigest on stable fallback, got %+v", info)
	}
	if info.PublishedAt == nil || info.PublishedAt.Format(time.RFC3339) != stablePublished {
		t.Fatalf("expected PublishedAt=%s from verified manifest, got %v", stablePublished, info.PublishedAt)
	}

	// Switch to beta channel with HTTP 429 rate-limit response -> falls back to releases.atom.
	apiStatus.Store(http.StatusTooManyRequests)
	svc.ApplyRuntimeConfig(true, "beta")
	betaInfo := svc.GetInfo(context.Background(), 0)
	if betaInfo.CheckError != "" || !betaInfo.UpdateAvailable || betaInfo.LatestTag != "v0.15.0-beta.1" {
		t.Fatalf("unexpected beta fallback version info: %+v", betaInfo)
	}
	if !betaInfo.ManifestVerified || betaInfo.ImageDigest != betaDigest || betaInfo.ImageRef != "ghcr.io/gewuyou/mergerail@"+betaDigest {
		t.Fatalf("expected verified manifest on beta fallback, got %+v", betaInfo)
	}
	if leakedAuth.Load() {
		t.Fatal("GitHubToken must never be sent to GitHubWebBase during web fallback or manifest downloads")
	}
}

func TestUpdaterChannelAndStaleStatusReset(t *testing.T) {
	// 1. "prerelease" channel normalizes to "beta" in NewService.
	svcBeta := NewService(Options{
		Build:   BuildInfo{Version: "v0.23.0"},
		Channel: "prerelease",
	})
	if svcBeta.GetInfo(context.Background(), 0).Channel != "beta" {
		t.Fatalf("expected prerelease normalized to beta, got %q", svcBeta.GetInfo(context.Background(), 0).Channel)
	}

	// 2. ReadStatus resets rolled_back/failed when upgraded manually or older than 24h.
	stateDir := t.TempDir()
	svc := NewService(Options{
		Build:    BuildInfo{Version: "v0.24.0"},
		StateDir: stateDir,
	})
	if err := svc.WriteStatus(OperationStatus{
		OperationID:   "op-old-rb",
		State:         StateRolledBack,
		Progress:      80,
		FailedStage:   "verifying",
		FromVersion:   "v0.23.0",
		TargetVersion: "0.24.0",
		UpdatedAt:     time.Now().UTC(),
	}); err != nil {
		t.Fatalf("WriteStatus: %v", err)
	}
	if got := svc.ReadStatus(); got.State != StateIdle {
		t.Fatalf("expected StateIdle after manual upgrade from v0.23.0 -> v0.24.0, got %+v", got)
	}

	if err := svc.WriteStatus(OperationStatus{
		OperationID:   "op-stale-fail",
		State:         StateFailed,
		Progress:      55,
		FailedStage:   "recreating",
		FromVersion:   "v0.24.0",
		TargetVersion: "0.25.0",
		UpdatedAt:     time.Now().UTC().Add(-25 * time.Hour),
	}); err != nil {
		t.Fatalf("WriteStatus stale: %v", err)
	}
	if got := svc.ReadStatus(); got.State != StateIdle {
		t.Fatalf("expected StateIdle for >24h failed status, got %+v", got)
	}
}

func TestUpdaterApplyRaceAndSidecarErrorMapping(t *testing.T) {
	// Apply writes pulling(25) BEFORE dispatch (no backward overwrite) and maps 409 / 503 properly.
	digest := "sha256:" + strings.Repeat("1", 64)
	ghSrv := newTestReleaseFixtureServer(t, digest)
	defer ghSrv.Close()

	var execMode atomic.Int32 // 0=advance-status-202, 1=409, 2=503
	execStateDir := filepath.Join(t.TempDir(), "update")
	execSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok", "version": "v0.1.0"})
			return
		}
		switch execMode.Load() {
		case 0:
			// Simulate sidecar advancing status.json to recreating(55) before returning 202.
			_ = writeStatusAtomically(execStateDir, OperationStatus{
				OperationID:   "op-sidecar-fast",
				State:         StateRecreating,
				Progress:      55,
				FromVersion:   "v0.1.0",
				TargetVersion: "0.2.0",
				Message:       "Recreating container",
				UpdatedAt:     time.Now().UTC(),
			})
			w.WriteHeader(http.StatusAccepted)
		case 1:
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte("update already in progress"))
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("sidecar down"))
		}
	}))
	defer execSrv.Close()

	svcApply := NewService(Options{
		Build:         BuildInfo{Version: "v0.1.0"},
		CheckEnabled:  true,
		GitHubAPIBase: ghSrv.URL,
		ExecutorURL:   execSrv.URL + "/apply",
		ExecutorMode:  "sidecar",
		StateDir:      execStateDir,
	})
	info := svcApply.GetInfo(context.Background(), 0)
	if !info.ExecutorUpdateRecommended {
		t.Fatalf("expected ExecutorUpdateRecommended=true when executor v0.1.0 < latest 0.2.0, got %+v", info)
	}

	if _, err := svcApply.Apply(context.Background(), ApplyRequest{TargetVersion: "0.2.0"}, 0); err != nil {
		t.Fatalf("Apply fast sidecar: %v", err)
	}
	persisted := svcApply.ReadStatus()
	if persisted.State != StateRecreating || persisted.Progress != 55 {
		t.Fatalf("Apply must not overwrite sidecar's newer recreating(55) status backwards, got %+v", persisted)
	}

	// Reset to idle and verify 409 -> ErrUpdateInProgress + preserved stage progress & FailedStage.
	_ = svcApply.WriteStatus(OperationStatus{State: StateIdle})
	execMode.Store(1)
	if _, err := svcApply.Apply(context.Background(), ApplyRequest{TargetVersion: "0.2.0"}, 0); !errors.Is(err, ErrUpdateInProgress) {
		t.Fatalf("expected ErrUpdateInProgress on sidecar 409, got %v", err)
	}
	failedSt := svcApply.ReadStatus()
	if failedSt.State != StateFailed || failedSt.FailedStage != string(StatePulling) || failedSt.Progress != 25 {
		t.Fatalf("expected StateFailed with FailedStage=pulling and Progress=25, got %+v", failedSt)
	}

	// Verify 503 -> ErrExecutorUnavailable.
	_ = svcApply.WriteStatus(OperationStatus{State: StateIdle})
	execMode.Store(2)
	if _, err := svcApply.Apply(context.Background(), ApplyRequest{TargetVersion: "0.2.0"}, 0); !errors.Is(err, ErrExecutorUnavailable) {
		t.Fatalf("expected ErrExecutorUnavailable on sidecar 503, got %v", err)
	}
}
