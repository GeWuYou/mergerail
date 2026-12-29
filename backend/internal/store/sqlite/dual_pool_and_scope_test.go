package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

func TestSQLiteDualPoolAndQueryParamPragmas(t *testing.T) {
	ctx := context.Background()
	dbFile := filepath.Join(t.TempDir(), "dual-pool.db")
	// Path intentionally contains query parameters to verify WAL/busy_timeout/foreign_keys still apply.
	dsnWithQuery := "file:" + dbFile + "?cache=shared"

	st, err := Open(ctx, dsnWithQuery)
	if err != nil {
		t.Fatalf("Open(%q): %v", dsnWithQuery, err)
	}
	defer func() { _ = st.Close() }()

	if st.ReadDB() == st.DB() {
		t.Fatal("expected distinct readDB and writeDB pools for file-backed SQLite")
	}

	var journalMode string
	if err := st.DB().QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected journal_mode=wal, got %q", journalMode)
	}

	var busyTimeout int
	if err := st.DB().QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&busyTimeout); err != nil {
		t.Fatalf("PRAGMA busy_timeout: %v", err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("expected busy_timeout=5000, got %d", busyTimeout)
	}

	var fk int
	if err := st.DB().QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}

	var queryOnly int
	if err := st.ReadDB().QueryRowContext(ctx, `PRAGMA query_only`).Scan(&queryOnly); err != nil {
		t.Fatalf("PRAGMA query_only on readDB: %v", err)
	}
	if queryOnly != 1 {
		t.Fatalf("expected readDB query_only=1, got %d", queryOnly)
	}

	// Verify readDB rejects mutations.
	if _, err := st.ReadDB().ExecContext(ctx, `DELETE FROM roles`); err == nil {
		t.Fatal("expected write on readDB to fail with query_only=ON")
	}

	// Verify concurrent reads succeed while a write transaction is open on writeDB.
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	var wg sync.WaitGroup
	errCh := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, qErr := st.ListRoles(ctx); qErr != nil {
				errCh <- qErr
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for qErr := range errCh {
		t.Fatalf("concurrent readDB ListRoles failed while write tx open: %v", qErr)
	}
}

func TestRBACDeleteBlockedByActiveCredentialsAndRenameCascades(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "rbac-cred.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	owner, err := st.CreateUser(ctx, domain.User{Username: "alice", Role: "admin"})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	role, err := st.CreateRole(ctx, domain.RoleRecord{
		Slug: "qa-bot",
		Name: "QA Bot",
		Rank: 15,
	}, []string{"dashboard.read", "queues.read"})
	if err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	future := time.Now().UTC().Add(24 * time.Hour)
	tok, err := st.CreateAPIToken(ctx, domain.APIToken{
		Name:        "qa-ci",
		UserID:      owner.ID,
		Role:        role.Slug,
		TokenPrefix: "mrk_qaci1234",
		TokenHash:   "hash-qa-1",
		ExpiresAt:   &future,
	})
	if err != nil {
		t.Fatalf("CreateAPIToken: %v", err)
	}

	// DeleteRole must fail closed while an active API token references the role.
	if err := st.DeleteRole(ctx, role.ID); !errors.Is(err, domain.ErrRoleInUse) {
		t.Fatalf("expected ErrRoleInUse while active API token exists, got %v", err)
	}

	// Also attach an active auth_session with role_cap = role.Slug.
	sess, err := st.CreateAuthSession(ctx, domain.AuthSession{
		FamilyID:    "0195b4e2-3d9a-7000-8000-000000001111",
		UserID:      owner.ID,
		TokenHash:   "sess-hash-qa-1",
		ExpiresAt:   future,
		SessionKind: "cli",
		RoleCap:     role.Slug,
	})
	if err != nil {
		t.Fatalf("CreateAuthSession: %v", err)
	}

	// Renaming role slug must cascade atomically to api_tokens and auth_sessions.
	renamed, err := st.UpdateRole(ctx, domain.RoleRecord{
		ID:   role.ID,
		Slug: "qa-automation",
		Name: "QA Automation",
		Rank: 15,
	})
	if err != nil {
		t.Fatalf("UpdateRole rename: %v", err)
	}
	if renamed.Slug != "qa-automation" {
		t.Fatalf("expected renamed slug qa-automation, got %q", renamed.Slug)
	}

	reloadedTok, err := st.FindAPITokenByID(ctx, tok.ID)
	if err != nil || reloadedTok == nil || reloadedTok.Role != "qa-automation" {
		t.Fatalf("expected api_token role cascaded to qa-automation, got %+v err=%v", reloadedTok, err)
	}
	fam, err := st.GetAuthSessionFamilyStatus(ctx, sess.FamilyID)
	if err != nil || fam == nil || fam.RoleCap != "qa-automation" {
		t.Fatalf("expected auth_session role_cap cascaded to qa-automation, got %+v err=%v", fam, err)
	}

	// Revoke token -> DeleteRole must still fail while active session references role.
	if err := st.RevokeAPIToken(ctx, tok.ID, owner.ID, true); err != nil {
		t.Fatalf("RevokeAPIToken: %v", err)
	}
	if err := st.DeleteRole(ctx, role.ID); !errors.Is(err, domain.ErrRoleInUse) {
		t.Fatalf("expected ErrRoleInUse while active auth_session exists, got %v", err)
	}

	// Revoke session -> DeleteRole now succeeds.
	if err := st.RevokeAuthSessionFamily(ctx, sess.FamilyID); err != nil {
		t.Fatalf("RevokeAuthSessionFamily: %v", err)
	}
	if err := st.DeleteRole(ctx, role.ID); err != nil {
		t.Fatalf("expected DeleteRole to succeed after credentials revoked, got %v", err)
	}
}

func TestAllowedReposSQLPushdownParity(t *testing.T) {
	ctx := context.Background()
	st, err := Open(ctx, filepath.Join(t.TempDir(), "scope-sql.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = st.Close() }()

	repos := []string{
		"acme/web",
		"ACME/api-v2",
		"acme/sub/nested",
		"beta/service-1",
		"beta/service-12",
		"gamma/core",
	}
	for i, repo := range repos {
		if err := st.UpsertKnownRepo(ctx, domain.KnownRepo{FullName: repo, DefaultBranch: "main"}); err != nil {
			t.Fatalf("UpsertKnownRepo(%s): %v", repo, err)
		}
		if err := st.AppendEvent(ctx, domain.AuditEvent{
			RepoFullName: repo,
			PRNumber:     i + 1,
			Kind:         string(domain.QueueEventEnqueued),
			Message:      "enqueued",
		}); err != nil {
			t.Fatalf("AppendEvent(%s): %v", repo, err)
		}
	}

	patternSets := [][]string{
		{"acme/*"},
		{"beta/service-?"},
		{"acme/web", "gamma/*"},
		{"acme/sub/*"},
		{"*/*"},
	}
	for _, patterns := range patternSets {
		assertAllowedReposParity(ctx, t, st, repos, patterns)
	}
}

func assertAllowedReposParity(ctx context.Context, t *testing.T, st *Store, repos, patterns []string) {
	t.Helper()
	known, err := st.ListKnownReposScoped(ctx, patterns)
	if err != nil {
		t.Fatalf("ListKnownReposScoped(%v): %v", patterns, err)
	}
	wantCount := 0
	for _, r := range repos {
		if domain.MatchAnyRepoPattern(patterns, r) {
			wantCount++
		}
	}
	if len(known) != wantCount {
		t.Fatalf("patterns=%v: ListKnownReposScoped got %d rows (%+v), want %d", patterns, len(known), known, wantCount)
	}
	evs, total, err := st.ListEvents(ctx, store.EventFilter{AllowedRepos: patterns, Limit: 50})
	if err != nil {
		t.Fatalf("ListEvents(%v): %v", patterns, err)
	}
	if total != wantCount || len(evs) != wantCount {
		t.Fatalf("patterns=%v: ListEvents got len=%d total=%d, want %d", patterns, len(evs), total, wantCount)
	}
}
