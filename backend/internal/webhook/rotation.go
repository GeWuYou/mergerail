package webhook

import (
	"net/http"
	"strings"
)

// WithSecondarySecret configures an optional secondary webhook secret for zero-downtime
// dual-secret rotation alongside the primary secret.
func (h *Handler) WithSecondarySecret(secret string) *Handler {
	h.secondarySecret = strings.TrimSpace(secret)
	return h
}

func (h *Handler) verifySecret(parser Parser, meta RequestMeta, headers http.Header, body []byte) bool {
	if h.secret == "" && h.secondarySecret == "" {
		return h.allowUnsigned
	}
	if h.secret != "" && parser.Verify(meta, h.secret, headers, body) {
		return true
	}
	if h.secondarySecret != "" && parser.Verify(meta, h.secondarySecret, headers, body) {
		return true
	}
	return false
}
