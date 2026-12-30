package handler_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/railclient"
	"github.com/GeWuYou/mergerail/internal/router"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/gin-gonic/gin"
)

func TestGlobalSortingValidationAndForwarding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	st := sqlite.OpenTest(t)

	fc := struct{ forge.Client }{}
	pm, err := policy.NewManager(ctx, st, fc, nil)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := scheduler.NewEngine(st, fc, pm, nil, logger)
	srv := handler.NewServer("test", "https://forge.test", "sort-admin-key", st, pm, eng, nil)
	r := router.New(srv, nil, httpresponse.NewWriter(logger), router.Options{WebEnabled: false})

	seedSortingFixtures(t, st)

	doGet := func(rawURL string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, rawURL, nil)
		req.Header.Set("Authorization", "Bearer sort-admin-key")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}

	assertInvalidSortParamsRejected(t, doGet)
	assertValidSortOrderResponses(t, doGet)
	assertMCPBackendSortForwarding(t, srv)
}

func seedSortingFixtures(t *testing.T, st *sqlite.Store) {
	t.Helper()
	ctx := context.Background()
	t0 := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

	for _, ev := range []domain.AuditEvent{
		{RepoFullName: "zeta/app", PRNumber: 1, Kind: "merged", Actor: "charlie", Message: "e1", CreatedAt: t0},
		{RepoFullName: "alpha/app", PRNumber: 2, Kind: "enqueued", Actor: "alice", Message: "e2", CreatedAt: t0.Add(time.Minute)},
	} {
		if err := st.AppendEvent(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	for _, rec := range []domain.SecurityAuditLog{
		{Category: domain.AuditCategorySystem, Action: "system.update", Result: domain.AuditResultSuccess, ActorType: domain.AuditActorUser, ActorName: "zoe", TargetType: "system", TargetID: "v2", Summary: "a1", CreatedAt: t0},
		{Category: domain.AuditCategoryAccess, Action: "api_token.created", Result: domain.AuditResultDenied, ActorType: domain.AuditActorUser, ActorName: "alice", TargetType: "api_token", TargetID: "t1", Summary: "a2", CreatedAt: t0.Add(time.Minute)},
	} {
		if err := st.AppendSecurityAudit(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	for _, it := range []domain.QueueItem{
		{RepoFullName: "acme/app", PRNumber: 30, BaseBranch: "main", HeadBranch: "b30", HeadSHA: "s30", Title: "slow", State: domain.StateMerged, EnqueuedAt: t0, CompletedAt: t0.Add(300 * time.Second), UpdatedAt: t0.Add(300 * time.Second)},
		{RepoFullName: "acme/app", PRNumber: 10, BaseBranch: "main", HeadBranch: "b10", HeadSHA: "s10", Title: "fast", State: domain.StateEjected, EnqueuedAt: t0, CompletedAt: t0.Add(30 * time.Second), UpdatedAt: t0.Add(30 * time.Second)},
		{RepoFullName: "acme/app", PRNumber: 20, BaseBranch: "main", HeadBranch: "b20", HeadSHA: "s20", Title: "null-dur", State: domain.StateRemoved, EnqueuedAt: t0, UpdatedAt: t0.Add(500 * time.Second)},
	} {
		if _, err := st.UpsertQueueItem(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
}

func assertInvalidSortParamsRejected(t *testing.T, doGet func(string) *httptest.ResponseRecorder) {
	t.Helper()
	badURLs := []struct {
		url      string
		wantPath string
	}{
		{"/api/v1/events?sort_by=invalid", "sort_by"},
		{"/api/v1/events?sort_dir=sideways", "sort_dir"},
		{"/api/v1/audit-logs?sort_by=bogus", "sort_by"},
		{"/api/v1/audit-logs?sort_dir=up", "sort_dir"},
		{"/api/v1/queues/history?sort_by=unknown", "sort_by"},
		{"/api/v1/queues/history?sort_dir=down", "sort_dir"},
	}
	for _, tc := range badURLs {
		rec := doGet(tc.url)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("GET %s: expected 400, got %d body=%s", tc.url, rec.Code, rec.Body.String())
		}
		var errResp generated.ErrorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("unmarshal %s: %v", tc.url, err)
		}
		if errResp.Code != "bad_request" || errResp.Details == nil || len(*errResp.Details) == 0 || (*errResp.Details)[0].Path != tc.wantPath {
			t.Fatalf("GET %s: unexpected error response %+v", tc.url, errResp)
		}
	}
}

func assertValidSortOrderResponses(t *testing.T, doGet func(string) *httptest.ResponseRecorder) {
	t.Helper()

	// Events: repo asc should omit next_cursor even with limit=1 and reject default cursor.
	defaultPage := doGet("/api/v1/events?limit=1")
	if defaultPage.Code != http.StatusOK {
		t.Fatalf("events default: %d %s", defaultPage.Code, defaultPage.Body.String())
	}
	var evDef generated.AuditEventListResponse
	_ = json.Unmarshal(defaultPage.Body.Bytes(), &evDef)
	if evDef.NextCursor == nil {
		t.Fatal("expected next_cursor on default time desc events page")
	}

	evRepoAsc := doGet("/api/v1/events?sort_by=repo&sort_dir=asc&limit=1")
	if evRepoAsc.Code != http.StatusOK {
		t.Fatalf("events repo asc: %d %s", evRepoAsc.Code, evRepoAsc.Body.String())
	}
	var evSorted generated.AuditEventListResponse
	_ = json.Unmarshal(evRepoAsc.Body.Bytes(), &evSorted)
	if len(evSorted.Events) != 1 || evSorted.Events[0].RepoFullName != "alpha/app" || evSorted.NextCursor != nil || evSorted.HasMore == nil || !*evSorted.HasMore {
		t.Fatalf("unexpected events repo asc response: %+v", evSorted)
	}

	cursorOnCustomSort := doGet("/api/v1/events?sort_by=repo&sort_dir=asc&cursor=" + url.QueryEscape(*evDef.NextCursor))
	if cursorOnCustomSort.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when reusing cursor under custom sort, got %d", cursorOnCustomSort.Code)
	}

	// Audit logs: outcome asc (denied before success)
	auRec := doGet("/api/v1/audit-logs?sort_by=outcome&sort_dir=asc")
	if auRec.Code != http.StatusOK {
		t.Fatalf("audit outcome asc: %d %s", auRec.Code, auRec.Body.String())
	}
	var auResp generated.SecurityAuditListResponse
	_ = json.Unmarshal(auRec.Body.Bytes(), &auResp)
	if len(auResp.Items) < 2 || auResp.Items[0].Result != generated.SecurityAuditResultDenied || auResp.Items[len(auResp.Items)-1].Result != generated.SecurityAuditResultSuccess {
		t.Fatalf("unexpected audit outcome asc order: %+v", auResp.Items)
	}

	// Queue history: duration asc & desc both place NULL duration (#20) LAST.
	for _, tc := range []struct {
		dir     string
		wantPRs []int
	}{
		{"asc", []int{10, 30, 20}},
		{"desc", []int{30, 10, 20}},
	} {
		hRec := doGet("/api/v1/queues/history?sort_by=duration&sort_dir=" + tc.dir)
		if hRec.Code != http.StatusOK {
			t.Fatalf("history duration %s: %d %s", tc.dir, hRec.Code, hRec.Body.String())
		}
		var hResp generated.QueueHistoryResponse
		_ = json.Unmarshal(hRec.Body.Bytes(), &hResp)
		got := []int{hResp.Items[0].PrNumber, hResp.Items[1].PrNumber, hResp.Items[2].PrNumber}
		if !slices.Equal(got, tc.wantPRs) {
			t.Fatalf("history duration %s order=%v, want %v", tc.dir, got, tc.wantPRs)
		}
	}
}

func assertMCPBackendSortForwarding(t *testing.T, srv *handler.Server) {
	t.Helper()
	adminCtx := auth.WithActor(context.Background(), &auth.Actor{
		UserID:       "0195b4e2-3d9a-7000-8000-000000000999",
		Username:     "admin",
		Role:         auth.RoleAdmin,
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	})
	backend := handler.NewMCPBackend(srv)

	evs, err := backend.ListEvents(adminCtx, railclient.EventQuery{SortBy: "actor", SortDir: "asc", Limit: 10})
	if err != nil || len(evs.Events) != 2 || evs.Events[0].PrNumber != 2 {
		t.Fatalf("MCP ListEvents(actor asc): res=%+v err=%v", evs, err)
	}
	auds, err := backend.ListSecurityAuditLogs(adminCtx, railclient.SecurityAuditQuery{SortBy: "category", SortDir: "desc", Limit: 10})
	if err != nil || len(auds.Items) < 2 || auds.Items[0].Category != generated.SecurityAuditCategorySystem {
		t.Fatalf("MCP ListSecurityAuditLogs(category desc): res=%+v err=%v", auds, err)
	}
	hist, err := backend.ListQueueHistory(adminCtx, railclient.QueueHistoryQuery{SortBy: "pr", SortDir: "asc", Limit: 10})
	if err != nil || len(hist.Items) != 3 || hist.Items[0].PrNumber != 10 {
		t.Fatalf("MCP ListQueueHistory(pr asc): res=%+v err=%v", hist, err)
	}
	if _, err := backend.ListQueueHistory(adminCtx, railclient.QueueHistoryQuery{SortBy: "bad"}); err == nil {
		t.Fatal("expected MCP ListQueueHistory to reject invalid sort_by")
	}
}
