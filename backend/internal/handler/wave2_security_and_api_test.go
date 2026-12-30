package handler_test

import (
	"context"
	"encoding/csv"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/chatops"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/railclient"
	"github.com/GeWuYou/mergerail/internal/realtime"
	"github.com/GeWuYou/mergerail/internal/router"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/gin-gonic/gin"
)

func TestAuditExportCSVNeutralizesFormulaPrefixes(t *testing.T) {
	fx := newTenantIsolationFixture(t)
	ctx := context.Background()
	payloads := []struct {
		target  string
		summary string
	}{
		{"=CMD|' /C calc'!A0", "=1+1"},
		{"+SUM(A1:A2)", "+2+2"},
		{"-1+1", "-danger"},
		{"@SUM(1,2)", "@evil"},
		{"\t=HYPERLINK(\"http://evil\")", "\tleading-tab"},
		{"\r=1+1", "\rleading-cr"},
		{"safe-target", "normal summary"},
	}
	for _, p := range payloads {
		if err := fx.st.AppendSecurityAudit(ctx, domain.SecurityAuditLog{
			ActorType:  domain.AuditActorUser,
			ActorName:  "=admin",
			Category:   domain.AuditCategorySystem,
			Action:     "test.csv",
			TargetType: "test",
			TargetID:   p.target,
			Summary:    p.summary,
		}); err != nil {
			t.Fatalf("AppendSecurityAudit: %v", err)
		}
	}

	csvFmt := generated.Csv
	resp, err := fx.srv.ExportSecurityAuditLogs(fx.adminCtx, generated.ExportSecurityAuditLogsRequestObject{
		Params: generated.ExportSecurityAuditLogsParams{Format: &csvFmt},
	})
	if err != nil {
		t.Fatalf("ExportSecurityAuditLogs: %v", err)
	}
	rec := httptest.NewRecorder()
	if err := resp.VisitExportSecurityAuditLogsResponse(rec); err != nil {
		t.Fatalf("VisitExportSecurityAuditLogsResponse: %v", err)
	}
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v\nbody:\n%s", err, rec.Body.String())
	}
	if len(rows) < len(payloads)+1 {
		t.Fatalf("expected at least %d CSV rows, got %d", len(payloads)+1, len(rows))
	}
	for rowIdx, row := range rows[1:] {
		for colIdx, cell := range row {
			if len(cell) == 0 {
				continue
			}
			switch cell[0] {
			case '=', '+', '-', '@', '\t', '\r':
				t.Fatalf("row %d col %d still starts with unescaped formula char: %q", rowIdx+1, colIdx, cell)
			}
		}
	}
	if !strings.Contains(rec.Body.String(), "'=admin") {
		t.Fatalf("expected neutralized formula cell '=admin in CSV:\n%s", rec.Body.String())
	}
}

func TestTenantIsolationRejectsGlobalReadEndpointsAndMetrics(t *testing.T) {
	fx := newTenantIsolationFixture(t)
	ctx := context.Background()

	// Wire ChatOps service so GetChatOpsStatus executes past nil check.
	fx.srv.WithChatOpsService(chatops.NewService(chatops.Config{}, nil, fx.st))

	// Global read endpoints must reject repo-scoped actors with ErrForbidden or 403.
	if _, err := fx.srv.ListSecurityAuditLogs(fx.scopedCtx, generated.ListSecurityAuditLogsRequestObject{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("ListSecurityAuditLogs expected ErrForbidden for scoped actor, got %v", err)
	}
	expResp, err := fx.srv.ExportSecurityAuditLogs(fx.scopedCtx, generated.ExportSecurityAuditLogsRequestObject{})
	if err != nil {
		if !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("ExportSecurityAuditLogs unexpected error: %v", err)
		}
	} else if _, ok := expResp.(generated.ExportSecurityAuditLogs403JSONResponse); !ok {
		t.Fatalf("ExportSecurityAuditLogs expected 403 for scoped actor, got %T", expResp)
	}
	if _, err := fx.srv.ListUsers(fx.scopedCtx, generated.ListUsersRequestObject{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("ListUsers expected ErrForbidden for scoped actor, got %v", err)
	}
	if _, err := fx.srv.GetUser(fx.scopedCtx, generated.GetUserRequestObject{ID: fx.userID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("GetUser expected ErrForbidden for scoped actor, got %v", err)
	}
	if _, err := fx.srv.GetSystemSettings(fx.scopedCtx, generated.GetSystemSettingsRequestObject{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("GetSystemSettings expected ErrForbidden for scoped actor, got %v", err)
	}
	if _, err := fx.srv.ListNotificationChannels(fx.scopedCtx, generated.ListNotificationChannelsRequestObject{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("ListNotificationChannels expected ErrForbidden for scoped actor, got %v", err)
	}
	if _, err := fx.srv.ListNotificationDeliveries(fx.scopedCtx, generated.ListNotificationDeliveriesRequestObject{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("ListNotificationDeliveries expected ErrForbidden for scoped actor, got %v", err)
	}
	chatResp, err := fx.srv.GetChatOpsStatus(fx.scopedCtx, generated.GetChatOpsStatusRequestObject{})
	if err != nil {
		if !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("GetChatOpsStatus unexpected error: %v", err)
		}
	} else if _, ok := chatResp.(generated.GetChatOpsStatus403JSONResponse); !ok {
		t.Fatalf("GetChatOpsStatus expected 403 for scoped actor, got %T", chatResp)
	}

	// /metrics must reject repo-scoped bearer token with 403 and allow unscoped admin token.
	adminActor := auth.Actor{
		UserID:       fx.userID,
		Username:     "root-admin",
		Role:         auth.RoleAdmin,
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	}
	_, scopedTok, err := fx.srv.AuthService().CreateScopedAPIToken(ctx, adminActor, "metrics-scoped", auth.RoleAdmin, nil, []string{"acme/web"}, 0)
	if err != nil {
		t.Fatalf("CreateScopedAPIToken: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := router.New(fx.srv, nil, httpresponse.NewWriter(logger), router.Options{
		MetricsEnabled: true,
		MetricsHandler: func(c *gin.Context) {
			c.String(http.StatusOK, "mergerail_up 1\n")
		},
	})

	reqScoped := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqScoped.Header.Set("Authorization", "Bearer "+scopedTok)
	recScoped := httptest.NewRecorder()
	eng.ServeHTTP(recScoped, reqScoped)
	if recScoped.Code != http.StatusForbidden {
		t.Fatalf("GET /metrics with repo-scoped token expected 403, got %d (%s)", recScoped.Code, recScoped.Body.String())
	}

	reqAdmin := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	reqAdmin.Header.Set("Authorization", "Bearer admin-secret")
	recAdmin := httptest.NewRecorder()
	eng.ServeHTTP(recAdmin, reqAdmin)
	if recAdmin.Code != http.StatusOK {
		t.Fatalf("GET /metrics with global admin token expected 200, got %d (%s)", recAdmin.Code, recAdmin.Body.String())
	}
}

type cancelOnFlushRecorder struct {
	*httptest.ResponseRecorder
	cancel context.CancelFunc
}

func (r *cancelOnFlushRecorder) Flush() {
	r.ResponseRecorder.Flush()
	if r.cancel != nil {
		r.cancel()
	}
}

func TestTenantIsolationGuardsScopedCapUsersManageAndSystemUpdate(t *testing.T) {
	fx := newTenantIsolationFixture(t)
	ctx := context.Background()
	broker := realtime.NewBroker(realtime.WithCoalesceWindow(0))
	defer broker.Close()
	fx.srv.WithRealtimeBroker(broker)

	otherUser, err := fx.st.CreateUser(ctx, domain.User{Username: "victim-user", Role: "operator"})
	if err != nil {
		t.Fatalf("CreateUser victim: %v", err)
	}
	otherSess := seedOtherUserCredentials(ctx, t, fx, otherUser)

	// CheckSystemUpdate must reject repo-scoped actors even with CapSystemUpdate.
	if _, err := fx.srv.CheckSystemUpdate(fx.scopedCtx, generated.CheckSystemUpdateRequestObject{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("CheckSystemUpdate expected ErrForbidden for scoped actor, got %v", err)
	}

	// ListAuthSessions / ListAPITokens / ListPasskeys must scope to caller's UserID, never leaking victim's rows.
	assertScopedCannotAccessOtherUserCredentials(t, fx, otherUser.ID, otherSess)

	// SSE stream must omit global-only CapUsersManage topics (audit, settings, access) for repo-scoped actors.
	assertScopedStreamExcludesGlobalTopics(t, fx)
}

type victimCredentials struct {
	sessionFamilyID string
	tokenID         string
	passkeyID       string
}

func seedOtherUserCredentials(ctx context.Context, t *testing.T, fx tenantFixture, other domain.User) victimCredentials {
	t.Helper()
	now := time.Now().UTC()
	sess, err := fx.st.CreateAuthSession(ctx, domain.AuthSession{
		FamilyID:    "0195b4e2-3d9a-7000-8000-000000000801",
		UserID:      other.ID,
		Username:    other.Username,
		TokenHash:   "hash-victim-session",
		SessionKind: "web",
		ExpiresAt:   now.Add(24 * time.Hour),
		CreatedAt:   now,
	})
	if err != nil {
		t.Fatalf("CreateAuthSession victim: %v", err)
	}
	tok, _, err := fx.srv.AuthService().CreateScopedAPIToken(ctx, auth.Actor{
		UserID: other.ID, Username: other.Username, Role: auth.RoleOperator,
		AuthMethod: "jwt", SessionKind: "web", Capabilities: auth.CapabilitiesForRole(auth.RoleOperator),
	}, "victim-token", auth.RoleOperator, nil, nil, 7)
	if err != nil {
		t.Fatalf("CreateScopedAPIToken victim: %v", err)
	}
	pk, err := fx.st.CreatePasskey(ctx, domain.PasskeyCredential{
		UserID: other.ID, Username: other.Username, Name: "Victim Key",
		CredentialID: "victim-cred-1", PublicKey: []byte{1, 2, 3},
	})
	if err != nil {
		t.Fatalf("CreatePasskey victim: %v", err)
	}
	return victimCredentials{sessionFamilyID: sess.FamilyID, tokenID: tok.ID, passkeyID: pk.ID}
}

func assertScopedCannotAccessOtherUserCredentials(t *testing.T, fx tenantFixture, victimUserID string, victim victimCredentials) {
	t.Helper()
	sessResp, err := fx.srv.ListAuthSessions(fx.scopedCtx, generated.ListAuthSessionsRequestObject{})
	if err != nil {
		t.Fatalf("ListAuthSessions scoped: %v", err)
	}
	for _, s := range sessResp.(generated.ListAuthSessions200JSONResponse).Sessions {
		if s.UserID == victimUserID {
			t.Fatalf("scoped actor leaked victim session %s", s.FamilyID)
		}
	}
	if _, err := fx.srv.RevokeAuthSession(fx.scopedCtx, generated.RevokeAuthSessionRequestObject{FamilyID: victim.sessionFamilyID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("RevokeAuthSession victim expected ErrForbidden, got %v", err)
	}

	tokResp, err := fx.srv.ListAPITokens(fx.scopedCtx, generated.ListAPITokensRequestObject{})
	if err != nil {
		t.Fatalf("ListAPITokens scoped: %v", err)
	}
	for _, tok := range tokResp.(generated.ListAPITokens200JSONResponse).Tokens {
		if tok.UserID == victimUserID {
			t.Fatalf("scoped actor leaked victim API token %s", tok.ID)
		}
	}
	if _, err := fx.srv.RevokeAPIToken(fx.scopedCtx, generated.RevokeAPITokenRequestObject{ID: victim.tokenID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("RevokeAPIToken victim expected ErrForbidden, got %v", err)
	}

	pkResp, err := fx.srv.ListPasskeys(fx.scopedCtx, generated.ListPasskeysRequestObject{})
	if err != nil {
		t.Fatalf("ListPasskeys scoped: %v", err)
	}
	for _, pk := range pkResp.(generated.ListPasskeys200JSONResponse).Passkeys {
		if pk.UserID == victimUserID {
			t.Fatalf("scoped actor leaked victim passkey %s", pk.ID)
		}
	}
	if _, err := fx.srv.RenamePasskey(fx.scopedCtx, generated.RenamePasskeyRequestObject{
		ID: victim.passkeyID, Body: &generated.RenamePasskeyJSONRequestBody{Name: "Hijacked"},
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("RenamePasskey victim expected ErrForbidden, got %v", err)
	}
	if _, err := fx.srv.DeletePasskey(fx.scopedCtx, generated.DeletePasskeyRequestObject{ID: victim.passkeyID}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("DeletePasskey victim expected ErrForbidden, got %v", err)
	}
}

func assertScopedStreamExcludesGlobalTopics(t *testing.T, fx tenantFixture) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	errWriter := httpresponse.NewWriter(logger)
	captureConnected := func(actor *auth.Actor) string {
		reqCtx, cancel := context.WithCancel(context.Background())
		defer cancel()
		rec := &cancelOnFlushRecorder{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/stream", nil).WithContext(auth.WithActor(reqCtx, actor))
		fx.srv.HandleStream(errWriter)(c)
		return rec.Body.String()
	}

	scopedBody := captureConnected(&auth.Actor{
		UserID: fx.userID, Username: "scoped-admin", Role: auth.RoleAdmin, AuthMethod: "api_token",
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin), AllowedRepos: []string{"acme/*"},
	})
	for _, forbidden := range []string{`"audit"`, `"settings"`, `"access"`} {
		if strings.Contains(scopedBody, forbidden) {
			t.Fatalf("scoped SSE connected frame leaked global topic %s:\n%s", forbidden, scopedBody)
		}
	}
	if !strings.Contains(scopedBody, `"queues"`) {
		t.Fatalf("scoped SSE connected frame missing expected queues topic:\n%s", scopedBody)
	}

	globalBody := captureConnected(&auth.Actor{
		UserID: fx.userID, Username: "root-admin", Role: auth.RoleAdmin, AuthMethod: "jwt", SessionKind: "web",
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	})
	for _, expected := range []string{`"audit"`, `"settings"`, `"access"`} {
		if !strings.Contains(globalBody, expected) {
			t.Fatalf("global admin SSE connected frame missing topic %s:\n%s", expected, globalBody)
		}
	}
}

func TestWave2AdditiveHistoryFilterHoldStateAndRuntimeDiagnostics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	fc := &multiTenantForge{
		repos: []forge.Repository{{FullName: "acme/web", DefaultBranch: "main"}},
	}
	pm, err := policy.NewManager(ctx, st, fc, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := scheduler.NewEngine(st, fc, pm, nil, logger).WithLeaderLease("node-alpha", 45*time.Second)
	if !eng.EnsureLeaderLease(ctx) {
		t.Fatal("expected node-alpha to acquire leader lease")
	}

	srv := handler.NewServer("v2.0.0", "http://forge.local", "admin-secret", st, pm, eng, nil).
		WithRuntimeInfo(handler.RuntimeInfo{
			ForgeURL:       "http://forge.local",
			SQLitePath:     "/var/lib/mergerail/db.sqlite",
			StorageDriver:  "postgres",
			OTelEnabled:    true,
			OTelSampleRate: 0.25,
		})
	adminCtx := auth.WithActor(ctx, &auth.Actor{
		AuthMethod:   "admin_token",
		Username:     "admin",
		Role:         auth.RoleAdmin,
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	})

	assertWave2RuntimeDiagnostics(adminCtx, t, srv)
	assertWave2HistoryEjectCategoryFilter(adminCtx, t, st, srv)
	assertWave2HeldItemAndDiagnostics(adminCtx, t, st, srv)
}

func assertWave2RuntimeDiagnostics(adminCtx context.Context, t *testing.T, srv *handler.Server) {
	t.Helper()
	ssResp, err := srv.GetSystemSettings(adminCtx, generated.GetSystemSettingsRequestObject{})
	if err != nil {
		t.Fatalf("GetSystemSettings: %v", err)
	}
	ss := ssResp.(generated.GetSystemSettings200JSONResponse)
	if ss.StorageDriver == nil || *ss.StorageDriver != generated.Postgres {
		t.Fatalf("expected storage_driver=postgres, got %v", ss.StorageDriver)
	}
	if ss.InstanceID == nil || *ss.InstanceID != "node-alpha" || ss.LeaderID == nil || *ss.LeaderID != "node-alpha" {
		t.Fatalf("unexpected instance/leader ids: instance=%v leader=%v", ss.InstanceID, ss.LeaderID)
	}
	if ss.IsLeader == nil || !*ss.IsLeader || ss.FencingToken == nil || *ss.FencingToken != 1 || ss.LeaseExpiresAt == nil {
		t.Fatalf("unexpected lease diagnostics: isLeader=%v fencing=%v exp=%v", ss.IsLeader, ss.FencingToken, ss.LeaseExpiresAt)
	}
	if ss.OtelEnabled == nil || !*ss.OtelEnabled || ss.OtelSampleRate == nil || *ss.OtelSampleRate != 0.25 {
		t.Fatalf("unexpected otel diagnostics: enabled=%v rate=%v", ss.OtelEnabled, ss.OtelSampleRate)
	}

	ovResp, err := srv.GetOverview(adminCtx, generated.GetOverviewRequestObject{})
	if err != nil {
		t.Fatalf("GetOverview: %v", err)
	}
	ov := ovResp.(generated.GetOverview200JSONResponse)
	if ov.StorageDriver == nil || *ov.StorageDriver != generated.Postgres || ov.IsLeader == nil || !*ov.IsLeader || ov.FencingToken == nil || *ov.FencingToken != 1 {
		t.Fatalf("unexpected overview diagnostics: %+v", ov)
	}
}

func assertWave2HistoryEjectCategoryFilter(adminCtx context.Context, t *testing.T, st *sqlite.Store, srv *handler.Server) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	for _, it := range []domain.QueueItem{
		{RepoFullName: "acme/web", PRNumber: 101, BaseBranch: "main", HeadBranch: "f1", HeadSHA: "s1", Title: "ci fail", State: domain.StateEjected, EjectCategory: domain.EjectCIFailed, EnqueuedAt: now.Add(-3 * time.Minute), CompletedAt: now.Add(-2 * time.Minute)},
		{RepoFullName: "acme/web", PRNumber: 102, BaseBranch: "main", HeadBranch: "f2", HeadSHA: "s2", Title: "conflict", State: domain.StateEjected, EjectCategory: domain.EjectConflict, EnqueuedAt: now.Add(-2 * time.Minute), CompletedAt: now.Add(-1 * time.Minute)},
	} {
		if _, err := st.UpsertQueueItem(ctx, it); err != nil {
			t.Fatalf("UpsertQueueItem %d: %v", it.PRNumber, err)
		}
	}
	catCI := generated.EjectCategoryCiFailed
	histResp, err := srv.ListQueueHistory(adminCtx, generated.ListQueueHistoryRequestObject{
		Params: generated.ListQueueHistoryParams{EjectCategory: &catCI},
	})
	if err != nil {
		t.Fatalf("ListQueueHistory(eject_category): %v", err)
	}
	hist := histResp.(generated.ListQueueHistory200JSONResponse)
	if hist.Total != 1 || len(hist.Items) != 1 || hist.Items[0].PrNumber != 101 {
		t.Fatalf("expected only PR #101 for eject_category=ci_failed, got total=%d items=%+v", hist.Total, hist.Items)
	}
	mcpHist, err := handler.NewMCPBackend(srv).ListQueueHistory(adminCtx, railclient.QueueHistoryQuery{EjectCategory: "conflict", Limit: 10})
	if err != nil || mcpHist.Total != 1 || len(mcpHist.Items) != 1 || mcpHist.Items[0].PrNumber != 102 {
		t.Fatalf("MCP ListQueueHistory(conflict) failed: res=%+v err=%v", mcpHist, err)
	}
}

func assertWave2HeldItemAndDiagnostics(adminCtx context.Context, t *testing.T, st *sqlite.Store, srv *handler.Server) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	heldItem, err := st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/web", PRNumber: 201, BaseBranch: "main", HeadBranch: "f201", HeadSHA: "s201",
		Title: "deferred rule PR", State: domain.StateQueued, LastError: "Held for retry: rule evaluation failed",
		EnqueuedAt: now, StateEnteredAt: now,
	})
	if err != nil {
		t.Fatalf("UpsertQueueItem held: %v", err)
	}
	qResp, err := srv.GetRepoQueue(adminCtx, generated.GetRepoQueueRequestObject{Owner: "acme", Repo: "web"})
	if err != nil {
		t.Fatalf("GetRepoQueue: %v", err)
	}
	qv := qResp.(generated.GetRepoQueue200JSONResponse)
	if len(qv.Items) != 1 || qv.Items[0].Held == nil || !*qv.Items[0].Held || qv.Items[0].HoldReason == nil || !strings.Contains(*qv.Items[0].HoldReason, "Held for retry") {
		t.Fatalf("expected held=true with hold_reason on QueueItem, got %+v", qv.Items)
	}
	diagResp, err := srv.GetQueueItemDiagnostics(adminCtx, generated.GetQueueItemDiagnosticsRequestObject{
		Owner: "acme", Repo: "web", Pr: 201, Params: generated.GetQueueItemDiagnosticsParams{AttemptID: &heldItem.ID},
	})
	if err != nil {
		t.Fatalf("GetQueueItemDiagnostics: %v", err)
	}
	diag := diagResp.(generated.GetQueueItemDiagnostics200JSONResponse)
	if diag.Held == nil || !*diag.Held || diag.HoldReason == nil || !strings.Contains(*diag.HoldReason, "Held for retry") {
		t.Fatalf("expected held=true on QueueItemDiagnostics, got %+v", diag)
	}

	if err := st.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: "acme/web", PRNumber: 201, Kind: string(domain.QueueEventPRCommand),
		Message: "Removed hold labels from PR #201 via PR command", MessageKey: "event_msg.pr_command_unhold",
		CreatedAt: time.Now().UTC().Add(time.Second),
	}); err != nil {
		t.Fatalf("AppendEvent unhold: %v", err)
	}
	diagAfter, err := srv.GetQueueItemDiagnostics(adminCtx, generated.GetQueueItemDiagnosticsRequestObject{
		Owner: "acme", Repo: "web", Pr: 201, Params: generated.GetQueueItemDiagnosticsParams{AttemptID: &heldItem.ID},
	})
	if err != nil {
		t.Fatalf("GetQueueItemDiagnostics after unhold: %v", err)
	}
	diagA := diagAfter.(generated.GetQueueItemDiagnostics200JSONResponse)
	if diagA.Held == nil || *diagA.Held {
		t.Fatalf("expected held=false after unhold event, got %+v", diagA)
	}
}
