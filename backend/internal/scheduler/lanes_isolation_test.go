package scheduler

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

func TestLanes_PriorityPreemptionIsolatedByBranchAndLane(t *testing.T) {
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.BatchEnabled = true
	gp.BatchMaxSize = 3
	gp.BatchMinWaitSec = 0
	gp.PreemptOnUrgent = true
	gp.CancelSupersededMainCI = false

	pools := []domain.RunnerPool{{
		Name: "mono-pool", Enabled: true, MaxActive: 4, RepoPatterns: []string{"acme/*"},
	}}
	eng, lff, st := newLaneTestHarness(t, gp, pools, testMonorepoLanes(), true)
	eng.WithGitBuilder(newStaticBatchBuilder(lff.fakeForge, ""))

	lff.addRepo("acme/mono", "main-0")
	q := []forge.Label{{ID: 1, Name: "merge-queue"}}
	urgent := []forge.Label{{ID: 1, Name: "merge-queue"}, {ID: 2, Name: "priority/urgent"}}
	now := eng.now()
	ctx := context.Background()

	beBatch, err := st.CreateBatch(ctx, domain.QueueBatch{
		RepoFullName: "acme/mono", BaseBranch: "main", Lane: "backend", BaseSHA: "main-0",
		BatchBranch: "mq-batch-be", BatchPRNumber: 901, BatchHeadSHA: "be-sha",
		State: domain.BatchMerging, MemberPRs: []int{1}, CreatedAt: now, StateEnteredAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	feBatch, err := st.CreateBatch(ctx, domain.QueueBatch{
		RepoFullName: "acme/mono", BaseBranch: "main", Lane: "frontend", BaseSHA: "main-0",
		BatchBranch: "mq-batch-fe", BatchPRNumber: 902, BatchHeadSHA: "fe-sha",
		State: domain.BatchWaitingCI, MemberPRs: []int{2}, CreatedAt: now, StateEnteredAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}

	_, _ = st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/mono", PRNumber: 1, BaseBranch: "main", Lane: "backend", HeadSHA: "h1",
		State: domain.StateMerging, BatchID: beBatch.ID, PriorityWeight: 50, EnqueuedAt: now, StateEnteredAt: now, UpdatedAt: now,
	})
	_, _ = st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/mono", PRNumber: 2, BaseBranch: "main", Lane: "frontend", HeadSHA: "h2",
		State: domain.StateWaitingCI, BatchID: feBatch.ID, PriorityWeight: 50, EnqueuedAt: now, StateEnteredAt: now, UpdatedAt: now,
	})
	_, _ = st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/mono", PRNumber: 3, BaseBranch: "main", Lane: "backend", HeadSHA: "h3",
		State: domain.StateQueued, PriorityWeight: domain.PriorityUrgent, EnqueuedAt: now.Add(time.Second), StateEnteredAt: now, UpdatedAt: now,
	})
	_, _ = st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/mono", PRNumber: 4, BaseBranch: "main", Lane: "frontend", HeadSHA: "h4",
		State: domain.StateQueued, PriorityWeight: domain.PriorityUrgent, EnqueuedAt: now.Add(2 * time.Second), StateEnteredAt: now, UpdatedAt: now,
	})
	lff.addPR("acme/mono", forge.PullRequest{Number: 1, BaseBranch: "main", HeadSHA: "h1", Labels: q})
	lff.addPR("acme/mono", forge.PullRequest{Number: 2, BaseBranch: "main", HeadSHA: "h2", Labels: q})
	lff.addPR("acme/mono", forge.PullRequest{Number: 3, BaseBranch: "main", HeadSHA: "h3", Labels: urgent})
	lff.addPR("acme/mono", forge.PullRequest{Number: 4, BaseBranch: "main", HeadSHA: "h4", Labels: urgent})

	eff := eng.policy.Effective(ctx, "acme", "mono", "main")
	eng.maybePreemptForUrgent(ctx, "acme", "mono", eff)

	active, err := st.ListActiveBatchesByRepo(ctx, "acme/mono")
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 1 || active[0].ID != beBatch.ID {
		t.Fatalf("expected frontend batch preempted while backend MERGING batch stayed intact, got %+v", active)
	}
	if !slices.Contains(lff.closedPulls, feBatch.BatchPRNumber) || slices.Contains(lff.closedPulls, beBatch.BatchPRNumber) {
		t.Fatalf("expected only frontend batch PR closed, got closed=%v", lff.closedPulls)
	}
}

func TestLanes_QueuedPRCICancellationSparesDisjointLanes(t *testing.T) {
	items := []domain.QueueItem{
		{PRNumber: 1, BaseBranch: "main", Lane: "backend", HeadSHA: "sha-be-active", State: domain.StateWaitingCI},
		{PRNumber: 2, BaseBranch: "main", Lane: "backend", HeadSHA: "sha-be-queued", State: domain.StateQueued},
		{PRNumber: 3, BaseBranch: "main", Lane: "frontend", HeadSHA: "sha-fe-queued", State: domain.StateQueued},
		{PRNumber: 4, BaseBranch: "main", Lane: domain.LaneShared, HeadSHA: "sha-shared-queued", State: domain.StateQueued},
	}
	preempted := preemptedItemsBySHA(items, nil)
	if _, ok := preempted["sha-be-queued"]; !ok {
		t.Fatalf("expected same-lane queued PR #2 marked for CI cancellation: %+v", preempted)
	}
	if _, ok := preempted["sha-shared-queued"]; !ok {
		t.Fatalf("expected shared-barrier queued PR #4 marked for CI cancellation: %+v", preempted)
	}
	if _, ok := preempted["sha-fe-queued"]; ok {
		t.Fatalf("disjoint frontend queued PR #3 must NOT have CI cancelled while backend is active: %+v", preempted)
	}
}

func TestLanes_PRETAAndQueuePositionsIsolatedByBranchAndLane(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	eng, _, _, st := newTestHarness(t, gp, nil)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)

	addMerged := func(pr int, lane string, ciSec int) {
		t.Helper()
		completedAt := now.Add(-time.Hour)
		_, err := st.UpsertQueueItem(ctx, domain.QueueItem{
			RepoFullName:   "acme/mono",
			PRNumber:       pr,
			BaseBranch:     "main",
			Lane:           lane,
			State:          domain.StateMerged,
			MergedByQueue:  true,
			EnqueuedAt:     completedAt.Add(-time.Duration(ciSec+10) * time.Second),
			CIStartedAt:    completedAt.Add(-time.Duration(ciSec) * time.Second),
			CompletedAt:    completedAt,
			StateEnteredAt: completedAt,
			UpdatedAt:      completedAt,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	addMerged(101, "backend", 600)
	addMerged(102, "frontend", 60)

	if got := eng.repoBranchLaneP50CISec(ctx, "acme/mono", "main", "backend", now); got != 600 {
		t.Fatalf("backend P50 = %d, want 600", got)
	}
	if got := eng.repoBranchLaneP50CISec(ctx, "acme/mono", "main", "frontend", now); got != 60 {
		t.Fatalf("frontend P50 = %d, want 60", got)
	}

	open := []domain.QueueItem{
		{PRNumber: 1, BaseBranch: "main", Lane: "backend", State: domain.StateWaitingCI, PriorityWeight: 50, EnqueuedAt: now},
		{PRNumber: 2, BaseBranch: "main", Lane: "backend", State: domain.StateQueued, PriorityWeight: 50, EnqueuedAt: now.Add(time.Second)},
		{PRNumber: 3, BaseBranch: "main", Lane: "frontend", State: domain.StateQueued, PriorityWeight: 50, EnqueuedAt: now.Add(2 * time.Second)},
	}
	pos := computeQueuePositions(open, nil)
	if pos[2].Position != 2 || pos[2].Total != 2 {
		t.Fatalf("expected backend PR #2 at #2 of 2, got %+v", pos[2])
	}
	if pos[3].Position != 1 || pos[3].Total != 1 {
		t.Fatalf("expected frontend PR #3 at #1 of 1 in its own lane, got %+v", pos[3])
	}
}

func TestLanes_SpeculativeTrainAndBisectCapIsolatedByLane(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	eng, _, _, st := newTestHarness(t, gp, nil)
	now := eng.now()

	eng.setBisectCap("acme/mono", "main", "backend", 2)
	eng.setBatchRetryBackoff("acme/mono", "main", "backend", now.Add(time.Minute))
	if got := eng.getBisectCap("acme/mono", "main", "backend"); got != 2 {
		t.Fatalf("backend bisectCap = %d, want 2", got)
	}
	if got := eng.getBisectCap("acme/mono", "main", "frontend"); got != 0 {
		t.Fatalf("frontend bisectCap leaked from backend: %d", got)
	}
	if rem := eng.batchRetryBackoffRemaining("acme/mono", "main", "frontend", now); rem != 0 {
		t.Fatalf("frontend backoff leaked from backend: %v", rem)
	}

	beSlot1, err := st.CreateBatch(ctx, domain.QueueBatch{
		RepoFullName: "acme/mono", BaseBranch: "main", Lane: "backend", BaseSHA: "be-merged-sha",
		BatchBranch: "mq-batch-be-1", BatchPRNumber: 501, BatchHeadSHA: "be-slot1-sha",
		TrainPosition: 1, InitialTrainPosition: 1, State: domain.BatchWaitingCI, MemberPRs: []int{11},
		CreatedAt: now, StateEnteredAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	feSlot1, err := st.CreateBatch(ctx, domain.QueueBatch{
		RepoFullName: "acme/mono", BaseBranch: "main", Lane: "frontend", BaseSHA: "fe-slot0-sha",
		BatchBranch: "mq-batch-fe-1", BatchPRNumber: 502, BatchHeadSHA: "fe-slot1-sha",
		TrainPosition: 1, InitialTrainPosition: 1, State: domain.BatchWaitingCI, MemberPRs: []int{21},
		CreatedAt: now, StateEnteredAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}

	eng.promoteSpeculativeTrain(ctx, "acme", "mono", "main", "backend", "be-merged-sha", nil)

	batches, err := st.ListActiveBatchesByRepo(ctx, "acme/mono")
	if err != nil || len(batches) != 2 {
		t.Fatalf("expected both lane batches active, got %+v err=%v", batches, err)
	}
	byID := map[string]domain.QueueBatch{batches[0].ID: batches[0], batches[1].ID: batches[1]}
	if byID[beSlot1.ID].TrainPosition != 0 {
		t.Fatalf("expected backend slot 1 promoted to 0, got %d", byID[beSlot1.ID].TrainPosition)
	}
	if byID[feSlot1.ID].TrainPosition != 1 {
		t.Fatalf("expected frontend slot 1 untouched at 1, got %d", byID[feSlot1.ID].TrainPosition)
	}
}
