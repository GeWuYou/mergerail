package store_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/store/postgres"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestStoreConformanceSQLite(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()
	runStoreConformanceSuite(t, st, false)
}

func TestStoreConformancePostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("MERGERAIL_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("MERGERAIL_TEST_POSTGRES_DSN not set; skipping live PostgreSQL conformance suite")
	}
	ctx := context.Background()
	schemaName := fmt.Sprintf("conf_%d", time.Now().UTC().UnixNano())

	adminDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open postgres admin pool: %v", err)
	}
	defer func() { _ = adminDB.Close() }()
	if _, err := adminDB.ExecContext(ctx, `CREATE SCHEMA `+schemaName); err != nil {
		t.Fatalf("create isolated schema %s: %v", schemaName, err)
	}
	defer func() {
		_, _ = adminDB.ExecContext(context.Background(), `DROP SCHEMA IF EXISTS `+schemaName+` CASCADE`)
	}()

	scopedDSN, err := withPostgresSearchPath(dsn, schemaName)
	if err != nil {
		t.Fatalf("build scoped DSN: %v", err)
	}
	st, err := postgres.Open(ctx, scopedDSN)
	if err != nil {
		t.Fatalf("open postgres store: %v", err)
	}
	defer func() { _ = st.Close() }()
	runStoreConformanceSuite(t, st, true)
}

func withPostgresSearchPath(dsn, schema string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func runStoreConformanceSuite(t *testing.T, st store.Store, isPostgres bool) {
	t.Helper()
	t.Run("PolicyAndOverrides", func(t *testing.T) { testConformancePolicyAndOverrides(t, st, isPostgres) })
	t.Run("QueueHistoryAndMetrics", func(t *testing.T) { testConformanceQueueHistoryAndMetrics(t, st) })
	t.Run("EventsAndAuditPagination", func(t *testing.T) { testConformanceEventsAndAuditPagination(t, st) })
	t.Run("RBACUsersAndSessions", func(t *testing.T) { testConformanceRBACUsersAndSessions(t, st) })
	t.Run("OAuthClientsAndNotifications", func(t *testing.T) { testConformanceOAuthClientsAndNotifications(t, st) })
	t.Run("LeasesAndOptionalInterfaces", func(t *testing.T) { testConformanceLeasesAndOptional(t, st) })
}

func testConformancePolicyAndOverrides(t *testing.T, st store.Store, isPostgres bool) {
	ctx := context.Background()
	if err := st.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	gp := domain.DefaultGlobalPolicy()
	if err := st.SeedGlobalPolicy(ctx, gp); err != nil {
		t.Fatalf("SeedGlobalPolicy: %v", err)
	}
	got, err := st.GetGlobalPolicy(ctx)
	if err != nil || got.Version != 1 {
		t.Fatalf("GetGlobalPolicy: got=%+v err=%v", got, err)
	}
	got.DryRun = false
	saved, err := st.SaveGlobalPolicy(ctx, got, 1)
	if err != nil || saved.Version != 2 || saved.DryRun {
		t.Fatalf("SaveGlobalPolicy: saved=%+v err=%v", saved, err)
	}
	if _, err := st.SaveGlobalPolicy(ctx, got, 1); !errors.Is(err, domain.ErrVersionConflict) {
		t.Fatalf("expected ErrVersionConflict, got %v", err)
	}

	// Repo override lower() normalization & case-insensitive upsert collision safety.
	if _, err := st.UpsertRepoOverride(ctx, domain.RepoOverride{RepoFullName: "Acme/App", Paused: true}); err != nil {
		t.Fatalf("UpsertRepoOverride mixed case: %v", err)
	}
	if _, err := st.UpsertRepoOverride(ctx, domain.RepoOverride{RepoFullName: "acme/app", Paused: false}); err != nil {
		t.Fatalf("UpsertRepoOverride lower case: %v", err)
	}
	ov, err := st.GetRepoOverride(ctx, "ACME/APP")
	if err != nil || ov == nil || ov.Paused {
		t.Fatalf("expected updated unpaused override, got %+v err=%v", ov, err)
	}
	if isPostgres {
		list, err := st.ListRepoOverrides(ctx)
		if err != nil || len(list) != 1 || list[0].RepoFullName != "acme/app" {
			t.Fatalf("expected single lower-normalized override row in postgres, got %+v err=%v", list, err)
		}
	}
}

func testConformanceQueueHistoryAndMetrics(t *testing.T, st store.Store) {
	ctx := context.Background()
	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	open1, err := st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/app", PRNumber: 101, BaseBranch: "main", HeadSHA: "sha1",
		State: domain.StateQueued, PriorityWeight: 50, EnqueuedAt: t0, StateEnteredAt: t0, UpdatedAt: t0,
	})
	if err != nil {
		t.Fatalf("UpsertQueueItem open1: %v", err)
	}
	// Terminal items across whole-second and fractional timestamps + eject categories.
	mkTerm := func(repo string, pr int, state domain.QueueState, cat domain.EjectCategory, at time.Time) {
		t.Helper()
		it, err := st.UpsertQueueItem(ctx, domain.QueueItem{
			RepoFullName: repo, PRNumber: pr, BaseBranch: "main", HeadSHA: fmt.Sprintf("sha-%d", pr),
			State: domain.StateQueued, PriorityWeight: 50, EnqueuedAt: at.Add(-time.Minute), StateEnteredAt: at, UpdatedAt: at,
		})
		if err != nil {
			t.Fatalf("UpsertQueueItem %d: %v", pr, err)
		}
		it.State = state
		it.EjectCategory = cat
		it.MergedByQueue = state == domain.StateMerged
		it.PromotedAt = at.Add(-30 * time.Second)
		it.CIStartedAt = at.Add(-20 * time.Second)
		it.CompletedAt = at
		it.UpdatedAt = at
		if err := st.UpdateQueueItem(ctx, it); err != nil {
			t.Fatalf("UpdateQueueItem %d: %v", pr, err)
		}
	}
	mkTerm("acme/app", 201, domain.StateEjected, domain.EjectCIFailed, t0) // exact whole second!
	mkTerm("acme/app", 202, domain.StateEjected, domain.EjectConflict, t0.Add(100*time.Millisecond))
	mkTerm("other/repo", 203, domain.StateMerged, "", t0.Add(200*time.Millisecond))

	// Exact ordering across whole-second vs fractional timestamps!
	hist, total, err := st.ListTerminalQueueItems(ctx, store.HistoryFilter{Limit: 10})
	if err != nil || total != 3 || len(hist) != 3 {
		t.Fatalf("ListTerminalQueueItems all: len=%d total=%d err=%v", len(hist), total, err)
	}
	if hist[0].PRNumber != 203 || hist[1].PRNumber != 202 || hist[2].PRNumber != 201 {
		t.Fatalf("timestamp order broken across whole-second boundary: got PRs [%d, %d, %d]",
			hist[0].PRNumber, hist[1].PRNumber, hist[2].PRNumber)
	}

	// Server-side eject_category filter + allowedRepos scope + pagination.
	ciOnly, ciTotal, err := st.ListTerminalQueueItems(ctx, store.HistoryFilter{
		EjectCategory: string(domain.EjectCIFailed),
		AllowedRepos:  []string{"acme/*"},
		Limit:         10,
	})
	if err != nil || ciTotal != 1 || len(ciOnly) != 1 || ciOnly[0].PRNumber != 201 {
		t.Fatalf("eject_category filter mismatch: items=%+v total=%d err=%v", ciOnly, ciTotal, err)
	}

	// Optional MetricsReader check.
	if mr, ok := st.(store.MetricsReader); ok {
		samples, err := mr.ListCompletedDurationsSince(ctx, &t0, "")
		if err != nil || len(samples) != 3 {
			t.Fatalf("ListCompletedDurationsSince: len=%d err=%v", len(samples), err)
		}
	}

	// Open item lookup.
	gotOpen, err := st.GetOpenQueueItem(ctx, "ACME/APP", 101)
	if err != nil || gotOpen == nil || gotOpen.ID != open1.ID {
		t.Fatalf("GetOpenQueueItem mismatch: got=%+v err=%v", gotOpen, err)
	}
}

func testConformanceEventsAndAuditPagination(t *testing.T, st store.Store) {
	ctx := context.Background()
	base := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC) // exact whole second!
	times := []time.Time{base, base.Add(50 * time.Millisecond), base.Add(150 * time.Millisecond)}
	for i, ts := range times {
		if err := st.AppendEvent(ctx, domain.AuditEvent{
			RepoFullName: "acme/app", PRNumber: i + 1, Kind: "enqueued", Message: fmt.Sprintf("ev-%d", i), CreatedAt: ts,
		}); err != nil {
			t.Fatalf("AppendEvent %d: %v", i, err)
		}
		if err := st.AppendSecurityAudit(ctx, domain.SecurityAuditLog{
			Category: domain.AuditCategoryAccess, Action: domain.AuditActionRoleUpdated,
			Result: domain.AuditResultSuccess, ActorType: domain.AuditActorUser,
			ActorName: "alice", TargetType: "user", TargetID: fmt.Sprintf("u-%d", i),
			Summary: fmt.Sprintf("audit-%d", i), CreatedAt: ts,
		}); err != nil {
			t.Fatalf("AppendSecurityAudit %d: %v", i, err)
		}
	}
	if err := st.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: "other/secret", PRNumber: 99, Kind: "enqueued", Message: "secret", CreatedAt: base.Add(200 * time.Millisecond),
	}); err != nil {
		t.Fatalf("AppendEvent other: %v", err)
	}

	// Keyset cursor pagination on ListEvents with AllowedRepos scoping and FetchExtra.
	p1, total, err := st.ListEvents(ctx, store.EventFilter{AllowedRepos: []string{"acme/*"}, Limit: 2, FetchExtra: true})
	if err != nil || total != 3 || len(p1) != 3 {
		t.Fatalf("ListEvents page1: len=%d total=%d err=%v", len(p1), total, err)
	}
	if p1[0].PRNumber != 3 || p1[1].PRNumber != 2 {
		t.Fatalf("ListEvents page1 wrong order: %+v", p1)
	}
	p2, total2, err := st.ListEvents(ctx, store.EventFilter{
		AllowedRepos:    []string{"acme/*"},
		Limit:           2,
		FetchExtra:      true,
		CursorCreatedAt: p1[1].CreatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z"),
		CursorID:        p1[1].ID,
	})
	if err != nil || total2 != 3 || len(p2) != 1 || p2[0].PRNumber != 1 {
		t.Fatalf("ListEvents page2 cursor mismatch: len=%d total=%d items=%+v err=%v", len(p2), total2, p2, err)
	}

	// Keyset cursor pagination on ListSecurityAudits with query pushdown.
	a1, aTotal, err := st.ListSecurityAudits(ctx, domain.SecurityAuditFilter{Actor: "ALICE", Query: "audit-", Limit: 2, FetchExtra: true})
	if err != nil || aTotal != 3 || len(a1) != 3 {
		t.Fatalf("ListSecurityAudits page1: len=%d total=%d err=%v", len(a1), aTotal, err)
	}
	a2, _, err := st.ListSecurityAudits(ctx, domain.SecurityAuditFilter{
		Actor: "ALICE", Query: "audit-", Limit: 2, FetchExtra: true,
		CursorCreatedAt: a1[1].CreatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z"),
		CursorID:        a1[1].ID,
	})
	if err != nil || len(a2) != 1 || a2[0].TargetID != "u-0" {
		t.Fatalf("ListSecurityAudits page2 cursor mismatch: items=%+v err=%v", a2, err)
	}
}

func testConformanceRBACUsersAndSessions(t *testing.T, st store.Store) {
	ctx := context.Background()

	// Create two admins + verify duplicate username -> ErrUserAlreadyExists.
	admin1, err := st.CreateUser(ctx, domain.User{Username: "AdminOne", Role: "admin"})
	if err != nil {
		t.Fatalf("CreateUser admin1: %v", err)
	}
	if _, err := st.CreateUser(ctx, domain.User{Username: "adminone", Role: "viewer"}); !errors.Is(err, domain.ErrUserAlreadyExists) {
		t.Fatalf("expected ErrUserAlreadyExists, got %v", err)
	}

	// Last active admin protection on UpdateUserRoleAndStatus and DeleteUser.
	if _, err := st.UpdateUserRoleAndStatus(ctx, admin1.ID, "viewer", false); !errors.Is(err, domain.ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin on demote, got %v", err)
	}
	if _, err := st.UpdateUserRoleAndStatus(ctx, admin1.ID, "admin", true); !errors.Is(err, domain.ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin on disable, got %v", err)
	}
	if err := st.DeleteUser(ctx, admin1.ID); !errors.Is(err, domain.ErrLastAdmin) {
		t.Fatalf("expected ErrLastAdmin on delete, got %v", err)
	}

	// Add second admin; disabling first admin succeeds and revokes active auth_sessions!
	admin2, err := st.CreateUser(ctx, domain.User{Username: "admin2", Role: "admin"})
	if err != nil {
		t.Fatalf("CreateUser admin2: %v", err)
	}
	famID, _ := businessid.New()
	if _, err := st.CreateAuthSession(ctx, domain.AuthSession{
		FamilyID: famID, UserID: admin1.ID, TokenHash: "hash-admin1",
		ExpiresAt: time.Now().UTC().Add(time.Hour), SessionKind: "web",
	}); err != nil {
		t.Fatalf("CreateAuthSession: %v", err)
	}
	activeBefore, err := st.ListActiveAuthSessions(ctx, admin1.ID)
	if err != nil || len(activeBefore) != 1 || activeBefore[0].Username != "AdminOne" {
		t.Fatalf("expected active session with joined username, got %+v err=%v", activeBefore, err)
	}
	if _, err := st.UpdateUserRoleAndStatus(ctx, admin1.ID, "admin", true); err != nil {
		t.Fatalf("disable admin1 with admin2 present: %v", err)
	}
	if activeAfter, err := st.ListActiveAuthSessions(ctx, admin1.ID); err != nil || len(activeAfter) != 0 {
		t.Fatalf("expected disabled user sessions revoked, got %+v err=%v", activeAfter, err)
	}
	testConformanceRolesLifecycle(t, st, admin2.ID)
}

func testConformanceRolesLifecycle(t *testing.T, st store.Store, admin2ID string) {
	t.Helper()
	ctx := context.Background()
	adminRole, err := st.GetRoleBySlug(ctx, "admin")
	if err != nil || adminRole == nil {
		t.Fatalf("GetRoleBySlug admin: %v", err)
	}
	if _, err := st.UpdateRole(ctx, domain.RoleRecord{ID: adminRole.ID, Slug: "superadmin", Name: "Admin"}); !errors.Is(err, domain.ErrSystemRoleProtected) {
		t.Fatalf("expected ErrSystemRoleProtected on system slug change, got %v", err)
	}
	if err := st.DeleteRole(ctx, adminRole.ID); !errors.Is(err, domain.ErrSystemRoleProtected) {
		t.Fatalf("expected ErrSystemRoleProtected on system delete, got %v", err)
	}
	if _, err := st.SetRolePermissions(ctx, adminRole.ID, []string{"dashboard.read"}); !errors.Is(err, domain.ErrAdminLockout) {
		t.Fatalf("expected ErrAdminLockout, got %v", err)
	}

	customRole, err := st.CreateRole(ctx, domain.RoleRecord{Slug: "release_ops", Name: "Release Ops", Rank: 25}, []string{"queues.read"})
	if err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	tok, err := st.CreateAPIToken(ctx, domain.APIToken{
		Name: "rel-tok", UserID: admin2ID, Role: "release_ops", TokenPrefix: "mrk_rel", TokenHash: "hash-rel",
	})
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}
	if err := st.DeleteRole(ctx, customRole.ID); !errors.Is(err, domain.ErrRoleInUse) {
		t.Fatalf("expected ErrRoleInUse while active token references role, got %v", err)
	}
	renamed, err := st.UpdateRole(ctx, domain.RoleRecord{ID: customRole.ID, Slug: "release_mgr", Name: "Release Mgr", Rank: 25})
	if err != nil || renamed.Slug != "release_mgr" {
		t.Fatalf("UpdateRole rename: %+v err=%v", renamed, err)
	}
	tokAfter, err := st.FindAPITokenByID(ctx, tok.ID)
	if err != nil || tokAfter == nil || tokAfter.Role != "release_mgr" {
		t.Fatalf("expected api_token role cascaded to release_mgr, got %+v err=%v", tokAfter, err)
	}
	if err := st.RevokeAPIToken(ctx, tok.ID, admin2ID, true); err != nil {
		t.Fatalf("RevokeAPIToken: %v", err)
	}
	if err := st.DeleteRole(ctx, customRole.ID); err != nil {
		t.Fatalf("DeleteRole after token revoked: %v", err)
	}
}

func testConformanceOAuthClientsAndNotifications(t *testing.T, st store.Store) {
	ctx := context.Background()
	now := time.Now().UTC()
	for i := range 4 {
		if _, err := st.CreateOAuthClient(ctx, domain.OAuthClient{
			ClientID:                fmt.Sprintf("cli-%d", i),
			ClientName:              fmt.Sprintf("Client %d", i),
			RedirectURIs:            []string{"http://127.0.0.1/cb"},
			TokenEndpointAuthMethod: "none",
			CreatedAt:               now.Add(-time.Duration(4-i) * time.Minute),
			LastUsedAt:              now.Add(-time.Duration(4-i) * time.Minute),
		}); err != nil {
			t.Fatalf("CreateOAuthClient %d: %v", i, err)
		}
	}
	// Enforce maxKeep = 2 without time expiry.
	if err := st.PruneOAuthClients(ctx, time.Time{}, 2); err != nil {
		t.Fatalf("PruneOAuthClients: %v", err)
	}
	if old, _ := st.GetOAuthClientByID(ctx, "cli-0"); old != nil {
		t.Fatalf("expected oldest client cli-0 pruned by maxKeep=2, got %+v", old)
	}
	if newest, _ := st.GetOAuthClientByID(ctx, "cli-3"); newest == nil {
		t.Fatal("expected newest client cli-3 retained by maxKeep=2")
	}

	// Notification channels & paginated deliveries.
	ch, err := st.CreateNotificationChannel(ctx, domain.NotificationChannel{
		Name: "ops-webhook", Kind: domain.NotifyKindGenericWebhook, Enabled: true,
		TargetURL: "https://hooks.example.com/mr", Events: []string{"pr_ejected"},
	})
	if err != nil {
		t.Fatalf("CreateNotificationChannel: %v", err)
	}
	if _, err := st.CreateNotificationChannel(ctx, domain.NotificationChannel{
		Name: "OPS-WEBHOOK", Kind: domain.NotifyKindGenericWebhook, Enabled: true,
		TargetURL: "https://hooks.example.com/mr2", Events: []string{"pr_ejected"},
	}); !errors.Is(err, domain.ErrNotificationChannelAlreadyExists) {
		t.Fatalf("expected ErrNotificationChannelAlreadyExists, got %v", err)
	}
	for i := range 3 {
		if err := st.AppendNotificationDelivery(ctx, domain.NotificationDelivery{
			ChannelID: ch.ID, ChannelName: ch.Name, ChannelKind: ch.Kind,
			Event: "pr_ejected", RepoFullName: "acme/app", Status: domain.NotifyDeliveryStatusSent,
			HTTPStatus: 200, Attempts: 1, CreatedAt: now.Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatalf("AppendNotificationDelivery %d: %v", i, err)
		}
	}
	dels, dTotal, err := st.ListNotificationDeliveries(ctx, domain.NotificationDeliveryFilter{
		ChannelID: ch.ID, RepoFullName: "acme", Limit: 2, Offset: 1,
	})
	if err != nil || dTotal != 3 || len(dels) != 2 {
		t.Fatalf("ListNotificationDeliveries pagination mismatch: len=%d total=%d err=%v", len(dels), dTotal, err)
	}
}

func testConformanceLeasesAndOptional(t *testing.T, st store.Store) {
	ctx := context.Background()
	ls, ok := st.(store.LeaseStore)
	if !ok {
		t.Fatal("store must implement store.LeaseStore")
	}
	key := "conformance:leader"
	l1, acq1, err := ls.AcquireOrRenewLease(ctx, key, "node-a", 150*time.Millisecond, time.Time{})
	if err != nil || !acq1 || l1.FencingToken != 1 {
		t.Fatalf("acquire node-a: lease=%+v acq=%v err=%v", l1, acq1, err)
	}
	_, acq2, err := ls.AcquireOrRenewLease(ctx, key, "node-b", 150*time.Millisecond, time.Time{})
	if err != nil || acq2 {
		t.Fatalf("node-b must not steal active lease: acq=%v err=%v", acq2, err)
	}
	if err := ls.ReleaseLease(ctx, key, "node-a"); err != nil {
		t.Fatalf("ReleaseLease: %v", err)
	}
	l2, acq3, err := ls.AcquireOrRenewLease(ctx, key, "node-b", 5*time.Second, time.Time{})
	if err != nil || !acq3 || l2.FencingToken != 2 {
		t.Fatalf("node-b takeover after release: lease=%+v acq=%v err=%v", l2, acq3, err)
	}
	validA, err := ls.CheckLeaseFencing(ctx, key, "node-a", l1.FencingToken, time.Time{})
	if err != nil || validA {
		t.Fatalf("stale node-a fencing must be false: valid=%v err=%v", validA, err)
	}
	validB, err := ls.CheckLeaseFencing(ctx, key, "node-b", l2.FencingToken, time.Time{})
	if err != nil || !validB {
		t.Fatalf("active node-b fencing must be true: valid=%v err=%v", validB, err)
	}
	testConformanceOptionalInterfaces(t, st)
}

func testConformanceOptionalInterfaces(t *testing.T, st store.Store) {
	t.Helper()
	ctx := context.Background()
	if tracker, ok := st.(store.KnownRepoChangeTracker); ok {
		ch1, err := tracker.UpsertKnownRepoTrackingChange(ctx, domain.KnownRepo{FullName: "acme/app", DefaultBranch: "main"})
		if err != nil || !ch1 {
			t.Fatalf("first UpsertKnownRepoTrackingChange should report changed=true: %v %v", ch1, err)
		}
		ch2, err := tracker.UpsertKnownRepoTrackingChange(ctx, domain.KnownRepo{FullName: "acme/app", DefaultBranch: "main"})
		if err != nil || ch2 {
			t.Fatalf("identical UpsertKnownRepoTrackingChange should report changed=false: %v %v", ch2, err)
		}
	}
	if hm, ok := st.(store.HistoryMaintainer); ok {
		if err := hm.Optimize(ctx); err != nil {
			t.Fatalf("Optimize: %v", err)
		}
	}
}
