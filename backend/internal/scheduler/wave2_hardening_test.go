package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

func TestWave2FlakyRetrySlashAwareGlob(t *testing.T) {
	eff := domain.EffectivePolicy{
		GlobalPolicy: domain.GlobalPolicy{
			CIFlakyRetryMax:         2,
			CIFlakyRetryJobPatterns: []string{"*Browser acceptance*"},
		},
	}
	if !isFlakyRetryEligible(eff, 0, []forge.ActionJob{{Name: "CI / Browser acceptance"}}) {
		t.Fatal("expected *Browser acceptance* to match slash-containing job name CI / Browser acceptance")
	}
	if isFlakyRetryEligible(eff, 0, []forge.ActionJob{{Name: "CI / Unit tests"}}) {
		t.Fatal("did not expect non-matching job to be eligible for flaky retry")
	}
}

func TestWave2QuarantinedChecksFallbackAndVerifiedMode(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	eff := domain.EffectivePolicy{
		GlobalPolicy: domain.GlobalPolicy{
			CIAppearTimeoutSec: 60,
			QuarantinedChecks: []domain.QuarantinedCheck{
				{Name: "*flaky-e2e*"},
			},
		},
	}
	// Fallback mode: failing or pending quarantined check must not block passing checks.
	statuses := map[string]forge.CommitStatus{
		"CI / unit":      {Context: "CI / unit", Status: "success"},
		"CI / flaky-e2e": {Context: "CI / flaky-e2e", Status: "pending"},
	}
	eval := evaluateFallbackChecks(statuses, nil, "abc1234", now, nil, eff, now)
	if eval.Outcome != ChecksPassed {
		t.Fatalf("expected ChecksPassed when only quarantined check is pending, got %+v", eval)
	}
	// Fallback action run matching quarantine must not fail the PR.
	if _, failed := findFailedActionRun([]forge.ActionRun{{ID: 1, Path: ".github/workflows/flaky-e2e.yml", Conclusion: "failure"}}, eff, now); failed {
		t.Fatal("expected quarantined action run not to fail findFailedActionRun")
	}
}

func TestWave2RedMainRejectsEmptyHeadBranchAndStackLaneAggregation(t *testing.T) {
	runs := []forge.ActionRun{
		{ID: 1, RunNumber: 10, Event: "push", Status: "completed", Conclusion: "failure", HeadBranch: "", Path: "ci.yml"},
		{ID: 2, RunNumber: 11, Event: "push", Status: "completed", Conclusion: "success", HeadBranch: "main", Path: "ci.yml"},
	}
	latest := latestCompletedDefaultPushRuns(runs, "main", nil)
	if len(latest) != 1 || latest[0].ID != 2 {
		t.Fatalf("expected empty HeadBranch run ignored and main run #2 returned, got %+v", latest)
	}

	// Stack spanning backend + shared must aggregate to LaneShared.
	if got := aggregateStackLane([]domain.QueueItem{{Lane: "backend"}, {Lane: domain.LaneShared}}); got != domain.LaneShared {
		t.Fatalf("expected LaneShared, got %q", got)
	}
	if got := aggregateStackLane([]domain.QueueItem{{Lane: "backend"}, {Lane: "frontend"}}); got != domain.LaneShared {
		t.Fatalf("expected cross-lane stack to aggregate to LaneShared, got %q", got)
	}
	if got := aggregateStackLane([]domain.QueueItem{{Lane: "backend"}, {Lane: "backend"}}); got != "backend" {
		t.Fatalf("expected same-lane stack to stay backend, got %q", got)
	}
}

func TestWave2ManualPromoteDoesNotPreemptUrgentAndRateLimitIsTransient(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	gp := domain.DefaultGlobalPolicy()
	gp.Enabled = true
	gp.DryRun = false
	gp.PreemptOnUrgent = true
	eng, _, _, st := newTestHarness(t, gp, nil)
	eng.now = func() time.Time { return now }

	// ManualPromote weight must be strictly above PriorityUrgent so isUrgentQueueItem is false.
	if isUrgentQueueItem(domain.QueueItem{PriorityWeight: domain.PriorityManualPromote}) {
		t.Fatalf("ManualPromote weight %d must not satisfy isUrgentQueueItem", domain.PriorityManualPromote)
	}

	// Rate limit error during serial merge must NOT eject the PR.
	item, err := st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/app", PRNumber: 77, BaseBranch: "main", HeadBranch: "f77", HeadSHA: "h77",
		State: domain.StateMerging, EnqueuedAt: now, StateEnteredAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	rlErr := &domain.RateLimitError{Provider: "github", StatusCode: 403, RetryAfter: 20 * time.Second, Message: "secondary rate limit"}
	eng.handleSerialMergeError(ctx, "acme", "app", domain.EffectivePolicy{}, item, forge.PullRequest{Number: 77}, forge.Branch{Name: "main"}, false, rlErr)
	stillOpen, err := st.GetOpenQueueItem(ctx, "acme/app", 77)
	if err != nil || stillOpen == nil || stillOpen.State != domain.StateMerging {
		t.Fatalf("expected rate-limited PR to remain open in MERGING (never ejected), got %+v err=%v", stillOpen, err)
	}
}
