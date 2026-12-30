package updater

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	executorHealthProbeTimeout  = 2 * time.Second
	executorHealthCacheTTL      = 60 * time.Second
	executorUnhealthyCacheTTL   = 10 * time.Second
	minSelfUpdateUpdaterVersion = "0.30.0"
)

type cachedExecutorHealth struct {
	checkedAt           time.Time
	healthy             bool
	version             string
	selfUpdateSupported bool
	reason              string
}

func writeStatusAtomically(stateDir string, st OperationStatus) error {
	if strings.TrimSpace(stateDir) == "" {
		return nil
	}
	if err := os.MkdirAll(stateDir, 0o750); err != nil {
		return fmt.Errorf("create update state dir: %w", err)
	}
	if st.UpdatedAt.IsZero() {
		st.UpdatedAt = time.Now().UTC()
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmpFile, err := os.CreateTemp(stateDir, "status.json.*.tmp")
	if err != nil {
		return fmt.Errorf("create temp update status: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmpFile.Chmod(0o640); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp update status: %w", err)
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp update status: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temp update status: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp update status: %w", err)
	}
	finalPath := filepath.Join(stateDir, "status.json")
	if err := os.Rename(tmpPath, finalPath); err != nil {
		return fmt.Errorf("commit update status: %w", err)
	}
	cleanupTmp = false
	return nil
}

func deriveExecutorHealthURL(executorURL string) string {
	raw := strings.TrimSpace(executorURL)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	trimmedPath := strings.TrimRight(u.Path, "/")
	if strings.HasSuffix(trimmedPath, "/apply") {
		u.Path = strings.TrimSuffix(trimmedPath, "/apply") + "/health"
	} else {
		u.Path = trimmedPath + "/health"
	}
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func isExecutorHealthCacheFresh(cached *cachedExecutorHealth) bool {
	if cached == nil {
		return false
	}
	ttl := executorHealthCacheTTL
	if !cached.healthy {
		ttl = executorUnhealthyCacheTTL
	}
	return time.Since(cached.checkedAt) < ttl
}

func inferExecutorSelfUpdateSupport(version string, explicit *bool, capabilities []string) bool {
	if explicit != nil {
		return *explicit
	}
	if len(capabilities) > 0 {
		return slices.Contains(capabilities, "apply_self")
	}
	cur, okCur := ParseSemVer(version)
	minVer, okMin := ParseSemVer(minSelfUpdateUpdaterVersion)
	if !okCur || !okMin {
		return false
	}
	return Compare(cur, minVer) >= 0
}

func (s *Service) cachedOrProbeExecutorHealth(ctx context.Context) (healthy bool, version string, selfUpdateSupported bool, reason string) {
	if s.opts.ExecutorMode != "sidecar" || strings.TrimSpace(s.opts.ExecutorURL) == "" {
		return true, "", false, ""
	}
	s.mu.RLock()
	cached := s.execHealth
	s.mu.RUnlock()
	if isExecutorHealthCacheFresh(cached) {
		return cached.healthy, cached.version, cached.selfUpdateSupported, cached.reason
	}

	s.execProbeMu.Lock()
	defer s.execProbeMu.Unlock()

	s.mu.RLock()
	cached = s.execHealth
	s.mu.RUnlock()
	if isExecutorHealthCacheFresh(cached) {
		return cached.healthy, cached.version, cached.selfUpdateSupported, cached.reason
	}

	ok, ver, supportsSelfUpdate, errReason := s.probeExecutorHealth(ctx)
	s.mu.Lock()
	s.execHealth = &cachedExecutorHealth{
		checkedAt:           time.Now().UTC(),
		healthy:             ok,
		version:             ver,
		selfUpdateSupported: supportsSelfUpdate,
		reason:              errReason,
	}
	s.mu.Unlock()
	return ok, ver, supportsSelfUpdate, errReason
}

func (s *Service) probeExecutorHealth(ctx context.Context) (bool, string, bool, string) {
	healthURL := deriveExecutorHealthURL(s.opts.ExecutorURL)
	if healthURL == "" {
		return false, "", false, "updater sidecar health URL is invalid"
	}
	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, executorHealthProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, healthURL, nil)
	if err != nil {
		return false, "", false, fmt.Sprintf("updater sidecar health probe request failed: %v", err)
	}
	resp, err := s.opts.HTTPClient.Do(req)
	if err != nil {
		return false, "", false, fmt.Sprintf("updater sidecar unreachable: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false, "", false, fmt.Sprintf("updater sidecar health probe returned HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Status              string   `json:"status"`
		Version             string   `json:"version"`
		Capabilities        []string `json:"capabilities"`
		SelfUpdateSupported *bool    `json:"self_update_supported"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&payload); err != nil {
		return false, "", false, fmt.Sprintf("updater sidecar health response invalid: %v", err)
	}
	if payload.Status != "" && !strings.EqualFold(payload.Status, "ok") {
		return false, "", false, fmt.Sprintf("updater sidecar reported unhealthy status %q", payload.Status)
	}
	ver := strings.TrimSpace(payload.Version)
	return true, ver, inferExecutorSelfUpdateSupport(ver, payload.SelfUpdateSupported, payload.Capabilities), ""
}

func (s *Service) dispatchPayloadToURL(ctx context.Context, targetURL string, payload ApplyPayload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create executor request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if tok := strings.TrimSpace(s.opts.ExecutorToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("X-MergeRail-Signature", "sha256="+SignPayload(body, tok))
	}
	resp, err := s.opts.HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: contact update executor: %w", ErrExecutorUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusConflict {
		return fmt.Errorf("%w: %s", ErrUpdateInProgress, strings.TrimSpace(string(respBody)))
	}
	if (resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed) && strings.HasSuffix(targetURL, "/apply-self") {
		return fmt.Errorf("%w (HTTP %d): %s", ErrExecutorSelfUpdateUnsupported, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if resp.StatusCode >= http.StatusInternalServerError {
		return fmt.Errorf("%w: update executor returned HTTP %d: %s", ErrExecutorUnavailable, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("update executor rejected request (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return nil
}

// SignPayload returns the hex-encoded HMAC-SHA256 signature of body using secret.
func SignPayload(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
