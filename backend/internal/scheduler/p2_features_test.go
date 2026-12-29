package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func TestSQLiteInstanceLeaseFencingAndFailover(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()

	ff := newFakeForge()
	pm, err := policy.NewManager(ctx, st, ff, nil)
	if err != nil {
		t.Fatalf("policy manager: %v", err)
	}

	t0 := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	engA := NewEngine(st, ff, pm, nil, nil).WithLeaderLease("replica-a", 30*time.Second)
	engA.now = func() time.Time { return t0 }
	engB := NewEngine(st, ff, pm, nil, nil).WithLeaderLease("replica-b", 30*time.Second)
	engB.now = func() time.Time { return t0 }

	// Replica A acquires token 1.
	if !engA.EnsureLeaderLease(ctx) {
		t.Fatal("replica-a expected to acquire leader lease")
	}
	stA := engA.LeaderStatus()
	if !stA.IsLeader || stA.FencingToken != 1 {
		t.Fatalf("unexpected replica-a status: %+v", stA)
	}

	// Replica B cannot steal while active.
	if engB.EnsureLeaderLease(ctx) {
		t.Fatal("replica-b must not steal active lease")
	}
	if engB.CheckFencingToken(ctx) {
		t.Fatal("replica-b CheckFencingToken must return false while standby")
	}

	// Replica A renews and preserves fencing token 1.
	t1 := t0.Add(10 * time.Second)
	engA.now = func() time.Time { return t1 }
	if !engA.EnsureLeaderLease(ctx) || engA.LeaderStatus().FencingToken != 1 {
		t.Fatalf("renewal should keep fencing token 1, got %+v", engA.LeaderStatus())
	}

	// After TTL expiry, Replica B takes over with monotonically incremented fencing token 2!
	t2 := t1.Add(35 * time.Second)
	engB.now = func() time.Time { return t2 }
	engA.now = func() time.Time { return t2 }
	if !engB.EnsureLeaderLease(ctx) {
		t.Fatal("replica-b expected to acquire expired lease")
	}
	if engB.LeaderStatus().FencingToken != 2 {
		t.Fatalf("expected fencing token 2 after handover, got %d", engB.LeaderStatus().FencingToken)
	}

	// Stale Replica A fails fencing check!
	if engA.CheckFencingToken(ctx) {
		t.Fatal("stale replica-a must fail fencing check after failover")
	}
}

type codeownersFakeForge struct {
	*fakeForge
	files     map[string][]byte
	pullFiles map[string][]string
}

func (f *codeownersFakeForge) GetFileContent(_ context.Context, owner, repo, path, ref string) ([]byte, bool, error) {
	b, ok := f.files[owner+"/"+repo+":"+path+"@"+ref]
	return b, ok, nil
}

func (f *codeownersFakeForge) ListPullFiles(_ context.Context, owner, repo string, number int) ([]string, error) {
	key := owner + "/" + repo + "#" + itoaInt(number)
	return append([]string(nil), f.pullFiles[key]...), nil
}

func TestPolicyRulesEvaluationWithCodeownersAndDryRun(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()

	ff := &codeownersFakeForge{
		fakeForge: newFakeForge(),
		files: map[string][]byte{
			"org/app:CODEOWNERS@main": []byte("/payments/** @org/payments-team\n"),
		},
		pullFiles: map[string][]string{},
	}
	ff.pullFiles["org/app#5"] = []string{"payments/ledger.go"}

	pm, err := policy.NewManager(ctx, st, ff, nil)
	if err != nil {
		t.Fatalf("policy manager: %v", err)
	}

	holdTrue := true
	prioUrgent := 2
	extraApp := 2
	rules := []domain.PolicyRule{
		{
			Name: "payments-guard",
			Match: domain.PolicyRuleMatch{
				BaseBranches: []string{"main"},
				Codeowners:   []string{"@org/payments-team"},
			},
			Actions: domain.PolicyRuleActions{
				PriorityWeight: &prioUrgent,
				Lane:           "payments",
				ExtraApprovals: &extraApp,
				RequiredChecks: []string{"pci-audit"},
			},
		},
		{
			Name: "hold-migrations",
			Match: domain.PolicyRuleMatch{
				Paths: []string{"db/migrations/**"},
			},
			Actions: domain.PolicyRuleActions{
				AutoHold:       &holdTrue,
				AutoHoldReason: "DBA sign-off required",
			},
		},
	}

	eng := NewEngine(st, ff, pm, nil, nil)
	eval, owners, err := eng.EvaluateRulesDryRun(
		ctx,
		"org/app",
		"main",
		[]string{"payments/ledger.go"},
		[]string{"merge-queue"},
		nil,
		"",
		rules,
	)
	if err != nil {
		t.Fatalf("EvaluateRulesDryRun: %v", err)
	}
	if len(owners) != 1 || owners[0] != "@org/payments-team" {
		t.Fatalf("expected resolved codeowners [@org/payments-team], got %v", owners)
	}
	if len(eval.MatchedRules) != 1 || eval.MatchedRules[0] != "payments-guard" {
		t.Fatalf("expected payments-guard match, got %v", eval.MatchedRules)
	}
	if eval.Lane != "payments" || eval.ExtraApprovals != 2 || eval.PriorityWeight == nil || *eval.PriorityWeight != 2 {
		t.Fatalf("unexpected rule actions: %+v", eval)
	}

	// Verify AutoHold blocks PR eligibility in scheduler.
	eff := domain.EffectivePolicy{GlobalPolicy: domain.DefaultGlobalPolicy()}
	eff.Rules = rules
	pr := forge.PullRequest{
		Number:     6,
		State:      "open",
		BaseBranch: "main",
		Labels:     []forge.Label{{Name: "merge-queue"}},
	}
	ff.pullFiles["org/app#6"] = []string{"db/migrations/001_drop.sql"}
	eligible, reason := eng.isPREligible(ctx, "org", "app", "main", eff, pr)
	if eligible || reason != "DBA sign-off required" {
		t.Fatalf("expected auto_hold ineligibility, got eligible=%v reason=%q", eligible, reason)
	}
}
