package forge

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

const (
	defaultRateLimitRetryAfter = 30 * time.Second
	maxRateLimitRetryAfter     = 10 * time.Minute
)

// IsRateLimitedResponse reports whether an HTTP error status from provider indicates
// primary or secondary/abuse API rate limiting (HTTP 429 on all forges, plus GitHub 403
// rate-limit/abuse responses).
func IsRateLimitedResponse(provider string, statusCode int, headers http.Header, msg string) bool {
	if statusCode == http.StatusTooManyRequests {
		return true
	}
	if statusCode != http.StatusForbidden {
		return false
	}
	if headers != nil {
		if strings.TrimSpace(headers.Get("Retry-After")) != "" {
			return true
		}
		if rem := strings.TrimSpace(headers.Get("X-RateLimit-Remaining")); rem == "0" {
			return true
		}
	}
	if strings.EqualFold(strings.TrimSpace(provider), TypeGitHub) {
		lower := strings.ToLower(strings.TrimSpace(msg))
		if strings.Contains(lower, "rate limit") ||
			strings.Contains(lower, "abuse detection") ||
			strings.Contains(lower, "secondary rate") {
			return true
		}
	}
	return false
}

// ParseRetryAfter extracts a bounded retry delay from Retry-After or X-RateLimit-Reset headers.
func ParseRetryAfter(headers http.Header, now time.Time) time.Duration {
	if headers == nil {
		return defaultRateLimitRetryAfter
	}
	if d, ok := parseRetryAfterHeader(headers.Get("Retry-After"), now); ok {
		return clampRetryAfter(d)
	}
	if d, ok := parseRateLimitResetHeader(headers, now); ok {
		return clampRetryAfter(d)
	}
	return defaultRateLimitRetryAfter
}

func parseRetryAfterHeader(raw string, now time.Time) (time.Duration, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(trimmed); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second, true
	}
	if ts, err := http.ParseTime(trimmed); err == nil {
		if delta := ts.Sub(now); delta > 0 {
			return delta, true
		}
	}
	return 0, false
}

func parseRateLimitResetHeader(headers http.Header, now time.Time) (time.Duration, bool) {
	rem := strings.TrimSpace(headers.Get("X-RateLimit-Remaining"))
	if rem != "" && rem != "0" {
		return 0, false
	}
	resetRaw := strings.TrimSpace(headers.Get("X-RateLimit-Reset"))
	if resetRaw == "" {
		return 0, false
	}
	epoch, err := strconv.ParseInt(resetRaw, 10, 64)
	if err != nil || epoch <= 0 {
		return 0, false
	}
	delta := time.Unix(epoch, 0).Sub(now)
	return delta, delta > 0
}

func clampRetryAfter(d time.Duration) time.Duration {
	if d <= 0 {
		return defaultRateLimitRetryAfter
	}
	if d > maxRateLimitRetryAfter {
		return maxRateLimitRetryAfter
	}
	return d
}

// NewRateLimitError builds a typed domain.RateLimitError from an upstream rate-limit response.
func NewRateLimitError(provider string, statusCode int, headers http.Header, msg string) error {
	return &domain.RateLimitError{
		Provider:   provider,
		StatusCode: statusCode,
		RetryAfter: ParseRetryAfter(headers, time.Now().UTC()),
		Message:    msg,
	}
}
