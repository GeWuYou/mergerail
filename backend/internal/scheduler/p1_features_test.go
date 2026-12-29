package scheduler

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/gitops"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

type tempBranchForge struct {
	*fakeForge
	providerType   string
	refUpdateErr   error
	updatedRefSHA  string
	retargetedBase map[int]string
}

func (f *tempBranchForge) Capabilities() forge.Capabilities {
	return forge.DefaultCapabilities(f.providerType)
}

func (f *tempBranchForge) UpdateBranchRef(_ context.Context, owner, repo, branch, newSHA string, _ bool) error {
	if f.refUpdateErr != nil {
		return f.refUpdateErr
	}
	f.updatedRefSHA = newSHA
	f.mu.Lock()
	defer f.mu.Unlock()
	f.branches[owner+"/"+repo+":"+branch] = newSHA
	return nil
}

func (f *tempBranchForge) UpdatePullBase(_ context.Context, owner, repo string, number int, newBase string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.retargetedBase == nil {
		f.retargetedBase = map[int]string{}
	}
	f.retargetedBase[number] = newBase
	key := fmt.Sprintf("%s/%s#%d", owner, repo, number)
	if pr, ok := f.pulls[key]; ok && pr != nil {
		pr.BaseBranch = newBase
	}
	return nil
}

type fakeDisjointGitBuilder struct {
	fakeGitBuilder
	diffFiles   []string
	carriedHead string
	carryCalls  int
}

func (b *fakeDisjointGitBuilder) DiffChangedFiles(_ context.Context, _, _, _, _, _ string) ([]string, error) {
	return b.diffFiles, nil
}

func (b *fakeDisjointGitBuilder) CarryForwardCandidate(_ context.Context, _ gitops.CarryForwardRequest) (string, error) {
	b.carryCalls++
	return b.carriedHead, nil
}

func TestTempBranchBatchingOnGitHubRefUpdateAndSequentialFallback(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.BatchEnabled = true
	gp.BatchMinWaitSec = 0
	gp.RequiredChecksMode = "any_success"

	st := sqlite.OpenTest(t)
	_ = st.SeedGlobalPolicy(ctx, gp)
	ff := &tempBranchForge{fakeForge: newFakeForge(), providerType: forge.TypeGitHub}
	ff.addRepo("acme/app", "main-0")
	// Note: AllowFastForwardOnlyMerge and AllowManualMerge are FALSE (typical GitHub repo)
	r := ff.repos["acme/app"]
	r.AllowFastForwardOnlyMerge = false
	r.AllowManualMerge = false
	r.AutodetectManualMerge = false
	ff.repos["acme/app"] = r

	q := []forge.Label{{ID: 1, Name: "merge-queue"}}
	ff.addPR("acme/app", forge.PullRequest{Number: 1, HeadBranch: "feat/1", HeadSHA: "h1", MergeBase: "main-0", Mergeable: true, Labels: q})
	ff.addPR("acme/app", forge.PullRequest{Number: 2, HeadBranch: "feat/2", HeadSHA: "h2", MergeBase: "main-0", Mergeable: true, Labels: q})

	gb := &fakeGitBuilder{}
	pm, err := policy.NewManager(ctx, st, ff, nil)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine(st, ff, pm, nil, slog.New(slog.NewTextHandler(io.Discard, nil))).
		WithForgeType(forge.TypeGitHub).
		WithGitBuilder(gb)
	_, _ = eng.ProbeForge(ctx)

	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile 1: %v", err)
	}
	batches, err := st.ListActiveBatchesByRepo(ctx, "acme/app")
	if err != nil || len(batches) != 1 || batches[0].BatchPRNumber != 0 || batches[0].State != domain.BatchWaitingCI {
		t.Fatalf("expected 1 temp-branch batch (BatchPRNumber=0, WAITING_CI), got %+v err=%v", batches, err)
	}
	// Record branch head on fakeForge and green commit status on temp batch SHA.
	wantHead := batches[0].BatchHeadSHA
	ff.branches["acme/app:"+batches[0].BatchBranch] = wantHead
	ff.setStatus("acme/app", wantHead, "CI", "success")

	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile 2: %v", err)
	}
	if ff.updatedRefSHA != wantHead {
		t.Fatalf("expected RefUpdater to advance main to %q, got %q", wantHead, ff.updatedRefSHA)
	}
	openItems, _ := st.ListOpenQueueItemsByRepo(ctx, "acme/app")
	if len(openItems) != 0 {
		t.Fatalf("expected all batch member PRs finalized after temp-branch merge, got %+v", openItems)
	}
}

func TestDisjointLaneCarryGreenPreservesCIAndBlocksSharedConfig(t *testing.T) {
	lanes := []domain.QueueLane{
		{Name: "backend", Paths: []string{"backend/**"}},
		{Name: "frontend", Paths: []string{"frontend/**"}},
	}
	if !domain.BaseChangesDisjointFromLane(lanes, "frontend", []string{"backend/main.go"}) {
		t.Fatal("expected backend-only change to be disjoint from frontend lane")
	}
	if domain.BaseChangesDisjointFromLane(lanes, "frontend", []string{"backend/main.go", "package.json"}) {
		t.Fatal("expected root shared config file package.json to block carry-green")
	}
	if domain.BaseChangesDisjointFromLane(lanes, "frontend", []string{"frontend/src/App.tsx"}) {
		t.Fatal("expected overlapping frontend change to block carry-green")
	}

	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.LaneCarryGreenOnDisjointBase = true
	gb := &fakeDisjointGitBuilder{
		diffFiles:   []string{"backend/service.go"},
		carriedHead: "carried-sha-2",
	}
	eng, ff, _, st := newTestHarness(t, gp, nil)
	eng.WithGitBuilder(gb)
	_, err := st.UpsertRepoOverride(ctx, domain.RepoOverride{
		RepoFullName: "acme/mono",
		Lanes:        lanes,
	})
	if err != nil {
		t.Fatal(err)
	}
	eff := domain.EffectivePolicy{GlobalPolicy: gp, Lanes: lanes}
	batch, err := st.CreateBatch(ctx, domain.QueueBatch{
		RepoFullName:   "acme/mono",
		BaseBranch:     "main",
		Lane:           "frontend",
		BaseSHA:        "main-old",
		BatchBranch:    "mq-batch-1",
		BatchHeadSHA:   "cand-old",
		State:          domain.BatchWaitingCI,
		MemberPRs:      []int{10},
		CreatedAt:      time.Now().UTC(),
		StateEnteredAt: time.Now().UTC(),
		UpdatedAt:      time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = ff
	items := map[int]domain.QueueItem{}
	if !eng.tryCarryGreenBatchOnDisjointBase(ctx, "acme", "mono", eff, &batch, "main-new", items) {
		t.Fatal("expected disjoint lane batch carry-green to succeed")
	}
	if batch.BaseSHA != "main-new" || batch.BatchHeadSHA != "carried-sha-2" || gb.carryCalls != 1 {
		t.Fatalf("unexpected carried batch: %+v calls=%d", batch, gb.carryCalls)
	}
}

func TestStackedPRDiscoveryRetargetAndCrossRepoCycleDetection(t *testing.T) {
	ctx := context.Background()

	pulls := []forge.PullRequest{
		{Number: 10, State: "open", BaseBranch: "main", HeadBranch: "feat/part-1"},
		{Number: 11, State: "open", BaseBranch: "feat/part-1", HeadBranch: "feat/part-2"},
		{Number: 12, State: "open", BaseBranch: "feat/part-2", HeadBranch: "feat/part-3"},
		{Number: 20, State: "open", BaseBranch: "main", HeadBranch: "feat/standalone"},
	}
	stacks := DiscoverPRStacks("acme/app", "main", pulls)
	if len(stacks) != 1 || stacks[0].TipPRNumber != 12 || len(stacks[0].MemberPRs) != 3 ||
		stacks[0].MemberPRs[0] != 10 || stacks[0].MemberPRs[1] != 11 || stacks[0].MemberPRs[2] != 12 {
		t.Fatalf("unexpected discovered stacks: %+v", stacks)
	}

	// Cross-repo Depends-On parsing & cycle detection
	depsA := ParseCrossRepoDependsOn("Summary\nDepends-On: org/repo-b#2, #5\n```\nDepends-On: org/ignored#9\n```", "org/repo-a", 1)
	if len(depsA) != 1 || depsA[0].TargetRepoFullName != "org/repo-b" || depsA[0].TargetPRNumber != 2 {
		t.Fatalf("unexpected parsed cross-repo deps: %+v", depsA)
	}
	depsB := ParseCrossRepoDependsOn("Depends-On: org/repo-a#1", "org/repo-b", 2)
	cycles := DetectCrossRepoDependencyCycles(append(depsA, depsB...), nil)
	if _, ok := cycles["org/repo-a#1"]; !ok {
		t.Fatalf("expected cross-repo cycle detected for org/repo-a#1, got %+v", cycles)
	}
	if _, ok := cycles["org/repo-b#2"]; !ok {
		t.Fatalf("expected cross-repo cycle detected for org/repo-b#2, got %+v", cycles)
	}

	// Auto-retarget child PR onto main when parent lands
	gp := domain.DefaultGlobalPolicy()
	st := sqlite.OpenTest(t)
	_ = st.SeedGlobalPolicy(ctx, gp)
	ff := &tempBranchForge{fakeForge: newFakeForge(), providerType: forge.TypeGitHub}
	ff.addRepo("acme/app", "main-0")
	ff.addPR("acme/app", forge.PullRequest{Number: 11, State: "open", BaseBranch: "feat/part-1", HeadBranch: "feat/part-2", HeadSHA: "h11"})
	pm, _ := policy.NewManager(ctx, st, ff, nil)
	eng := NewEngine(st, ff, pm, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.retargetStackedChildren(ctx, "acme", "app", forge.PullRequest{Number: 10, BaseBranch: "main", HeadBranch: "feat/part-1"})
	if ff.retargetedBase[11] != "main" {
		t.Fatalf("expected child PR #11 auto-retargeted to main, got %q", ff.retargetedBase[11])
	}
}

func TestFlakyJUnitExtractionQuarantineExpiryAndMultilineSlashCommands(t *testing.T) {
	junit := `<testsuites><testsuite name="pkg"><testcase classname="pkg.Auth" name="TestFlakyLogin"><failure message="boom"/></testcase><testcase classname="pkg.Auth" name="TestPass"/></testsuite></testsuites>`
	tests := ParseJUnitFailedTests(junit)
	if len(tests) != 1 || tests[0] != "pkg.Auth.TestFlakyLogin" {
		t.Fatalf("unexpected JUnit failed tests: %+v", tests)
	}
	logTests := ExtractFailedTestsFromLog("--- FAIL: TestRaceA\nFAILED tests/test_api.py::test_retry\n")
	if len(logTests) != 2 {
		t.Fatalf("unexpected log extracted tests: %+v", logTests)
	}

	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	future := now.Add(2 * time.Hour)
	past := now.Add(-1 * time.Hour)
	eff := domain.EffectivePolicy{GlobalPolicy: domain.DefaultGlobalPolicy()}
	eff.RequiredChecksMode = "explicit"
	eff.ExplicitRequiredChecks = []string{"ci/unit", "ci/flaky-e2e"}
	eff.QuarantinedChecks = []domain.QuarantinedCheck{
		{Name: "ci/flaky-e2e", Reason: "tracked issue", ExpiresAt: &future},
		{Name: "ci/expired-check", Reason: "old", ExpiresAt: &past},
	}
	if !eff.IsCheckQuarantined("ci/flaky-e2e", now) {
		t.Fatal("expected active quarantined check to match")
	}
	if eff.IsCheckQuarantined("ci/expired-check", now) {
		t.Fatal("expected expired quarantine check to NOT match")
	}

	statuses := map[string]forge.CommitStatus{
		"ci/unit":      {Context: "ci/unit", Status: "success"},
		"ci/flaky-e2e": {Context: "ci/flaky-e2e", Status: "failure"},
	}
	eval := evaluateRequiredContextChecks(eff.ExplicitRequiredChecks, statuses, nil, now, eff, now)
	if eval.Outcome != ChecksPassed {
		t.Fatalf("expected quarantined failing check to not block merge, got %+v", eval)
	}

	// Multi-line command parsing with arguments
	cmd, args, ok := ParsePRCommandArgs("LGTM!\n/mergerail priority high")
	if !ok || cmd != "priority" || len(args) != 1 || args[0] != "high" {
		t.Fatalf("unexpected multi-line parse: cmd=%q args=%v ok=%v", cmd, args, ok)
	}
	if _, _, ok := ParsePRCommandArgs("```bash\n/mergerail merge\n```"); ok {
		t.Fatal("fenced code block slash command must be ignored")
	}

	// End-to-end slash commands: merge + priority + batch
	ctx := context.Background()
	eng, st, ff := newCommandTestEnv(t, func(gp *domain.GlobalPolicy) { gp.DryRun = false })
	ff.perms["alice"] = "write"
	ff.addPR("acme/app", forge.PullRequest{Number: 42, State: "open", BaseBranch: "main", HeadBranch: "feat/42", HeadSHA: "sha42"})
	eng.HandlePRCommentCommand(ctx, PRCommentCommandEvent{
		Owner: "acme", Repo: "app", PRNumber: 42, CommentID: 101, Author: "alice", Body: "LGTM\n/mergerail merge",
	})
	if !strings.Contains(strings.Join(ff.comments, "\n"), "Enqueued PR #42") {
		t.Fatalf("expected /mergerail merge reply, got comments=%v", ff.comments)
	}
	_, _ = st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/app", PRNumber: 42, BaseBranch: "main", HeadBranch: "feat/42", HeadSHA: "sha42",
		State: domain.StateQueued, PriorityWeight: 50, ForceSerial: true,
	})
	eng.HandlePRCommentCommand(ctx, PRCommentCommandEvent{
		Owner: "acme", Repo: "app", PRNumber: 42, CommentID: 102, Author: "alice", Body: "/mergerail priority urgent",
	})
	eng.HandlePRCommentCommand(ctx, PRCommentCommandEvent{
		Owner: "acme", Repo: "app", PRNumber: 42, CommentID: 103, Author: "alice", Body: "/mergerail batch",
	})
	it, _ := st.GetOpenQueueItem(ctx, "acme/app", 42)
	if it == nil || it.PriorityWeight != 0 || it.ForceSerial {
		t.Fatalf("expected priority=0 and ForceSerial=false after commands, got %+v", it)
	}
}
