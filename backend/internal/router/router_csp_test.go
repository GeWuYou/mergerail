package router

import (
	"strings"
	"testing"
)

func TestBuildContentSecurityPolicy(t *testing.T) {
	if got := buildContentSecurityPolicy(nil); got != defaultContentSecurityPolicy {
		t.Fatalf("empty hashes CSP = %q, want %q", got, defaultContentSecurityPolicy)
	}
	got := buildContentSecurityPolicy([]string{"'sha256-abc123='"})
	if !strings.Contains(got, "script-src 'self' 'sha256-abc123=';") {
		t.Fatalf("unexpected hashed CSP: %q", got)
	}
	if strings.Contains(got, "script-src 'self' 'unsafe-inline'") {
		t.Fatalf("CSP must never add unsafe-inline to script-src: %q", got)
	}
}
