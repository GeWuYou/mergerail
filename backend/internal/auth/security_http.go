package auth

import (
	"container/list"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	trustedProxiesMu         sync.RWMutex
	trustedProxiesConfigured bool
	trustedProxyPrefixes     []netip.Prefix
	defaultTrustedPrefixes   = []netip.Prefix{
		netip.MustParsePrefix("127.0.0.1/32"),
		netip.MustParsePrefix("::1/128"),
	}
)

// SetTrustedProxies configures the proxy IP/CIDR allowlist honored by IsRequestHTTPS
// and RequestHost before trusting X-Forwarded-Proto or X-Forwarded-Host headers.
// Passing nil or an empty slice trusts no reverse proxies.
func SetTrustedProxies(proxies []string) error {
	parsed := make([]netip.Prefix, 0, len(proxies))
	for _, entry := range proxies {
		pfx, err := parseProxyPrefix(entry)
		if err != nil {
			return err
		}
		parsed = append(parsed, pfx)
	}
	trustedProxiesMu.Lock()
	trustedProxiesConfigured = true
	trustedProxyPrefixes = parsed
	trustedProxiesMu.Unlock()
	return nil
}

func resetTrustedProxiesForTest() {
	trustedProxiesMu.Lock()
	trustedProxiesConfigured = false
	trustedProxyPrefixes = nil
	trustedProxiesMu.Unlock()
}

func parseProxyPrefix(raw string) (netip.Prefix, error) {
	entry := strings.TrimSpace(raw)
	if strings.HasPrefix(entry, "[") && strings.HasSuffix(entry, "]") {
		entry = entry[1 : len(entry)-1]
	}
	if ip, err := netip.ParseAddr(entry); err == nil {
		norm := ip.WithZone("").Unmap()
		return netip.PrefixFrom(norm, norm.BitLen()), nil
	}
	if pfx, err := netip.ParsePrefix(entry); err == nil {
		addr := pfx.Addr().WithZone("")
		if addr.Is4In6() {
			bits := pfx.Bits() - 96
			if bits >= 0 && bits <= 32 {
				pfx = netip.PrefixFrom(addr.Unmap(), bits)
			}
		}
		return pfx.Masked(), nil
	}
	return netip.Prefix{}, fmt.Errorf("invalid trusted proxy IP or CIDR %q", raw)
}

func activeTrustedProxyPrefixes() []netip.Prefix {
	trustedProxiesMu.RLock()
	configured := trustedProxiesConfigured
	prefixes := trustedProxyPrefixes
	trustedProxiesMu.RUnlock()
	if configured {
		return prefixes
	}

	raw := strings.TrimSpace(os.Getenv("MERGERAIL_TRUSTED_PROXIES"))
	if raw == "" {
		return defaultTrustedPrefixes
	}
	switch strings.ToLower(raw) {
	case "none", "off":
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]netip.Prefix, 0, len(parts))
	for _, p := range parts {
		s := strings.TrimSpace(p)
		if s == "" {
			continue
		}
		pfx, err := parseProxyPrefix(s)
		if err != nil {
			return nil
		}
		out = append(out, pfx)
	}
	return out
}

// IsTrustedProxyRequest reports whether r originated directly from a configured trusted proxy.
func IsTrustedProxyRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	remote := strings.TrimSpace(r.RemoteAddr)
	if remote == "" {
		return false
	}
	host := remote
	if h, _, err := net.SplitHostPort(remote); err == nil {
		host = h
	} else if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	norm := ip.WithZone("").Unmap()
	for _, pfx := range activeTrustedProxyPrefixes() {
		if pfx.Contains(norm) {
			return true
		}
	}
	return false
}

// RequestHost returns the effective host for r, honoring X-Forwarded-Host only when
// r arrived from a configured trusted proxy.
func RequestHost(r *http.Request) string {
	if r == nil {
		return ""
	}
	if IsTrustedProxyRequest(r) {
		xfh := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
		if idx := strings.Index(xfh, ","); idx >= 0 {
			xfh = strings.TrimSpace(xfh[:idx])
		}
		if isSafeForwardedHost(xfh) {
			return xfh
		}
	}
	return strings.TrimSpace(r.Host)
}

func isSafeForwardedHost(host string) bool {
	if host == "" || strings.ContainsAny(host, " \t\r\n/\\?#@") {
		return false
	}
	u, err := url.Parse("http://" + host)
	return err == nil && u.Host == host && u.Path == "" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

// IsRequestHTTPS detects HTTPS directly or via reverse-proxy X-Forwarded-Proto
// strictly when the peer matches MERGERAIL_TRUSTED_PROXIES.
func IsRequestHTTPS(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	if !IsTrustedProxyRequest(r) {
		return false
	}
	proto := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")))
	if idx := strings.Index(proto, ","); idx >= 0 {
		proto = strings.TrimSpace(proto[:idx])
	}
	return proto == "https"
}

// SetRefreshCookie writes the rotating HttpOnly Refresh Token cookie scoped to /api/v1/auth.
func SetRefreshCookie(w http.ResponseWriter, r *http.Request, token string, maxAgeSec int) {
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure mirrors IsRequestHTTPS(r) so local HTTP dev works while HTTPS enforces Secure
		Name:     RefreshCookieName,
		Value:    token,
		Path:     RefreshCookiePath,
		HttpOnly: true,
		Secure:   IsRequestHTTPS(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAgeSec,
	})
}

// ClearRefreshCookie expires the Refresh Token cookie (plus legacy mq_session cookie).
func ClearRefreshCookie(w http.ResponseWriter, r *http.Request) {
	secure := IsRequestHTTPS(r)
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure mirrors IsRequestHTTPS(r) for cookie expiration
		Name:     RefreshCookieName,
		Value:    "",
		Path:     RefreshCookiePath,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	// Clean up legacy v0.4 mq_session cookie if present.
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure mirrors IsRequestHTTPS(r) for legacy cookie expiration
		Name:     "mq_session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// CheckTrustedOrigin enforces Origin/Sec-Fetch-Site CSRF defense on cookie-sensitive auth endpoints.
func (s *Service) CheckTrustedOrigin(r *http.Request) bool {
	if r == nil {
		return true
	}
	sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if sfs == "cross-site" {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		// Allow same-origin / non-browser clients without Origin unless explicitly marked cross-site.
		return true
	}
	if strings.EqualFold(origin, "null") {
		return false
	}
	norm := normalizeOrigin(origin)
	if norm == "" {
		return false
	}
	if s.trustedOrigins[norm] {
		return true
	}
	scheme := "http"
	if IsRequestHTTPS(r) {
		scheme = "https"
	}
	reqOrigin := normalizeOrigin(scheme + "://" + RequestHost(r))
	return norm == reqOrigin
}

// AllowLoginRate checks IP sliding-window rate limit for login attempts.
func (s *Service) AllowLoginRate(ip string) (bool, int) {
	return s.loginLimiter.Allow(ip, s.now())
}

// AllowRefreshRate checks IP sliding-window rate limit for refresh attempts.
func (s *Service) AllowRefreshRate(ip string) (bool, int) {
	return s.refreshLimiter.Allow(ip, s.now())
}

func normalizeOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Host)
	switch scheme {
	case "http":
		host = strings.TrimSuffix(host, ":80")
	case "https":
		host = strings.TrimSuffix(host, ":443")
	}
	return scheme + "://" + host
}

const (
	rateLimiterMaxBuckets       = 4096
	rateLimiterMaxSweepInterval = 10 * time.Second
)

type rateBucket struct {
	key        string
	timestamps []time.Time
}

// RateLimiter implements a bounded per-key sliding-window rate limiter with O(1) oldest-bucket eviction.
type RateLimiter struct {
	mu         sync.Mutex
	limit      int
	window     time.Duration
	maxBuckets int
	lastSweep  time.Time
	buckets    map[string]*list.Element
	order      *list.List
}

// NewRateLimiter creates a per-key sliding window rate limiter capped at 4096 active keys.
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	return &RateLimiter{
		limit:      limit,
		window:     window,
		maxBuckets: rateLimiterMaxBuckets,
		buckets:    make(map[string]*list.Element),
		order:      list.New(),
	}
}

// Allow records an attempt for key and returns (allowed, retryAfterSec).
func (rl *RateLimiter) Allow(key string, now time.Time) (bool, int) {
	if rl == nil || rl.limit <= 0 {
		return true, 0
	}
	if key == "" {
		key = "unknown"
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()

	rl.ensureInitLocked()
	cutoff := now.Add(-rl.window)
	if elem, exists := rl.buckets[key]; exists {
		return rl.allowExistingBucketLocked(elem, now, cutoff)
	}
	rl.evictIfFullLocked(now, cutoff)

	bucket := &rateBucket{
		key:        key,
		timestamps: []time.Time{now},
	}
	rl.buckets[key] = rl.order.PushFront(bucket)
	return true, 0
}

func (rl *RateLimiter) ensureInitLocked() {
	if rl.buckets == nil {
		rl.buckets = make(map[string]*list.Element)
	}
	if rl.order == nil {
		rl.order = list.New()
	}
}

func (rl *RateLimiter) allowExistingBucketLocked(elem *list.Element, now, cutoff time.Time) (bool, int) {
	bucket := elem.Value.(*rateBucket)
	kept := bucket.timestamps[:0]
	for _, ts := range bucket.timestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) >= rl.limit {
		bucket.timestamps = kept
		rl.order.MoveToFront(elem)
		retry := max(int(kept[0].Add(rl.window).Sub(now).Seconds())+1, 1)
		return false, retry
	}
	bucket.timestamps = append(kept, now)
	rl.order.MoveToFront(elem)
	return true, 0
}

func (rl *RateLimiter) evictIfFullLocked(now, cutoff time.Time) {
	maxBuckets := rl.maxBuckets
	if maxBuckets <= 0 {
		maxBuckets = rateLimiterMaxBuckets
	}
	if len(rl.buckets) < maxBuckets {
		return
	}
	rl.sweepExpiredLocked(now, cutoff)
	for len(rl.buckets) >= maxBuckets {
		oldest := rl.order.Back()
		if oldest == nil {
			break
		}
		rl.removeElementLocked(oldest)
	}
}

func (rl *RateLimiter) sweepExpiredLocked(now, cutoff time.Time) {
	sweepInterval := rl.window
	if sweepInterval <= 0 || sweepInterval > rateLimiterMaxSweepInterval {
		sweepInterval = rateLimiterMaxSweepInterval
	}
	if !rl.lastSweep.IsZero() && now.Before(rl.lastSweep.Add(sweepInterval)) {
		return
	}
	rl.lastSweep = now
	for elem := rl.order.Back(); elem != nil; {
		prev := elem.Prev()
		bucket := elem.Value.(*rateBucket)
		if len(bucket.timestamps) == 0 || !bucket.timestamps[len(bucket.timestamps)-1].After(cutoff) {
			rl.removeElementLocked(elem)
		} else {
			break
		}
		elem = prev
	}
}

func (rl *RateLimiter) removeElementLocked(elem *list.Element) {
	bucket := elem.Value.(*rateBucket)
	delete(rl.buckets, bucket.key)
	rl.order.Remove(elem)
}

// FormatRetryAfter formats retry seconds for HTTP Retry-After header.
func FormatRetryAfter(sec int) string {
	if sec < 1 {
		sec = 1
	}
	return strconv.Itoa(sec)
}
