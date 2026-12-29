package notify

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

var (
	errBlockedWebhookTarget = errors.New("notification webhook target is blocked")
	linkLocalIPv4Prefix     = netip.MustParsePrefix("169.254.0.0/16")
	cgnatIPv4Prefix         = netip.MustParsePrefix("100.64.0.0/10")
	linkLocalIPv6Prefix     = netip.MustParsePrefix("fe80::/10")
	ulaIPv6Prefix           = netip.MustParsePrefix("fc00::/7")
	telegramBotPathPattern  = regexp.MustCompile(`(?i)(/bot)([^/\s?#]+)(/|$|\?|#)`)
	rawUserinfoPattern      = regexp.MustCompile(`(https?://)([^/@\s]+)@`)
)

type hostAllowlist struct {
	hosts    map[string]struct{}
	addrs    []netip.Addr
	prefixes []netip.Prefix
}

func parseHostAllowlist(entries []string) *hostAllowlist {
	if len(entries) == 0 {
		return nil
	}
	al := &hostAllowlist{
		hosts: make(map[string]struct{}),
	}
	for _, raw := range entries {
		addAllowlistEntry(al, raw)
	}
	if len(al.hosts) == 0 && len(al.addrs) == 0 && len(al.prefixes) == 0 {
		return nil
	}
	return al
}

func addAllowlistEntry(al *hostAllowlist, raw string) {
	entry := strings.TrimSpace(raw)
	if entry == "" {
		return
	}
	if strings.HasPrefix(entry, "[") && strings.HasSuffix(entry, "]") {
		entry = entry[1 : len(entry)-1]
	}
	if ip, err := netip.ParseAddr(entry); err == nil {
		al.addrs = append(al.addrs, ip.WithZone("").Unmap())
		return
	}
	if pfx, err := netip.ParsePrefix(entry); err == nil {
		al.prefixes = append(al.prefixes, normalizeAllowedPrefix(pfx))
		return
	}
	if host := strings.ToLower(strings.TrimSuffix(entry, ".")); host != "" {
		al.hosts[host] = struct{}{}
	}
}

func normalizeAllowedPrefix(pfx netip.Prefix) netip.Prefix {
	addr := pfx.Addr().WithZone("")
	if addr.Is4In6() {
		bits := pfx.Bits() - 96
		if bits >= 0 && bits <= 32 {
			pfx = netip.PrefixFrom(addr.Unmap(), bits)
		}
	}
	return pfx.Masked()
}

func (a *hostAllowlist) allowsHost(host string) bool {
	if a == nil {
		return false
	}
	h := strings.TrimSpace(host)
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = h[1 : len(h)-1]
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		return a.allowsAddr(ip)
	}
	norm := strings.ToLower(strings.TrimSuffix(h, "."))
	_, ok := a.hosts[norm]
	return ok
}

func (a *hostAllowlist) allowsAddr(addr netip.Addr) bool {
	if a == nil || !addr.IsValid() {
		return false
	}
	norm := addr.WithZone("").Unmap()
	for _, allowed := range a.addrs {
		if norm == allowed {
			return true
		}
	}
	for _, pfx := range a.prefixes {
		if pfx.Contains(norm) {
			return true
		}
	}
	return false
}

func (a *hostAllowlist) allowsTarget(host string, addr netip.Addr) bool {
	if a == nil {
		return false
	}
	return a.allowsHost(host) || a.allowsAddr(addr)
}

func isBlockedTargetAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	norm := addr.WithZone("").Unmap()
	return norm.IsLoopback() ||
		norm.IsPrivate() ||
		norm.IsUnspecified() ||
		norm.IsMulticast() ||
		norm.IsLinkLocalUnicast() ||
		norm.IsLinkLocalMulticast() ||
		linkLocalIPv4Prefix.Contains(norm) ||
		cgnatIPv4Prefix.Contains(norm) ||
		linkLocalIPv6Prefix.Contains(norm) ||
		ulaIPv6Prefix.Contains(norm)
}

func isBlockedTarget(host string, addr netip.Addr, allowlist *hostAllowlist) bool {
	if !isBlockedTargetAddr(addr) {
		return false
	}
	if allowlist != nil && allowlist.allowsTarget(host, addr) {
		return false
	}
	return true
}

func safeDialContext(dialer *net.Dialer, allowlist *hostAllowlist) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := resolveSafeTargetAddrs(ctx, host, allowlist)
		if err != nil {
			return nil, err
		}
		return dialResolvedIPs(ctx, dialer, network, port, ips)
	}
}

func resolveSafeTargetAddrs(ctx context.Context, host string, allowlist *hostAllowlist) ([]netip.Addr, error) {
	if ip, parseErr := netip.ParseAddr(host); parseErr == nil {
		if isBlockedTarget(host, ip, allowlist) {
			return nil, fmt.Errorf("%w: blocked target IP %s", errBlockedWebhookTarget, ip)
		}
		return []netip.Addr{ip}, nil
	}
	return resolveSafeTargetIPs(ctx, host, allowlist)
}

func resolveSafeTargetIPs(ctx context.Context, host string, allowlist *hostAllowlist) ([]netip.Addr, error) {
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no IP addresses resolved for %q", host)
	}
	for _, ip := range ips {
		if isBlockedTarget(host, ip, allowlist) {
			return nil, fmt.Errorf("%w: host %q resolved to blocked IP %s", errBlockedWebhookTarget, host, ip)
		}
	}
	return ips, nil
}

func dialResolvedIPs(ctx context.Context, dialer *net.Dialer, network, port string, ips []netip.Addr) (net.Conn, error) {
	var lastErr error
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// ValidateTargetURL validates an outbound webhook URL against the SSRF policy
// (scheme check + blocking loopback, RFC1918 private, CGNAT, link-local, and ULA targets
// unless explicitly permitted by allowedHosts).
func ValidateTargetURL(rawURL string, allowedHosts []string) error {
	return validateTargetURL(rawURL, parseHostAllowlist(allowedHosts))
}

func validateTargetURL(rawURL string, allowlist *hostAllowlist) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid notification webhook url: %w", sanitizeError(err))
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("%w: unsupported scheme %q", errBlockedWebhookTarget, u.Scheme)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return fmt.Errorf("%w: missing host", errBlockedWebhookTarget)
	}
	if ip, err := netip.ParseAddr(host); err == nil && isBlockedTarget(host, ip, allowlist) {
		return fmt.Errorf("%w: blocked target IP %s", errBlockedWebhookTarget, ip)
	}
	return nil
}

// sanitizeError strips credentials, query parameters, and Telegram bot tokens from *url.Error
// before logging, persisting to SQLite, or returning in HTTP responses.
func sanitizeError(err error) error {
	if err == nil {
		return nil
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return &url.Error{
			Op:  urlErr.Op,
			URL: sanitizeURLString(urlErr.URL),
			Err: sanitizeError(urlErr.Err),
		}
	}
	return err
}

func sanitizeURLString(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		cleaned := rawUserinfoPattern.ReplaceAllString(trimmed, "${1}")
		if idx := strings.IndexAny(cleaned, "?#"); idx >= 0 {
			cleaned = cleaned[:idx]
		}
		return telegramBotPathPattern.ReplaceAllString(cleaned, "${1}REDACTED${3}")
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	if u.Path != "" {
		u.Path = telegramBotPathPattern.ReplaceAllString(u.Path, "${1}REDACTED${3}")
		u.RawPath = ""
	}
	return u.String()
}
