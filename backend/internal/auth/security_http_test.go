package auth

import (
	"context"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func TestIsRequestHTTPSAndForwardedHostHonorTrustedProxies(t *testing.T) {
	t.Cleanup(resetTrustedProxiesForTest)

	// 1. Direct TLS is always HTTPS regardless of proxy settings.
	if err := SetTrustedProxies(nil); err != nil {
		t.Fatalf("SetTrustedProxies(nil): %v", err)
	}
	directTLS := httptest.NewRequest(http.MethodGet, "https://app.example.com/", nil)
	directTLS.RemoteAddr = "198.51.100.20:4444"
	directTLS.TLS = &tls.ConnectionState{}
	if !IsRequestHTTPS(directTLS) {
		t.Fatal("direct TLS request must be detected as HTTPS")
	}

	// 2. TrustedProxies=nil ignores spoofed X-Forwarded-Proto and X-Forwarded-Host even from loopback.
	spoofed := httptest.NewRequest(http.MethodGet, "http://internal:8090/", nil)
	spoofed.RemoteAddr = "127.0.0.1:54321"
	spoofed.Header.Set("X-Forwarded-Proto", "https")
	spoofed.Header.Set("X-Forwarded-Host", "evil.example.com")
	if IsRequestHTTPS(spoofed) {
		t.Fatal("nil trusted proxies must ignore X-Forwarded-Proto")
	}
	if got := RequestHost(spoofed); got != "internal:8090" {
		t.Fatalf("nil trusted proxies must ignore X-Forwarded-Host, got %q", got)
	}

	// 3. Explicit CIDR trusts matching proxy and rejects non-matching peers.
	if err := SetTrustedProxies([]string{"10.0.0.0/8", "::1"}); err != nil {
		t.Fatalf("SetTrustedProxies CIDR: %v", err)
	}
	fromTrusted := httptest.NewRequest(http.MethodGet, "http://internal:8090/", nil)
	fromTrusted.RemoteAddr = "10.1.2.3:8080"
	fromTrusted.Header.Set("X-Forwarded-Proto", "https, http")
	fromTrusted.Header.Set("X-Forwarded-Host", "mq.example.com, internal:8090")
	if !IsRequestHTTPS(fromTrusted) {
		t.Fatal("trusted proxy CIDR must honor X-Forwarded-Proto=https")
	}
	if got := RequestHost(fromTrusted); got != "mq.example.com" {
		t.Fatalf("trusted proxy CIDR must honor X-Forwarded-Host, got %q", got)
	}

	// Malformed X-Forwarded-Host from trusted proxy falls back to r.Host.
	badHost := httptest.NewRequest(http.MethodGet, "http://internal:8090/", nil)
	badHost.RemoteAddr = "10.1.2.3:8080"
	badHost.Header.Set("X-Forwarded-Host", "evil.example.com/path")
	if got := RequestHost(badHost); got != "internal:8090" {
		t.Fatalf("malformed X-Forwarded-Host must fall back to r.Host, got %q", got)
	}

	fromUntrusted := httptest.NewRequest(http.MethodGet, "http://internal:8090/", nil)
	fromUntrusted.RemoteAddr = "203.0.113.9:8080"
	fromUntrusted.Header.Set("X-Forwarded-Proto", "https")
	fromUntrusted.Header.Set("X-Forwarded-Host", "mq.example.com")
	if IsRequestHTTPS(fromUntrusted) {
		t.Fatal("untrusted remote IP must NOT honor X-Forwarded-Proto")
	}
	if got := RequestHost(fromUntrusted); got != "internal:8090" {
		t.Fatalf("untrusted remote IP must NOT honor X-Forwarded-Host, got %q", got)
	}

	// 4. Invalid CIDR rejected without overwriting existing allowlist.
	if err := SetTrustedProxies([]string{"not-an-ip"}); err == nil {
		t.Fatal("expected error for invalid trusted proxy entry")
	}
	if !IsRequestHTTPS(fromTrusted) {
		t.Fatal("invalid SetTrustedProxies call must preserve previous valid config")
	}
}

func TestEnvFallbackForTrustedProxies(t *testing.T) {
	t.Cleanup(resetTrustedProxiesForTest)
	resetTrustedProxiesForTest()

	// Default env (unset) trusts loopback only.
	t.Setenv("MERGERAIL_TRUSTED_PROXIES", "")
	loopbackReq := httptest.NewRequest(http.MethodGet, "http://internal:8090/", nil)
	loopbackReq.RemoteAddr = "127.0.0.1:1234"
	loopbackReq.Header.Set("X-Forwarded-Proto", "https")
	if !IsRequestHTTPS(loopbackReq) {
		t.Fatal("default MERGERAIL_TRUSTED_PROXIES must trust 127.0.0.1")
	}

	externalReq := httptest.NewRequest(http.MethodGet, "http://internal:8090/", nil)
	externalReq.RemoteAddr = "198.51.100.7:1234"
	externalReq.Header.Set("X-Forwarded-Proto", "https")
	if IsRequestHTTPS(externalReq) {
		t.Fatal("default MERGERAIL_TRUSTED_PROXIES must reject non-loopback peer")
	}

	// MERGERAIL_TRUSTED_PROXIES=none disables all proxy trust.
	t.Setenv("MERGERAIL_TRUSTED_PROXIES", "none")
	if IsRequestHTTPS(loopbackReq) {
		t.Fatal("MERGERAIL_TRUSTED_PROXIES=none must disable loopback proxy trust")
	}
}

func TestCheckTrustedOriginWithTrustedProxyHeaders(t *testing.T) {
	t.Cleanup(resetTrustedProxiesForTest)
	if err := SetTrustedProxies([]string{"10.10.0.0/16"}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	st := sqlite.OpenTest(t)
	svc, err := NewService(ctx, st, Options{AdminToken: "tok"})
	if err != nil {
		t.Fatal(err)
	}

	// Behind trusted proxy: X-Forwarded-Proto + X-Forwarded-Host match browser Origin.
	trustedReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8090/api/v1/auth/refresh", nil)
	trustedReq.RemoteAddr = "10.10.1.5:4444"
	trustedReq.Header.Set("X-Forwarded-Proto", "https")
	trustedReq.Header.Set("X-Forwarded-Host", "rail.example.com")
	trustedReq.Header.Set("Origin", "https://rail.example.com")
	if !svc.CheckTrustedOrigin(trustedReq) {
		t.Fatal("expected Origin matching trusted proxy forwarded proto+host allowed")
	}

	// Untrusted peer spoofing X-Forwarded-Proto + X-Forwarded-Host must be rejected.
	spoofReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8090/api/v1/auth/refresh", nil)
	spoofReq.RemoteAddr = "198.51.100.50:4444"
	spoofReq.Header.Set("X-Forwarded-Proto", "https")
	spoofReq.Header.Set("X-Forwarded-Host", "evil.attacker.tld")
	spoofReq.Header.Set("Origin", "https://evil.attacker.tld")
	if svc.CheckTrustedOrigin(spoofReq) {
		t.Fatal("expected spoofed forwarded headers from untrusted peer rejected")
	}
}
