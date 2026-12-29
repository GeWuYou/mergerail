package webhook

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/gin-gonic/gin"
)

type spyEventNotifier struct {
	mu     sync.Mutex
	events []string
}

func (s *spyEventNotifier) Notify(event, _ string, _ map[string]any) {
	s.mu.Lock()
	s.events = append(s.events, event)
	s.mu.Unlock()
}

func (s *spyEventNotifier) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.events)
}

func TestVerifyEmptySecretFailsClosedAndHandlerUnsignedOptIn(t *testing.T) {
	if VerifySignature("", []byte("body"), "deadbeef") {
		t.Fatal("VerifySignature must fail closed on empty secret")
	}
	if VerifyGitLabToken("", "anything") {
		t.Fatal("VerifyGitLabToken must fail closed on empty secret")
	}

	gin.SetMode(gin.TestMode)
	spy := &spyNotifier{}
	body := []byte(`{"action":"opened","repository":{"full_name":"acme/app"},"sender":{"login":"alice"}}`)

	// Default handler with empty secret must reject unsigned requests.
	hClosed := NewHandler("", spy, httpresponse.NewWriter(nil), nil).WithForgeType(forge.TypeGitea)
	rClosed := gin.New()
	rClosed.POST("/webhook", hClosed.Handle)

	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
	req.Header.Set("X-Gitea-Event", "pull_request")
	rec := httptest.NewRecorder()
	rClosed.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when secret empty and unsigned not opted in, got %d", rec.Code)
	}

	// Explicit WithAllowUnsigned(true) permits unsigned requests for local development.
	hOpen := NewHandler("", spy, httpresponse.NewWriter(nil), nil).
		WithForgeType(forge.TypeGitea).
		WithAllowUnsigned(true)
	rOpen := gin.New()
	rOpen.POST("/webhook", hOpen.Handle)

	req = httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
	req.Header.Set("X-Gitea-Event", "pull_request")
	rec = httptest.NewRecorder()
	rOpen.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 when WithAllowUnsigned(true) is set, got %d", rec.Code)
	}
}

func TestStrictForgeWebhookBinding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := "strict-secret"
	stdBody := []byte(`{"action":"opened","repository":{"full_name":"acme/app"},"sender":{"login":"alice"}}`)
	glBody := []byte(`{"object_kind":"merge_request","project":{"path_with_namespace":"acme/app"},"user":{"username":"alice"},"object_attributes":{"action":"open","iid":1}}`)

	send := func(boundForge string, body []byte, hdrs map[string]string) int {
		spy := &spyNotifier{}
		h := NewHandler(secret, spy, httpresponse.NewWriter(nil), nil).WithForgeType(boundForge)
		r := gin.New()
		r.POST("/webhook", h.Handle)
		req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	// Gitea-bound accepts Gitea headers, rejects GitHub/GitLab/Forgejo headers even with matching secret!
	if code := send(forge.TypeGitea, stdBody, map[string]string{
		"X-Gitea-Event":     "pull_request",
		"X-Gitea-Signature": sign(secret, stdBody),
	}); code != http.StatusAccepted {
		t.Fatalf("gitea-bound valid gitea webhook: got %d want 202", code)
	}
	if code := send(forge.TypeGitea, glBody, map[string]string{
		"X-Gitlab-Event": "Merge Request Hook",
		"X-Gitlab-Token": secret,
	}); code != http.StatusUnauthorized {
		t.Fatalf("gitea-bound must reject gitlab token webhook: got %d want 401", code)
	}
	if code := send(forge.TypeGitea, stdBody, map[string]string{
		"X-GitHub-Event":      "pull_request",
		"X-Hub-Signature-256": "sha256=" + sign(secret, stdBody),
	}); code != http.StatusUnauthorized {
		t.Fatalf("gitea-bound must reject github webhook: got %d want 401", code)
	}

	// GitHub-bound accepts GitHub headers, rejects Gitea and GitLab headers.
	if code := send(forge.TypeGitHub, stdBody, map[string]string{
		"X-GitHub-Event":      "pull_request",
		"X-Hub-Signature-256": "sha256=" + sign(secret, stdBody),
	}); code != http.StatusAccepted {
		t.Fatalf("github-bound valid github webhook: got %d want 202", code)
	}
	if code := send(forge.TypeGitHub, stdBody, map[string]string{
		"X-Gitea-Event":     "pull_request",
		"X-Gitea-Signature": sign(secret, stdBody),
	}); code != http.StatusUnauthorized {
		t.Fatalf("github-bound must reject gitea webhook: got %d want 401", code)
	}
	if code := send(forge.TypeGitHub, glBody, map[string]string{
		"X-Gitlab-Event": "Merge Request Hook",
		"X-Gitlab-Token": secret,
	}); code != http.StatusUnauthorized {
		t.Fatalf("github-bound must reject gitlab webhook: got %d want 401", code)
	}

	// GitLab-bound accepts GitLab token, rejects Gitea/GitHub HMAC headers.
	if code := send(forge.TypeGitLab, glBody, map[string]string{
		"X-Gitlab-Event": "Merge Request Hook",
		"X-Gitlab-Token": secret,
	}); code != http.StatusAccepted {
		t.Fatalf("gitlab-bound valid gitlab webhook: got %d want 202", code)
	}
	if code := send(forge.TypeGitLab, stdBody, map[string]string{
		"X-GitHub-Event":      "pull_request",
		"X-Hub-Signature-256": "sha256=" + sign(secret, stdBody),
	}); code != http.StatusUnauthorized {
		t.Fatalf("gitlab-bound must reject github webhook: got %d want 401", code)
	}

	// Forgejo-bound accepts Forgejo headers, rejects GitLab/GitHub.
	if code := send(forge.TypeForgejo, stdBody, map[string]string{
		"X-Forgejo-Event":     "pull_request",
		"X-Forgejo-Signature": sign(secret, stdBody),
	}); code != http.StatusAccepted {
		t.Fatalf("forgejo-bound valid forgejo webhook: got %d want 202", code)
	}
	if code := send(forge.TypeForgejo, glBody, map[string]string{
		"X-Gitlab-Event": "Merge Request Hook",
		"X-Gitlab-Token": secret,
	}); code != http.StatusUnauthorized {
		t.Fatalf("forgejo-bound must reject gitlab webhook: got %d want 401", code)
	}
}

func TestWebhookPerIPRateLimiter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	spy := &spyNotifier{}
	h := NewHandler("secret", spy, httpresponse.NewWriter(nil), nil).
		WithForgeType(forge.TypeGitea).
		WithRateLimit(1.0, 2)
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }

	r := gin.New()
	r.POST("/webhook", h.Handle)

	body := []byte(`{"action":"opened","repository":{"full_name":"acme/app"},"sender":{"login":"alice"}}`)
	sendFrom := func(remoteAddr string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
		req.RemoteAddr = remoteAddr
		req.Header.Set("X-Gitea-Event", "pull_request")
		req.Header.Set("X-Gitea-Signature", sign("secret", body))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	// Burst of 2 succeeds for 198.51.100.10.
	if rec := sendFrom("198.51.100.10:1111"); rec.Code != http.StatusAccepted {
		t.Fatalf("request 1: got %d want 202", rec.Code)
	}
	if rec := sendFrom("198.51.100.10:1112"); rec.Code != http.StatusAccepted {
		t.Fatalf("request 2: got %d want 202", rec.Code)
	}
	// 3rd request from same IP -> 429 with Retry-After.
	rec := sendFrom("198.51.100.10:1113")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("request 3: expected 429 with Retry-After, got %d hdr=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	// Distinct IP still has its own bucket.
	if rec := sendFrom("198.51.100.11:2222"); rec.Code != http.StatusAccepted {
		t.Fatalf("distinct IP should not be rate limited: got %d want 202", rec.Code)
	}
	// After 1 second refill at 1 req/s, original IP succeeds again.
	now = now.Add(time.Second)
	if rec := sendFrom("198.51.100.10:1114"); rec.Code != http.StatusAccepted {
		t.Fatalf("request after refill: got %d want 202", rec.Code)
	}
}

func TestWebhookSignatureErrorAlertDeduplication(t *testing.T) {
	gin.SetMode(gin.TestMode)
	spy := &spyNotifier{}
	evSpy := &spyEventNotifier{}
	h := NewHandler("secret", spy, httpresponse.NewWriter(nil), nil).
		WithForgeType(forge.TypeGitea).
		WithEventNotifier(evSpy).
		WithRateLimit(0, 0).
		WithSigAlertDedupWindow(5 * time.Minute)
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }

	r := gin.New()
	r.POST("/webhook", h.Handle)

	sendBad := func(remoteAddr string) {
		req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader([]byte(`{}`)))
		req.RemoteAddr = remoteAddr
		req.Header.Set("X-Gitea-Event", "pull_request")
		req.Header.Set("X-Gitea-Signature", "deadbeef")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", rec.Code)
		}
	}

	// Flood of 5 bad signatures from same IP within window -> only 1 alert dispatched.
	for range 5 {
		sendBad("203.0.113.5:9000")
		now = now.Add(10 * time.Second)
	}
	if evSpy.count() != 1 || evSpy.events[0] != domain.NotifyEventWebhookSignatureError {
		t.Fatalf("expected 1 deduplicated signature error alert, got %v", evSpy.events)
	}

	// Second distinct IP fires its own alert once.
	sendBad("203.0.113.6:9000")
	sendBad("203.0.113.6:9001")
	if evSpy.count() != 2 {
		t.Fatalf("expected 2 total alerts across 2 IPs, got %d", evSpy.count())
	}

	// After 5m window expires, first IP can alert again.
	now = now.Add(5 * time.Minute)
	sendBad("203.0.113.5:9002")
	if evSpy.count() != 3 {
		t.Fatalf("expected 3rd alert after dedup window elapsed, got %d", evSpy.count())
	}
}
