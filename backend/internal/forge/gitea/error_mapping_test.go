package gitea

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

func TestClientErrorClassification(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/repos/acme/unauth":
			w.WriteHeader(http.StatusUnauthorized)
		case "/api/v1/repos/acme/forbid":
			w.WriteHeader(http.StatusForbidden)
		case "/api/v1/repos/acme/ratelimit":
			w.WriteHeader(http.StatusTooManyRequests)
		case "/api/v1/repos/acme/down":
			w.WriteHeader(http.StatusBadGateway)
		case "/api/v1/repos/acme/slow":
			time.Sleep(120 * time.Millisecond)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL, "pat", &http.Client{Timeout: 40 * time.Millisecond})
	ctx := context.Background()

	if _, err := c.GetRepo(ctx, "acme", "unauth"); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("401 expected ErrPermissionDenied, got %v", err)
	}
	if _, err := c.GetRepo(ctx, "acme", "forbid"); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("403 expected ErrPermissionDenied, got %v", err)
	}
	if _, err := c.GetRepo(ctx, "acme", "ratelimit"); !errors.Is(err, domain.ErrUpstreamUnavailable) {
		t.Fatalf("429 expected ErrUpstreamUnavailable, got %v", err)
	}
	if _, err := c.GetRepo(ctx, "acme", "down"); !errors.Is(err, domain.ErrUpstreamUnavailable) {
		t.Fatalf("502 expected ErrUpstreamUnavailable, got %v", err)
	}
	if _, err := c.GetRepo(ctx, "acme", "slow"); !errors.Is(err, domain.ErrUpstreamTimeout) {
		t.Fatalf("timeout expected ErrUpstreamTimeout, got %v", err)
	}
}
