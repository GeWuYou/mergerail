package sqlite

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

func TestSQLiteListEventsSorting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := OpenTest(t)

	t0 := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	fixtures := []domain.AuditEvent{
		{ID: "0195b4e2-3d9a-7000-8000-000000000001", RepoFullName: "zeta/repo", PRNumber: 1, Kind: "merged", Actor: "charlie", Message: "m1", CreatedAt: t0},
		{ID: "0195b4e2-3d9a-7000-8000-000000000002", RepoFullName: "alpha/repo", PRNumber: 2, Kind: "enqueued", Actor: "alice", Message: "m2", CreatedAt: t0.Add(time.Minute)},
		{ID: "0195b4e2-3d9a-7000-8000-000000000003", RepoFullName: "Beta/repo", PRNumber: 3, Kind: "ejected", Actor: "Bob", Message: "m3", CreatedAt: t0.Add(time.Minute)},
	}
	for _, ev := range fixtures {
		if err := st.AppendEvent(ctx, ev); err != nil {
			t.Fatalf("AppendEvent: %v", err)
		}
	}

	cases := []struct {
		sortBy  string
		sortDir string
		wantPRs []int
	}{
		{"", "", []int{3, 2, 1}},          // default time desc, tie-breaker id DESC (3 before 2)
		{"time", "asc", []int{1, 3, 2}},   // earliest first, tie-breaker id DESC (3 before 2)
		{"repo", "asc", []int{2, 3, 1}},   // alpha, Beta, zeta (case-insensitive)
		{"repo", "desc", []int{1, 3, 2}},  // zeta, Beta, alpha
		{"kind", "asc", []int{3, 2, 1}},   // ejected, enqueued, merged
		{"kind", "desc", []int{1, 2, 3}},  // merged, enqueued, ejected
		{"actor", "asc", []int{2, 3, 1}},  // alice, Bob, charlie
		{"actor", "desc", []int{1, 3, 2}}, // charlie, Bob, alice
	}
	for _, tc := range cases {
		evs, total, err := st.ListEvents(ctx, store.EventFilter{Limit: 10, SortBy: tc.sortBy, SortDir: tc.sortDir})
		if err != nil || total != 3 {
			t.Fatalf("ListEvents(%s,%s): total=%d err=%v", tc.sortBy, tc.sortDir, total, err)
		}
		got := []int{evs[0].PRNumber, evs[1].PRNumber, evs[2].PRNumber}
		if !slices.Equal(got, tc.wantPRs) {
			t.Fatalf("ListEvents(%s,%s) order=%v, want %v", tc.sortBy, tc.sortDir, got, tc.wantPRs)
		}
	}
}

func TestSQLiteListSecurityAuditsSorting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := OpenTest(t)

	t0 := time.Date(2026, 5, 2, 10, 0, 0, 0, time.UTC)
	fixtures := []domain.SecurityAuditLog{
		{
			ID: "0195b4e2-3d9a-7000-8000-000000000011", Category: domain.AuditCategorySystem, Action: "system.update",
			Result: domain.AuditResultSuccess, ActorType: domain.AuditActorSystem, ActorName: "",
			TargetType: "system", TargetID: "v2", Summary: "s1", CreatedAt: t0,
		},
		{
			ID: "0195b4e2-3d9a-7000-8000-000000000012", Category: domain.AuditCategoryAccess, Action: "api_token.created",
			Result: domain.AuditResultDenied, ActorType: domain.AuditActorUser, ActorName: "alice",
			TargetType: "api_token", TargetID: "tok-b", Summary: "s2", CreatedAt: t0.Add(time.Minute),
		},
		{
			ID: "0195b4e2-3d9a-7000-8000-000000000013", Category: domain.AuditCategoryPolicy, Action: "policy.updated",
			Result: domain.AuditResultFailed, ActorType: domain.AuditActorUser, ActorName: "bob",
			TargetType: "policy", TargetID: "global", Summary: "s3", CreatedAt: t0.Add(time.Minute),
		},
	}
	for _, rec := range fixtures {
		if err := st.AppendSecurityAudit(ctx, rec); err != nil {
			t.Fatalf("AppendSecurityAudit: %v", err)
		}
	}

	cases := []struct {
		sortBy  string
		sortDir string
		wantIDs []string
	}{
		{"", "", []string{fixtures[2].ID, fixtures[1].ID, fixtures[0].ID}},
		{"time", "asc", []string{fixtures[0].ID, fixtures[2].ID, fixtures[1].ID}},
		{"category", "asc", []string{fixtures[1].ID, fixtures[2].ID, fixtures[0].ID}},  // access, policy, system
		{"category", "desc", []string{fixtures[0].ID, fixtures[2].ID, fixtures[1].ID}}, // system, policy, access
		{"action", "asc", []string{fixtures[1].ID, fixtures[2].ID, fixtures[0].ID}},    // api_token.created, policy.updated, system.update
		{"action", "desc", []string{fixtures[0].ID, fixtures[2].ID, fixtures[1].ID}},
		{"outcome", "asc", []string{fixtures[1].ID, fixtures[2].ID, fixtures[0].ID}}, // denied, failed, success
		{"outcome", "desc", []string{fixtures[0].ID, fixtures[2].ID, fixtures[1].ID}},
		{"actor", "asc", []string{fixtures[1].ID, fixtures[2].ID, fixtures[0].ID}}, // alice, bob, system (fallback from empty actor_name)
		{"actor", "desc", []string{fixtures[0].ID, fixtures[2].ID, fixtures[1].ID}},
		{"target", "asc", []string{fixtures[1].ID, fixtures[2].ID, fixtures[0].ID}}, // api_token, policy, system
		{"target", "desc", []string{fixtures[0].ID, fixtures[2].ID, fixtures[1].ID}},
	}
	for _, tc := range cases {
		items, total, err := st.ListSecurityAudits(ctx, domain.SecurityAuditFilter{Limit: 10, SortBy: tc.sortBy, SortDir: tc.sortDir})
		if err != nil || total != 3 {
			t.Fatalf("ListSecurityAudits(%s,%s): total=%d err=%v", tc.sortBy, tc.sortDir, total, err)
		}
		got := []string{items[0].ID, items[1].ID, items[2].ID}
		if !slices.Equal(got, tc.wantIDs) {
			t.Fatalf("ListSecurityAudits(%s,%s) order=%v, want %v", tc.sortBy, tc.sortDir, got, tc.wantIDs)
		}
	}
}

func TestSQLiteListTerminalQueueItemsSortingIncludingNullLastDuration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := OpenTest(t)

	t0 := time.Date(2026, 5, 3, 10, 0, 0, 0, time.UTC)
	items := []domain.QueueItem{
		{
			ID: "0195b4e2-3d9a-7000-8000-000000000021", RepoFullName: "acme/app", PRNumber: 30, BaseBranch: "main",
			HeadBranch: "b30", HeadSHA: "s30", Title: "Slow PR", State: domain.StateMerged,
			EnqueuedAt: t0, CompletedAt: t0.Add(300 * time.Second), UpdatedAt: t0.Add(300 * time.Second),
		},
		{
			ID: "0195b4e2-3d9a-7000-8000-000000000022", RepoFullName: "acme/app", PRNumber: 10, BaseBranch: "main",
			HeadBranch: "b10", HeadSHA: "s10", Title: "Fast PR", State: domain.StateEjected,
			EnqueuedAt: t0, CompletedAt: t0.Add(60 * time.Second), UpdatedAt: t0.Add(60 * time.Second),
		},
		{
			ID: "0195b4e2-3d9a-7000-8000-000000000023", RepoFullName: "acme/app", PRNumber: 20, BaseBranch: "main",
			HeadBranch: "b20", HeadSHA: "s20", Title: "Removed without completed_at (NULL duration)", State: domain.StateRemoved,
			EnqueuedAt: t0, UpdatedAt: t0.Add(400 * time.Second),
		},
		{
			ID: "0195b4e2-3d9a-7000-8000-000000000024", RepoFullName: "acme/app", PRNumber: 40, BaseBranch: "main",
			HeadBranch: "b40", HeadSHA: "s40", Title: "Inverted timestamps (NULL duration)", State: domain.StateMerged,
			EnqueuedAt: t0.Add(200 * time.Second), CompletedAt: t0.Add(100 * time.Second), UpdatedAt: t0.Add(100 * time.Second),
		},
	}
	for _, it := range items {
		if _, err := st.UpsertQueueItem(ctx, it); err != nil {
			t.Fatalf("UpsertQueueItem(#%d): %v", it.PRNumber, err)
		}
	}

	cases := []struct {
		sortBy  string
		sortDir string
		wantPRs []int
	}{
		{"", "", []int{20, 30, 40, 10}},             // completed desc: 400s(updated_at fallback), 300s, 100s, 60s
		{"completed", "asc", []int{10, 40, 30, 20}}, // completed asc
		{"pr", "asc", []int{10, 20, 30, 40}},        // PR number asc
		{"pr", "desc", []int{40, 30, 20, 10}},       // PR number desc
		{"state", "asc", []int{10, 40, 30, 20}},     // EJECTED, MERGED(id 24 before 21), REMOVED
		{"state", "desc", []int{20, 40, 30, 10}},    // REMOVED, MERGED(id 24 before 21), EJECTED
		{"duration", "asc", []int{10, 30, 40, 20}},  // 60s, 300s, then NULL durations LAST (id 24 before 23)
		{"duration", "desc", []int{30, 10, 40, 20}}, // 300s, 60s, then NULL durations LAST (id 24 before 23)
	}
	for _, tc := range cases {
		gotItems, total, err := st.ListTerminalQueueItems(ctx, store.HistoryFilter{Limit: 10, SortBy: tc.sortBy, SortDir: tc.sortDir})
		if err != nil || total != 4 {
			t.Fatalf("ListTerminalQueueItems(%s,%s): total=%d err=%v", tc.sortBy, tc.sortDir, total, err)
		}
		got := []int{gotItems[0].PRNumber, gotItems[1].PRNumber, gotItems[2].PRNumber, gotItems[3].PRNumber}
		if !slices.Equal(got, tc.wantPRs) {
			t.Fatalf("ListTerminalQueueItems(%s,%s) order=%v, want %v", tc.sortBy, tc.sortDir, got, tc.wantPRs)
		}
	}
}

func TestSQLiteListUsersOrderedByUsernameThenID(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := OpenTest(t)

	for _, name := range []string{"zoe", "alice", "charlie", "bob"} {
		if _, err := st.CreateUser(ctx, domain.User{Username: name, Role: "viewer"}); err != nil {
			t.Fatalf("CreateUser(%s): %v", name, err)
		}
	}
	users, err := st.ListUsers(ctx)
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	got := make([]string, 0, len(users))
	for _, u := range users {
		got = append(got, u.Username)
	}
	want := []string{"alice", "bob", "charlie", "zoe"}
	if !slices.Equal(got, want) {
		t.Fatalf("ListUsers order=%v, want %v", got, want)
	}
}
