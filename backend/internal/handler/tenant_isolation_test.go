package handler_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/realtime"
	"github.com/GeWuYou/mergerail/internal/router"
	"github.com/GeWuYou/mergerail/internal/runnermon"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/gin-gonic/gin"
)

type multiTenantForge struct {
	stubForge
	repos []forge.Repository
}

func (f *multiTenantForge) ListAccessibleRepos(context.Context) ([]forge.Repository, error) {
	return append([]forge.Repository(nil), f.repos...), nil
}

func (f *multiTenantForge) ListBranchProtections(context.Context, string, string) ([]forge.BranchProtection, error) {
	return nil, nil
}

func (f *multiTenantForge) GetRepo(_ context.Context, owner, repo string) (forge.Repository, error) {
	full := owner + "/" + repo
	for _, r := range f.repos {
		if strings.EqualFold(r.FullName, full) {
			return r, nil
		}
	}
	return forge.Repository{FullName: full, DefaultBranch: "main"}, nil
}

type tenantFixture struct {
	srv       *handler.Server
	st        *sqlite.Store
	pm        *policy.Manager
	adminCtx  context.Context
	scopedCtx context.Context
	userID    string
	roleID    string
	chanID    string
}

func newTenantIsolationFixture(t *testing.T) tenantFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	st := sqlite.OpenTest(t)

	fc := &multiTenantForge{
		repos: []forge.Repository{
			{FullName: "acme/web", DefaultBranch: "trunk"},
			{FullName: "other/secret", DefaultBranch: "main"},
		},
	}
	pm, err := policy.NewManager(ctx, st, fc, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := scheduler.NewEngine(st, fc, pm, nil, logger)
	_, _ = eng.ProbeForge(ctx)

	now := time.Now().UTC()
	srv := handler.NewServer("v1.0.0", "http://forge.local", "admin-secret", st, pm, eng, nil).
		WithRunnerMonitor(staticRunnerMon{
			snap: runnermon.Snapshot{
				ProbeScope:       runnermon.ScopeAdmin,
				ObservedAt:       now,
				OnlineCount:      2,
				WaitingJobsTotal: 7,
				RunningJobsTotal: 3,
				MaxWaitSec:       120,
				RepoBacklogs: []runnermon.RepoBacklog{
					{RepoFullName: "acme/web", WaitingJobs: 2, RunningJobs: 1, MaxWaitSec: 30},
					{RepoFullName: "other/secret", WaitingJobs: 5, RunningJobs: 2, MaxWaitSec: 120},
				},
			},
		})

	// Seed tenant A ("acme/web") and tenant B ("other/secret") data across every table.
	for _, kr := range []domain.KnownRepo{
		{FullName: "acme/web", DefaultBranch: "trunk"},
		{FullName: "other/secret", DefaultBranch: "main"},
	} {
		if err := st.UpsertKnownRepo(ctx, kr); err != nil {
			t.Fatalf("UpsertKnownRepo(%s): %v", kr.FullName, err)
		}
	}
	if _, err := pm.UpsertRepoOverride(ctx, domain.RepoOverride{RepoFullName: "acme/web", Paused: false}); err != nil {
		t.Fatalf("UpsertRepoOverride acme/web: %v", err)
	}
	if _, err := pm.UpsertRepoOverride(ctx, domain.RepoOverride{RepoFullName: "other/secret", Paused: true}); err != nil {
		t.Fatalf("UpsertRepoOverride other/secret: %v", err)
	}

	seedTenantQueueAndEvents(ctx, t, st, now)

	u, err := st.CreateUser(ctx, domain.User{Username: "target-user", Role: "viewer"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	r, err := st.CreateRole(ctx, domain.RoleRecord{Slug: "custom-ops", Name: "Custom Ops", Rank: 15}, []string{"dashboard.read"})
	if err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	ch, err := st.CreateNotificationChannel(ctx, domain.NotificationChannel{
		Name:      "ops-hook",
		Kind:      domain.NotifyKindGenericWebhook,
		Enabled:   true,
		TargetURL: "https://hooks.example.invalid/notify",
		Events:    []string{domain.NotifyEventPREjected},
	})
	if err != nil {
		t.Fatalf("CreateNotificationChannel: %v", err)
	}

	adminActor := &auth.Actor{
		UserID:       u.ID,
		Username:     "root-admin",
		Role:         auth.RoleAdmin,
		AuthMethod:   "jwt",
		SessionKind:  "web",
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	}
	scopedAdminActor := &auth.Actor{
		UserID:       u.ID,
		Username:     "scoped-admin",
		Role:         auth.RoleAdmin,
		AuthMethod:   "api_token",
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
		AllowedRepos: []string{"acme/*"},
	}

	return tenantFixture{
		srv:       srv,
		st:        st,
		pm:        pm,
		adminCtx:  auth.WithActor(ctx, adminActor),
		scopedCtx: auth.WithActor(ctx, scopedAdminActor),
		userID:    u.ID,
		roleID:    r.ID,
		chanID:    ch.ID,
	}
}

func seedTenantQueueAndEvents(ctx context.Context, t *testing.T, st *sqlite.Store, now time.Time) {
	t.Helper()
	// Open items
	for _, it := range []domain.QueueItem{
		{RepoFullName: "acme/web", PRNumber: 1, BaseBranch: "trunk", HeadBranch: "feat/a", HeadSHA: "aaa", Title: "Acme open", State: domain.StateQueued, EnqueuedAt: now.Add(-10 * time.Minute)},
		{RepoFullName: "other/secret", PRNumber: 2, BaseBranch: "main", HeadBranch: "feat/b", HeadSHA: "bbb", Title: "Secret open", State: domain.StateWaitingCI, EnqueuedAt: now.Add(-15 * time.Minute)},
	} {
		if _, err := st.UpsertQueueItem(ctx, it); err != nil {
			t.Fatalf("UpsertQueueItem(%s): %v", it.RepoFullName, err)
		}
	}
	// Terminal items + flaky observations
	for _, it := range []domain.QueueItem{
		{
			RepoFullName: "acme/web", PRNumber: 10, BaseBranch: "trunk", HeadBranch: "fix/a", HeadSHA: "a10", Title: "Acme merged",
			State: domain.StateMerged, MergedByQueue: true, EnqueuedAt: now.Add(-1 * time.Hour), CompletedAt: now.Add(-30 * time.Minute),
			CIObservation: domain.CIObservation{Reason: "ci_failed", ObservedAt: now.Add(-35 * time.Minute), FailedJobs: []domain.FailedJobSummary{{Name: "acme-flake"}}},
		},
		{
			RepoFullName: "other/secret", PRNumber: 20, BaseBranch: "main", HeadBranch: "fix/b", HeadSHA: "b20", Title: "Secret ejected",
			State: domain.StateEjected, EjectCategory: domain.EjectCategory("ci_failed"), EnqueuedAt: now.Add(-1 * time.Hour), CompletedAt: now.Add(-20 * time.Minute),
			CIObservation: domain.CIObservation{Reason: "ci_failed", ObservedAt: now.Add(-25 * time.Minute), FailedJobs: []domain.FailedJobSummary{{Name: "secret-flake"}}},
		},
	} {
		if _, err := st.UpsertQueueItem(ctx, it); err != nil {
			t.Fatalf("UpsertQueueItem terminal(%s): %v", it.RepoFullName, err)
		}
	}
	// Events
	for _, ev := range []domain.AuditEvent{
		{RepoFullName: "acme/web", PRNumber: 10, Kind: string(domain.QueueEventMerged), Message: "merged", CreatedAt: now.Add(-30 * time.Minute)},
		{RepoFullName: "other/secret", PRNumber: 20, Kind: string(domain.QueueEventEjected), Message: "ejected", CreatedAt: now.Add(-20 * time.Minute)},
	} {
		if err := st.AppendEvent(ctx, ev); err != nil {
			t.Fatalf("AppendEvent(%s): %v", ev.RepoFullName, err)
		}
	}
	// Webhook deliveries
	for _, d := range []domain.WebhookDelivery{
		{DeliveryID: "wh-acme", Event: "pull_request", RepoFullName: "acme/web", Outcome: "accepted", PayloadJSON: `{"ok":true}`, CreatedAt: now.Add(-5 * time.Minute)},
		{DeliveryID: "wh-other", Event: "pull_request", RepoFullName: "other/secret", Outcome: "accepted", PayloadJSON: `{"secret":true}`, CreatedAt: now.Add(-4 * time.Minute)},
	} {
		if err := st.AppendWebhookDelivery(ctx, d); err != nil {
			t.Fatalf("AppendWebhookDelivery(%s): %v", d.RepoFullName, err)
		}
	}
}

func assertForbiddenErr(t *testing.T, name string, err error) {
	t.Helper()
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("%s: expected domain.ErrForbidden for repo-scoped actor, got %v", name, err)
	}
}

func TestAuthorizeGlobalRejectsRepoScopedCredentials(t *testing.T) {
	fx := newTenantIsolationFixture(t)
	assertGlobalPolicyAndAccessOpsForbidden(t, fx)
	assertGlobalSystemAndNotifyOpsForbidden(t, fx)
	assertNamingAndBundleScoping(t, fx)
}

func assertGlobalPolicyAndAccessOpsForbidden(t *testing.T, fx tenantFixture) {
	t.Helper()
	gp := fx.pm.Global()
	_, err := fx.srv.UpdateGlobalPolicy(fx.scopedCtx, generated.UpdateGlobalPolicyRequestObject{
		Body: &generated.GlobalPolicy{Version: gp.Version, Enabled: true},
	})
	assertForbiddenErr(t, "UpdateGlobalPolicy", err)

	_, err = fx.srv.UpsertRunnerPool(fx.scopedCtx, generated.UpsertRunnerPoolRequestObject{
		Name: "p1", Body: &generated.RunnerPool{Name: "p1", MaxActive: 1, Enabled: true, RepoPatterns: []string{"acme/*"}},
	})
	assertForbiddenErr(t, "UpsertRunnerPool", err)

	_, err = fx.srv.DeleteRunnerPool(fx.scopedCtx, generated.DeleteRunnerPoolRequestObject{Name: "p1"})
	assertForbiddenErr(t, "DeleteRunnerPool", err)

	_, err = fx.srv.ReconcileAllRepos(fx.scopedCtx, generated.ReconcileAllReposRequestObject{})
	assertForbiddenErr(t, "ReconcileAllRepos", err)

	_, err = fx.srv.CreateUser(fx.scopedCtx, generated.CreateUserRequestObject{Body: &generated.CreateUserRequest{Username: "newu", Role: "viewer"}})
	assertForbiddenErr(t, "CreateUser", err)

	_, err = fx.srv.UpdateUser(fx.scopedCtx, generated.UpdateUserRequestObject{ID: fx.userID, Body: &generated.UpdateUserRequest{Role: "operator"}})
	assertForbiddenErr(t, "UpdateUser", err)

	_, err = fx.srv.DeleteUser(fx.scopedCtx, generated.DeleteUserRequestObject{ID: fx.userID})
	assertForbiddenErr(t, "DeleteUser", err)

	_, err = fx.srv.CreateRole(fx.scopedCtx, generated.CreateRoleRequestObject{Body: &generated.CreateRoleRequest{Slug: "r2", Name: "R2"}})
	assertForbiddenErr(t, "CreateRole", err)

	_, err = fx.srv.UpdateRole(fx.scopedCtx, generated.UpdateRoleRequestObject{ID: fx.roleID, Body: &generated.UpdateRoleRequest{Name: strPtr("Renamed")}})
	assertForbiddenErr(t, "UpdateRole", err)

	_, err = fx.srv.DeleteRole(fx.scopedCtx, generated.DeleteRoleRequestObject{ID: fx.roleID})
	assertForbiddenErr(t, "DeleteRole", err)

	_, err = fx.srv.SetRolePermissions(fx.scopedCtx, generated.SetRolePermissionsRequestObject{ID: fx.roleID, Body: &generated.SetRolePermissionsRequest{Permissions: []string{"dashboard.read"}}})
	assertForbiddenErr(t, "SetRolePermissions", err)
}

func assertGlobalSystemAndNotifyOpsForbidden(t *testing.T, fx tenantFixture) {
	t.Helper()
	_, err := fx.srv.UpdateSystemSettings(fx.scopedCtx, generated.UpdateSystemSettingsRequestObject{Body: &generated.SystemSettingsUpdateRequest{ExpectedVersion: 1}})
	assertForbiddenErr(t, "UpdateSystemSettings", err)

	_, err = fx.srv.CreateSystemBackup(fx.scopedCtx, generated.CreateSystemBackupRequestObject{})
	assertForbiddenErr(t, "CreateSystemBackup", err)

	backupsResp, err := fx.srv.ListSystemBackups(fx.scopedCtx, generated.ListSystemBackupsRequestObject{})
	if err != nil {
		t.Fatalf("ListSystemBackups unexpected err: %v", err)
	}
	if _, ok := backupsResp.(generated.ListSystemBackups403JSONResponse); !ok {
		t.Fatalf("ListSystemBackups: expected 403 response for repo-scoped actor, got %T", backupsResp)
	}

	_, err = fx.srv.CreateNotificationChannel(fx.scopedCtx, generated.CreateNotificationChannelRequestObject{Body: &generated.NotificationChannelRequest{Name: "c2", Kind: generated.NotificationChannelKind("generic_webhook"), Enabled: true, Events: []generated.NotificationEventType{}}})
	assertForbiddenErr(t, "CreateNotificationChannel", err)

	_, err = fx.srv.UpdateNotificationChannel(fx.scopedCtx, generated.UpdateNotificationChannelRequestObject{ID: fx.chanID, Body: &generated.NotificationChannelRequest{Name: "ops-hook", Kind: generated.NotificationChannelKind("generic_webhook"), Enabled: true, Events: []generated.NotificationEventType{}}})
	assertForbiddenErr(t, "UpdateNotificationChannel", err)

	_, err = fx.srv.DeleteNotificationChannel(fx.scopedCtx, generated.DeleteNotificationChannelRequestObject{ID: fx.chanID})
	assertForbiddenErr(t, "DeleteNotificationChannel", err)

	_, err = fx.srv.TestNotificationChannel(fx.scopedCtx, generated.TestNotificationChannelRequestObject{ID: fx.chanID})
	assertForbiddenErr(t, "TestNotificationChannel", err)

	_, err = fx.srv.ApplySystemUpdate(fx.scopedCtx, generated.ApplySystemUpdateRequestObject{})
	assertForbiddenErr(t, "ApplySystemUpdate", err)
}

func assertNamingAndBundleScoping(t *testing.T, fx tenantFixture) {
	t.Helper()
	_, err := fx.srv.UpdateNaming(fx.scopedCtx, generated.UpdateNamingRequestObject{
		Body: &generated.UpdateNamingRequest{Scope: generated.UpdateNamingRequestScopeGlobal},
	})
	assertForbiddenErr(t, "UpdateNaming(global)", err)

	otherRepo := "other/secret"
	_, err = fx.srv.UpdateNaming(fx.scopedCtx, generated.UpdateNamingRequestObject{
		Body: &generated.UpdateNamingRequest{Scope: generated.UpdateNamingRequestScopeRepo, Repo: &otherRepo},
	})
	assertForbiddenErr(t, "UpdateNaming(out-of-scope repo)", err)

	acmeRepo := "acme/web"
	dry := true
	namingOK, err := fx.srv.UpdateNaming(fx.scopedCtx, generated.UpdateNamingRequestObject{
		Body: &generated.UpdateNamingRequest{Scope: generated.UpdateNamingRequestScopeRepo, Repo: &acmeRepo, DryRun: &dry},
	})
	if err != nil {
		t.Fatalf("UpdateNaming(in-scope repo): %v", err)
	}
	if _, ok := namingOK.(generated.UpdateNaming200JSONResponse); !ok {
		t.Fatalf("UpdateNaming(in-scope repo): expected 200, got %T", namingOK)
	}

	unfilteredBundle, err := fx.srv.CreateDiagnosticsBundle(fx.scopedCtx, generated.CreateDiagnosticsBundleRequestObject{})
	if err != nil {
		t.Fatalf("CreateDiagnosticsBundle(unfiltered) err: %v", err)
	}
	if _, ok := unfilteredBundle.(generated.CreateDiagnosticsBundle403JSONResponse); !ok {
		t.Fatalf("expected 403 for unfiltered CreateDiagnosticsBundle, got %T", unfilteredBundle)
	}

	outBundle, err := fx.srv.CreateDiagnosticsBundle(fx.scopedCtx, generated.CreateDiagnosticsBundleRequestObject{
		Body: &generated.DiagnosticsBundleRequest{Repo: &otherRepo},
	})
	if err != nil {
		t.Fatalf("CreateDiagnosticsBundle(out-of-scope) err: %v", err)
	}
	if _, ok := outBundle.(generated.CreateDiagnosticsBundle403JSONResponse); !ok {
		t.Fatalf("expected 403 for out-of-scope CreateDiagnosticsBundle, got %T", outBundle)
	}

	inBundle, err := fx.srv.CreateDiagnosticsBundle(fx.scopedCtx, generated.CreateDiagnosticsBundleRequestObject{
		Body: &generated.DiagnosticsBundleRequest{Repo: &acmeRepo},
	})
	if err != nil {
		t.Fatalf("CreateDiagnosticsBundle(in-scope) err: %v", err)
	}
	if _, ok := inBundle.(generated.CreateDiagnosticsBundle200JSONResponse); !ok {
		t.Fatalf("expected 200 for in-scope CreateDiagnosticsBundle, got %T", inBundle)
	}
}

func TestAllowedReposTenantIsolationAcrossAllReadEndpoints(t *testing.T) {
	fx := newTenantIsolationFixture(t)
	assertQueueEventAndDeliveryReadIsolation(t, fx)
	assertAnalyticsRepoAndRunnerReadIsolation(t, fx)
}

func assertQueueEventAndDeliveryReadIsolation(t *testing.T, fx tenantFixture) {
	t.Helper()
	qResp, err := fx.srv.ListQueues(fx.scopedCtx, generated.ListQueuesRequestObject{})
	if err != nil {
		t.Fatalf("ListQueues: %v", err)
	}
	if queues := qResp.(generated.ListQueues200JSONResponse).Queues; len(queues) != 1 || queues[0].RepoFullName != "acme/web" {
		t.Fatalf("ListQueues leaked out-of-scope repos: %+v", queues)
	}

	hResp, err := fx.srv.ListQueueHistory(fx.scopedCtx, generated.ListQueueHistoryRequestObject{})
	if err != nil {
		t.Fatalf("ListQueueHistory: %v", err)
	}
	if hist := hResp.(generated.ListQueueHistory200JSONResponse); hist.Total != 1 || len(hist.Items) != 1 || hist.Items[0].RepoFullName != "acme/web" {
		t.Fatalf("ListQueueHistory leaked out-of-scope items: %+v", hist)
	}

	eResp, err := fx.srv.ListEvents(fx.scopedCtx, generated.ListEventsRequestObject{})
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	if evs := eResp.(generated.ListEvents200JSONResponse); evs.Total != 1 || len(evs.Events) != 1 || evs.Events[0].RepoFullName != "acme/web" {
		t.Fatalf("ListEvents leaked out-of-scope events: %+v", evs)
	}

	wResp, err := fx.srv.ListWebhookDeliveries(fx.scopedCtx, generated.ListWebhookDeliveriesRequestObject{})
	if err != nil {
		t.Fatalf("ListWebhookDeliveries: %v", err)
	}
	if wh := wResp.(generated.ListWebhookDeliveries200JSONResponse); wh.Total != 1 || len(wh.Deliveries) != 1 || *wh.Deliveries[0].RepoFullName != "acme/web" {
		t.Fatalf("ListWebhookDeliveries leaked out-of-scope deliveries: %+v", wh)
	}
}

func assertAnalyticsRepoAndRunnerReadIsolation(t *testing.T, fx tenantFixture) {
	t.Helper()
	aResp, err := fx.srv.GetAnalytics(fx.scopedCtx, generated.GetAnalyticsRequestObject{})
	if err != nil {
		t.Fatalf("GetAnalytics: %v", err)
	}
	an := aResp.(generated.GetAnalytics200JSONResponse)
	if an.Summary.MergedByQueue != 1 || an.Summary.EjectedTotal != 0 || len(an.Repos) != 1 || an.Repos[0].RepoFullName != "acme/web" || an.Webhook.Received24H != 1 {
		t.Fatalf("GetAnalytics leaked out-of-scope data: summary=%+v repos=%+v wh=%+v", an.Summary, an.Repos, an.Webhook)
	}
	otherRepo := "other/secret"
	if _, err := fx.srv.GetAnalytics(fx.scopedCtx, generated.GetAnalyticsRequestObject{Params: generated.GetAnalyticsParams{Repo: &otherRepo}}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("GetAnalytics(other/secret) expected ErrForbidden, got %v", err)
	}

	fResp, err := fx.srv.GetFlakyJobs(fx.scopedCtx, generated.GetFlakyJobsRequestObject{})
	if err != nil {
		t.Fatalf("GetFlakyJobs: %v", err)
	}
	if flaky := fResp.(generated.GetFlakyJobs200JSONResponse); len(flaky.Jobs) != 1 || flaky.Jobs[0].RepoFullName != "acme/web" || flaky.Jobs[0].JobName != "acme-flake" {
		t.Fatalf("GetFlakyJobs leaked out-of-scope jobs: %+v", flaky.Jobs)
	}

	rResp, err := fx.srv.ListRepos(fx.scopedCtx, generated.ListReposRequestObject{})
	if err != nil {
		t.Fatalf("ListRepos: %v", err)
	}
	if repos := rResp.(generated.ListRepos200JSONResponse).Repos; len(repos) != 1 || repos[0].FullName != "acme/web" {
		t.Fatalf("ListRepos leaked out-of-scope repos: %+v", repos)
	}

	ovResp, err := fx.srv.ListRepoOverrides(fx.scopedCtx, generated.ListRepoOverridesRequestObject{})
	if err != nil {
		t.Fatalf("ListRepoOverrides: %v", err)
	}
	if ovs := ovResp.(generated.ListRepoOverrides200JSONResponse).Overrides; len(ovs) != 1 || ovs[0].RepoFullName != "acme/web" {
		t.Fatalf("ListRepoOverrides leaked out-of-scope overrides: %+v", ovs)
	}

	oResp, err := fx.srv.GetOverview(fx.scopedCtx, generated.GetOverviewRequestObject{})
	if err != nil {
		t.Fatalf("GetOverview: %v", err)
	}
	if ov := oResp.(generated.GetOverview200JSONResponse); ov.ActiveHeads != 0 || ov.TotalQueued != 1 || ov.Merged24H != 1 || ov.Ejected24H != 0 || *ov.ManagedRepos != 1 || *ov.WebhookReceived24H != 1 {
		t.Fatalf("GetOverview leaked out-of-scope metrics: %+v", ov)
	}

	runResp, err := fx.srv.ListRunners(fx.scopedCtx, generated.ListRunnersRequestObject{})
	if err != nil {
		t.Fatalf("ListRunners: %v", err)
	}
	if topo := runResp.(generated.ListRunners200JSONResponse); len(topo.RepoBacklogs) != 1 || topo.RepoBacklogs[0].RepoFullName != "acme/web" || topo.WaitingJobsTotal != 2 || topo.RunningJobsTotal != 1 {
		t.Fatalf("ListRunners leaked out-of-scope backlogs: %+v", topo)
	}
}

func TestStreamTopicAccessRequiresUsersManage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	rawStore := sqlite.OpenTest(t)
	broker := realtime.NewBroker(realtime.WithCoalesceWindow(10 * time.Millisecond))
	defer broker.Close()

	st := realtime.ObserveStore(rawStore, broker)
	fc := stubForge{}
	pm, err := policy.NewManager(ctx, st, fc, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := scheduler.NewEngine(st, fc, pm, nil, logger)
	srv := handler.NewServer("test", "http://forge.local", "admin-secret", st, pm, eng, nil).
		WithRealtimeBroker(broker).
		WithStreamHeartbeat(50 * time.Millisecond)
	r := router.New(srv, nil, httpresponse.NewWriter(logger), router.Options{WebEnabled: false})
	ts := httptest.NewServer(r)
	defer ts.Close()

	viewerTok := mustCreateStreamAPIToken(t, srv, rawStore, "viewer-stream", auth.RoleViewer, nil)
	streamCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(streamCtx, http.MethodGet, ts.URL+"/api/v1/stream", nil)
	req.Header.Set("Authorization", "Bearer "+viewerTok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("viewer stream GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	frame := readNextSSEFrame(t, bufio.NewReader(resp.Body))
	var payload struct {
		Topics []string `json:"topics"`
	}
	if err := json.Unmarshal([]byte(frame.data), &payload); err != nil {
		t.Fatalf("unmarshal connected frame: %v", err)
	}
	if slices.Contains(payload.Topics, string(realtime.TopicAccess)) {
		t.Fatalf("viewer must NOT receive TopicAccess in SSE stream, got %v", payload.Topics)
	}
	if !slices.Contains(payload.Topics, string(realtime.TopicOverview)) {
		t.Fatalf("viewer should receive TopicOverview, got %v", payload.Topics)
	}
}

func TestRouterReturns403WhenCredentialRoleCannotBeResolved(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	fc := stubForge{}
	pm, err := policy.NewManager(ctx, st, fc, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := scheduler.NewEngine(st, fc, pm, nil, logger)
	srv := handler.NewServer("test", "http://forge.local", "admin-secret", st, pm, eng, nil)
	r := router.New(srv, nil, httpresponse.NewWriter(logger), router.Options{WebEnabled: false})

	adminUser, err := st.EnsureBreakGlassUser(ctx)
	if err != nil {
		t.Fatalf("EnsureBreakGlassUser: %v", err)
	}
	customRole, err := st.CreateRole(ctx, domain.RoleRecord{Slug: "temp-role", Name: "Temp", Rank: 15}, []string{"dashboard.read", "queues.read"})
	if err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	srv.AuthService().InvalidateRoleCache()

	webAdmin := auth.Actor{
		UserID:       adminUser.ID,
		Username:     adminUser.Username,
		Role:         auth.RoleAdmin,
		AuthMethod:   "jwt",
		SessionKind:  "web",
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	}
	_, plainTok, err := srv.AuthService().CreateScopedAPIToken(ctx, webAdmin, "temp-tok", auth.Role(customRole.Slug), nil, nil, 0)
	if err != nil {
		t.Fatalf("CreateScopedAPIToken: %v", err)
	}

	// Simulate an orphaned role slug (e.g. legacy DB row) by removing role directly in SQL and invalidating cache.
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM roles WHERE id = ?`, customRole.ID); err != nil {
		t.Fatalf("delete role directly: %v", err)
	}
	srv.AuthService().InvalidateRoleCache()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/queues", nil)
	req.Header.Set("Authorization", "Bearer "+plainTok)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for unresolvable roleCap, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func strPtr(v string) *string { return &v }
