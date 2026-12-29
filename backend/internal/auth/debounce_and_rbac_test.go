package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/gin-gonic/gin"
)

type writeCountingStore struct {
	store.Store
	touchCount      atomic.Int32
	breakGlassCount atomic.Int32
}

func (s *writeCountingStore) TouchAPIToken(ctx context.Context, id string, at time.Time) error {
	s.touchCount.Add(1)
	return s.Store.TouchAPIToken(ctx, id, at)
}

func (s *writeCountingStore) EnsureBreakGlassUser(ctx context.Context) (domain.User, error) {
	s.breakGlassCount.Add(1)
	return s.Store.EnsureBreakGlassUser(ctx)
}

func TestTouchAPITokenDebouncedAndBreakGlassUserCached(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	rawStore, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "debounce.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = rawStore.Close() }()

	cs := &writeCountingStore{Store: rawStore}
	svc, err := NewService(ctx, cs, Options{AdminToken: "secret-admin-token-123"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	curTime := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return curTime }

	// Repeated admin_token requests should call EnsureBreakGlassUser only once.
	for i := range 5 {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/overview", nil)
		c.Request.Header.Set("Authorization", "Bearer secret-admin-token-123")
		actor, err := svc.AuthenticateRequest(c)
		if err != nil || actor == nil {
			t.Fatalf("admin auth #%d failed: actor=%+v err=%v", i, actor, err)
		}
	}
	if got := cs.breakGlassCount.Load(); got != 1 {
		t.Fatalf("expected EnsureBreakGlassUser called once via cache, got %d", got)
	}

	// Create a service API token from an interactive web actor and authenticate repeatedly.
	owner, err := rawStore.CreateUser(ctx, domain.User{Username: "ops", Role: "admin"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	webActor := Actor{
		UserID:       owner.ID,
		Username:     owner.Username,
		Role:         RoleAdmin,
		AuthMethod:   "jwt",
		SessionKind:  "web",
		Capabilities: CapabilitiesForRole(RoleAdmin),
	}
	_, plainTok, err := svc.CreateScopedAPIToken(ctx, webActor, "ci-read", RoleViewer, nil, nil, 0)
	if err != nil {
		t.Fatalf("CreateScopedAPIToken: %v", err)
	}

	callWithToken := func() {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/queues", nil)
		c.Request.Header.Set("Authorization", "Bearer "+plainTok)
		if _, err := svc.AuthenticateRequest(c); err != nil {
			t.Fatalf("AuthenticateRequest with API token: %v", err)
		}
	}

	callWithToken()
	curTime = curTime.Add(1 * time.Minute)
	callWithToken()
	curTime = curTime.Add(2 * time.Minute)
	callWithToken()
	if got := cs.touchCount.Load(); got != 1 {
		t.Fatalf("expected TouchAPIToken debounced to 1 write within 5m window, got %d", got)
	}

	// After 5 minutes elapsed, TouchAPIToken fires again.
	curTime = curTime.Add(5 * time.Minute)
	callWithToken()
	if got := cs.touchCount.Load(); got != 2 {
		t.Fatalf("expected TouchAPIToken to fire again after 5m window, got %d", got)
	}
}

func TestRBACResolverFailsClosedOnUnknownRoleCap(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	st, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "failclosed.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc, err := NewService(ctx, st, Options{AdminToken: "admin-secret"})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	owner, err := st.CreateUser(ctx, domain.User{Username: "rootadmin", Role: "admin"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	// Insert an API token referencing a non-existent/deleted role slug directly.
	plain := APITokenPrefix + "0123456789abcdef0123456789abcdef0123456789abcdef"
	_, err = st.CreateAPIToken(ctx, domain.APIToken{
		Name:        "orphan-role-tok",
		UserID:      owner.ID,
		Role:        "deleted-custom-role",
		TokenPrefix: plain[:12],
		TokenHash:   hashSecret(plain),
	})
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/queues", nil)
	c.Request.Header.Set("Authorization", "Bearer "+plain)
	if _, err := svc.AuthenticateRequest(c); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when token roleCap cannot be resolved, got %v", err)
	}
}

func TestNormalizeAllowedReposBlocksGlobWidening(t *testing.T) {
	parent := Actor{
		Username:     "scoped-admin",
		Role:         RoleAdmin,
		AllowedRepos: []string{"acme/app-?", "beta/svc-[a-c]"},
	}

	wideningCases := [][]string{
		{"acme/app-*"},
		{"acme/*"},
		{"*"},
		{"*/*"},
		{"beta/svc-*"},
		{"beta/svc-[a-z]"},
		{"beta/svc-?"},
	}
	for _, req := range wideningCases {
		if _, err := normalizeAllowedRepos(parent, req); !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for widening child %v against parent %v, got %v", req, parent.AllowedRepos, err)
		}
	}

	validCases := [][]string{
		{"acme/app-1"},
		{"acme/app-?"},
		{"acme/app-[0-9]"},
		{"beta/svc-a", "beta/svc-[a-b]"},
	}
	for _, req := range validCases {
		if got, err := normalizeAllowedRepos(parent, req); err != nil || len(got) != len(req) {
			t.Fatalf("expected valid subset %v against parent %v, got %v err=%v", req, parent.AllowedRepos, got, err)
		}
	}
}
