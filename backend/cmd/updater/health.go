package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/updater"
)

const (
	defaultHealthTimeout = 90 * time.Second
	minHealthTimeout     = 15 * time.Second
)

// normalizeHealthAndReadyURLs rewrites misconfigured /ready health URLs to /health
// and preserves the original /ready URL when readyURL is unset.
func normalizeHealthAndReadyURLs(healthURL, readyURL string) (normHealth, normReady, warning string) {
	normHealth = strings.TrimSpace(healthURL)
	normReady = strings.TrimSpace(readyURL)
	if normHealth == "" {
		return normHealth, normReady, ""
	}
	u, err := url.Parse(normHealth)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return normHealth, normReady, ""
	}
	trimmed := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(trimmed, "/api/v1/ready"):
		if normReady == "" {
			normReady = normHealth
		}
		u.Path = strings.TrimSuffix(trimmed, "/api/v1/ready") + "/api/v1/health"
		u.RawPath = ""
		normHealth = u.String()
		warning = "MERGERAIL_UPDATER_HEALTH_URL pointed to /api/v1/ready; normalized health probe to /api/v1/health and preserved /api/v1/ready for readiness verification"
	case strings.HasSuffix(trimmed, "/ready"):
		if normReady == "" {
			normReady = normHealth
		}
		u.Path = strings.TrimSuffix(trimmed, "/ready") + "/health"
		u.RawPath = ""
		normHealth = u.String()
		warning = "MERGERAIL_UPDATER_HEALTH_URL pointed to /ready; normalized health probe to /health and preserved /ready for readiness verification"
	}
	return normHealth, normReady, warning
}

// preflightHealth verifies the configured health endpoint contract before stopping
// the running container. Contract mismatches (HTTP 404, invalid JSON, or HTTP 200
// with non-"ok" status such as "ready") fail fast; connection failures or 5xx log a
// warning and proceed so admins can recover an unhealthy/stopped container.
func (e *Executor) preflightHealth(ctx context.Context) error {
	if strings.TrimSpace(e.healthURL) == "" || e.healthClient == nil {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, e.healthURL, nil) //nolint:gosec // G704: internal container health probe URL
	if err != nil {
		return fmt.Errorf("pre-flight health request for %s: %w", e.healthURL, err)
	}
	resp, err := e.healthClient.Do(req) //nolint:gosec // G704: internal container health probe URL
	if err != nil {
		if e.logger != nil {
			e.logger.Warn("pre-flight health probe unreachable; proceeding with recovery upgrade", "health_url", e.healthURL, "error", err)
		}
		return nil
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("pre-flight health check returned HTTP 404 for %s; verify MERGERAIL_UPDATER_HEALTH_URL points to /api/v1/health", e.healthURL)
	}
	if resp.StatusCode >= http.StatusInternalServerError {
		if e.logger != nil {
			e.logger.Warn("pre-flight health probe returned 5xx; proceeding with recovery upgrade", "health_url", e.healthURL, "status", resp.StatusCode)
		}
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		if e.logger != nil {
			e.logger.Warn("pre-flight health probe returned unexpected status; proceeding with upgrade", "health_url", e.healthURL, "status", resp.StatusCode)
		}
		return nil
	}

	var payload struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&payload); err != nil {
		return fmt.Errorf("pre-flight health check at %s returned invalid JSON (%w); verify MERGERAIL_UPDATER_HEALTH_URL points to /api/v1/health", e.healthURL, err)
	}
	if strings.EqualFold(strings.TrimSpace(payload.Status), "ready") {
		return fmt.Errorf("pre-flight health check at %s returned status=%q; MERGERAIL_UPDATER_HEALTH_URL should point to /api/v1/health rather than /api/v1/ready", e.healthURL, payload.Status)
	}
	if payload.Status != "ok" || strings.TrimSpace(payload.Version) == "" {
		return fmt.Errorf("pre-flight health check at %s returned unexpected contract status=%q version=%q; verify MERGERAIL_UPDATER_HEALTH_URL points to /api/v1/health", e.healthURL, payload.Status, payload.Version)
	}
	return nil
}

func (e *Executor) waitForHealthyVersion(ctx context.Context, wantVersion string) error {
	readyURL := strings.TrimSpace(e.readyURL)
	if readyURL == "" {
		readyURL = deriveReadyURL(e.healthURL)
	}
	return e.waitForHealthyVersionAt(ctx, e.healthURL, readyURL, wantVersion)
}

func (e *Executor) waitForHealthyVersionAt(ctx context.Context, healthURL, readyURL, wantVersion string) error {
	timeout := e.healthTimeout
	if timeout <= 0 {
		timeout = defaultHealthTimeout
	}
	interval := e.pollInterval
	if interval <= 0 {
		interval = time.Second
	}
	deadline := time.Now().Add(timeout)
	wantNorm := updater.NormalizeVersion(wantVersion)
	var lastErr error
	for {
		err := e.probeHealthAt(ctx, healthURL, readyURL, wantNorm)
		if err == nil {
			return nil
		}
		lastErr = err
		if time.Now().After(deadline) {
			return fmt.Errorf("health check timed out after %s: %w", timeout, lastErr)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(interval):
		}
	}
}

func (e *Executor) probeHealthAt(ctx context.Context, healthURL, readyURL, wantNorm string) error {
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, healthURL, nil) //nolint:gosec // G704: internal container health probe URL
	if err != nil {
		return err
	}
	resp, err := e.healthClient.Do(req) //nolint:gosec // G704: internal container health probe URL
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health endpoint HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Status  string `json:"status"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&payload); err != nil {
		return err
	}
	if payload.Status != "ok" {
		return fmt.Errorf("unexpected health status %q", payload.Status)
	}
	if got := updater.NormalizeVersion(payload.Version); got != wantNorm {
		return fmt.Errorf("health version %q != target %q", got, wantNorm)
	}
	if readyURL != "" {
		if err := e.probeReady(ctx, readyURL); err != nil {
			return err
		}
	}
	return nil
}

func (e *Executor) probeReady(ctx context.Context, readyURL string) error {
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, readyURL, nil) //nolint:gosec // G704: internal container readiness probe URL
	if err != nil {
		return err
	}
	resp, err := e.healthClient.Do(req) //nolint:gosec // G704: internal container readiness probe URL
	if err != nil {
		return fmt.Errorf("ready endpoint: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		// Older servers or custom non-standard health endpoints may not expose /ready.
		return nil
	}
	if resp.StatusCode == http.StatusServiceUnavailable &&
		strings.EqualFold(strings.TrimSpace(resp.Header.Get("X-MergeRail-DB-OK")), "true") &&
		strings.EqualFold(strings.TrimSpace(resp.Header.Get("X-MergeRail-Forge-OK")), "false") {
		if e.logger != nil {
			e.logger.Warn("new version healthy and DB ready; Forge unreachable during readiness probe, accepting upgrade")
		}
		return nil
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ready endpoint HTTP %d", resp.StatusCode)
	}
	var payload struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&payload); err != nil {
		return fmt.Errorf("decode ready response: %w", err)
	}
	if payload.Status != "" && !strings.EqualFold(payload.Status, "ready") {
		return fmt.Errorf("unexpected ready status %q", payload.Status)
	}
	return nil
}

func deriveReadyURL(healthURL string) string {
	raw := strings.TrimSpace(healthURL)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	trimmed := strings.TrimRight(u.Path, "/")
	switch {
	case strings.HasSuffix(trimmed, "/api/v1/health"):
		u.Path = strings.TrimSuffix(trimmed, "/api/v1/health") + "/api/v1/ready"
	case strings.HasSuffix(trimmed, "/health"):
		u.Path = strings.TrimSuffix(trimmed, "/health") + "/ready"
	default:
		return ""
	}
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}
