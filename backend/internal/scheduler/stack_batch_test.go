package scheduler

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/gitops"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func setupStackedBatchFixture(t *testing.T) (*sqlite.Store, *fakeForge, *Engine) {
	t.Helper()
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.BatchEnabled = true
	gp.BatchMinWaitSec = 0
	gp.RequiredChecksMode = "any_success"

	st := sqlite.OpenTest(t)
	if err := st.SeedGlobalPolicy(ctx, gp); err != nil {
		t.Fatal(err)
	}
	ff := newFakeForge()
	ff.addRepo("acme/app", "main-0")
	q := []forge.Label{{ID: 1, Name: "merge-queue"}}
	ff.addPR("acme/app", forge.PullRequest{
		Number: 1, State: "open", BaseBranch: "main", HeadBranch: "feat-a",
		HeadSHA: "sha-a", MergeBase: "main-0", Mergeable: true, Labels: q,
	})
	ff.addPR("acme/app", forge.PullRequest{
		Number: 2, State: "open", BaseBranch: "feat-a", HeadBranch: "feat-b",
		HeadSHA: "sha-b", MergeBase: "sha-a", Mergeable: true, Labels: q,
	})

	gb := &fakeGitBuilder{
		fn: func(_ context.Context, req gitops.BuildBatchRequest) (gitops.BuildBatchResult, error) {
			sha := "batch-sha-" + req.BatchBranch
			ff.mu.Lock()
			ff.branches[req.Owner+"/"+req.Repo+":"+req.BatchBranch] = sha
			ff.mu.Unlock()
			var included []gitops.BuiltMember
			for _, it := range req.Items {
				included = append(included, gitops.BuiltMember{
					PRNumber:  it.PRNumber,
					HeadSHA:   it.HeadSHA,
					CommitSHA: fmt.Sprintf("mc-%d", it.PRNumber),
				})
			}
			return gitops.BuildBatchResult{BatchHeadSHA: sha, Included: included}, nil
		},
	}
	pm, err := policy.NewManager(ctx, st, ff, nil)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(st, ff, pm, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).
		WithGitBuilder(gb)
	_, _ = eng.ProbeForge(ctx)
	return st, ff, eng
}

func TestStackedPRAtomicBatchStaysActiveAcrossTicksAndMerges(t *testing.T) {
	ctx := context.Background()
	st, ff, eng := setupStackedBatchFixture(t)

	// Tick 1: Discover 2-PR stack and start atomic batch [1, 2] onto main.
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile tick 1: %v", err)
	}
	batches1, err := st.ListActiveBatchesByRepo(ctx, "acme/app")
	if err != nil || len(batches1) != 1 || batches1[0].State != domain.BatchWaitingCI {
		t.Fatalf("tick 1 expected 1 active WAITING_CI stacked batch, got %+v err=%v", batches1, err)
	}
	batchID := batches1[0].ID
	if len(batches1[0].MemberPRs) != 2 || batches1[0].MemberPRs[0] != 1 || batches1[0].MemberPRs[1] != 2 {
		t.Fatalf("expected stacked batch members [1, 2], got %v", batches1[0].MemberPRs)
	}

	// Tick 2 (CI pending): batch MUST stay active (no abort loop on PR #2 BaseBranch == "feat-a").
	ff.setStatus("acme/app", batches1[0].BatchHeadSHA, "ci/unit", "pending")
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile tick 2: %v", err)
	}
	batches2, err := st.ListActiveBatchesByRepo(ctx, "acme/app")
	if err != nil || len(batches2) != 1 || batches2[0].ID != batchID || batches2[0].State != domain.BatchWaitingCI {
		t.Fatalf("tick 2 stacked batch must remain active without aborting: got %+v err=%v", batches2, err)
	}

	// Tick 3 (CI green): batch merges via fast-forward and finalizes both PR #1 and PR #2.
	ff.setStatus("acme/app", batches1[0].BatchHeadSHA, "ci/unit", "success")
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile tick 3: %v", err)
	}
	assertStackedBatchMergedCleanly(t, st)
}

func assertStackedBatchMergedCleanly(t *testing.T, st *sqlite.Store) {
	t.Helper()
	ctx := context.Background()
	if activeAfter, err := st.ListActiveBatchesByRepo(ctx, "acme/app"); err != nil || len(activeAfter) != 0 {
		t.Fatalf("tick 3 expected 0 active batches after merge, got %+v err=%v", activeAfter, err)
	}
	if openItems, err := st.ListOpenQueueItemsByRepo(ctx, "acme/app"); err != nil || len(openItems) != 0 {
		t.Fatalf("tick 3 expected both stacked PRs finalized (0 open), got %+v err=%v", openItems, err)
	}
	history, totalHist, err := st.ListTerminalQueueItems(ctx, store.HistoryFilter{RepoFullName: "acme/app", State: string(domain.StateMerged), Limit: 10})
	if err != nil || totalHist != 2 || len(history) != 2 {
		t.Fatalf("expected 2 merged terminal items in history, got total=%d len=%d err=%v", totalHist, len(history), err)
	}
	if allBatches, err := st.ListBatchesSince(ctx, nil, "acme/app"); err != nil || len(allBatches) != 1 || allBatches[0].State != domain.BatchMerged {
		t.Fatalf("expected exactly 1 MERGED batch (zero aborts), got %+v err=%v", allBatches, err)
	}
}

func TestStackedPRBatchAbortsIfChildRetargetsToUnrelatedBranch(t *testing.T) {
	ctx := context.Background()
	st, ff, eng := setupStackedBatchFixture(t)

	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	// Mutate PR #2's base branch to an unrelated branch -> must abort the stacked batch.
	ff.mu.Lock()
	ff.pulls["acme/app#2"].BaseBranch = "other-branch"
	ff.mu.Unlock()

	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	allBatches, _ := st.ListBatchesSince(ctx, nil, "acme/app")
	if len(allBatches) == 0 || allBatches[0].State != domain.BatchAborted {
		t.Fatalf("expected stacked batch aborted when child retargets to unrelated branch, got %+v", allBatches)
	}
}
