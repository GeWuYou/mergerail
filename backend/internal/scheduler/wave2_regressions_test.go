package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/gitops"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

type failingRulesForge struct {
	*fakeForge
	listFilesErr  error
	codeownersErr error
	pullFiles     map[string][]string
	files         map[string][]byte
}

func (f *failingRulesForge) ListPullFiles(_ context.Context, owner, repo string, number int) ([]string, error) {
	if f.listFilesErr != nil {
		return nil, f.listFilesErr
	}
	key := owner + "/" + repo + "#" + itoaInt(number)
	return append([]string(nil), f.pullFiles[key]...), nil
}

func (f *failingRulesForge) GetFileContent(_ context.Context, owner, repo, path, ref string) ([]byte, bool, error) {
	if f.codeownersErr != nil {
		return nil, false, f.codeownersErr
	}
	b, ok := f.files[owner+"/"+repo+":"+path+"@"+ref]
	return b, ok, nil
}

func TestRulesFreezeOverrideRequiredChecksLaneAndFailClosed(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	ff := &failingRulesForge{
		fakeForge: newFakeForge(),
		pullFiles: map[string][]string{
			"acme/app#1": {"hotfix/patch.go"},
			"acme/app#2": {"payments/ledger.go"},
		},
		files: map[string][]byte{
			"acme/app:CODEOWNERS@main": []byte("payments/** @acme/payments\n"),
		},
	}
	pm, err := policy.NewManager(ctx, st, ff, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	eng := NewEngine(st, ff, pm, nil, nil)

	// 1. FreezeOverride true bypasses active freeze (even AllowUrgentBypass=false);
	// FreezeOverride false blocks urgent PR during active freeze.
	freezeBypassTrue := true
	freezeBypassFalse := false
	eff := domain.EffectivePolicy{GlobalPolicy: domain.DefaultGlobalPolicy()}
	eff.FreezeWindows = []domain.FreezeWindow{{
		Name:              "always",
		DaysOfWeek:        []int{0, 1, 2, 3, 4, 5, 6},
		StartUTC:          "00:00",
		EndUTC:            "23:59",
		AllowUrgentBypass: false,
	}}
	normalWithBypass := domain.QueueItem{PriorityWeight: 0, RuleFreezeOverride: &freezeBypassTrue}
	if !isFreezeBypassAllowed(&eff.FreezeWindows[0], normalWithBypass) {
		t.Fatal("expected RuleFreezeOverride=true to bypass freeze window")
	}
	eff.FreezeWindows[0].AllowUrgentBypass = true
	urgentBlocked := domain.QueueItem{PriorityWeight: 2, RuleFreezeOverride: &freezeBypassFalse}
	if isFreezeBypassAllowed(&eff.FreezeWindows[0], urgentBlocked) {
		t.Fatal("expected RuleFreezeOverride=false to block urgent PR during freeze window")
	}

	// 2. Unioned rule required_checks enforced regardless of RequiredChecksMode.
	ff.protections["acme/app"] = []forge.BranchProtection{{
		BranchName:              "main",
		EnableStatusCheck:       true,
		BlockAdminMergeOverride: true,
		StatusCheckContexts:     []string{"ci/base"},
	}}
	effAny := domain.EffectivePolicy{GlobalPolicy: domain.DefaultGlobalPolicy()}
	effAny.RequiredChecksMode = "any_success"
	effAny.ExplicitRequiredChecks = []string{"pci-audit"}
	gotCtxs, err := requiredActionsContexts(ctx, ff, "acme", "app", "main", effAny)
	if err != nil {
		t.Fatalf("requiredActionsContexts: %v", err)
	}
	if len(gotCtxs) != 2 || gotCtxs[0] != "ci/base" || gotCtxs[1] != "pci-audit" {
		t.Fatalf("expected requiredActionsContexts to union rule explicit check even in any_success mode, got %v", gotCtxs)
	}

	// 3. Rule-assigned Lane is preserved across refreshItemLane even when eff.Lanes is empty and headChanged=true.
	item := domain.QueueItem{
		RepoFullName: "acme/app", PRNumber: 2, BaseBranch: "main", Lane: "payments",
		State: domain.StateQueued, HeadSHA: "sha-new",
	}
	effNoLanes := domain.EffectivePolicy{GlobalPolicy: domain.DefaultGlobalPolicy()}
	effNoLanes.Rules = []domain.PolicyRule{{
		Name:    "payments-lane",
		Match:   domain.PolicyRuleMatch{Paths: []string{"payments/**"}},
		Actions: domain.PolicyRuleActions{Lane: "payments"},
	}}
	pr2 := forge.PullRequest{
		Number:     2,
		BaseBranch: "main",
		HeadSHA:    "sha-new",
		State:      "open",
		Labels:     []forge.Label{{Name: "merge-queue"}},
	}
	eng.refreshItemLane(ctx, "acme", "app", effNoLanes, &item, true, "payments")
	if item.Lane != "payments" {
		t.Fatalf("expected rule-assigned lane 'payments' preserved across refreshItemLane, got %q", item.Lane)
	}

	// 4. Fail-closed when ListPullFiles or CODEOWNERS fetch returns an error while rules require them.
	ff.listFilesErr = errors.New("forge transient 502")
	eligible, reason, _, deferred := eng.evaluatePREligibilityWithRules(ctx, "acme", "app", "main", effNoLanes, pr2)
	if !deferred || eligible || reason == "" {
		t.Fatalf("expected fail-closed deferral when ListPullFiles fails, got eligible=%v reason=%q deferred=%v", eligible, reason, deferred)
	}
	ff.listFilesErr = nil

	ff.codeownersErr = errors.New("codeowners 503")
	effOwners := domain.EffectivePolicy{GlobalPolicy: domain.DefaultGlobalPolicy()}
	effOwners.Rules = []domain.PolicyRule{{
		Name:    "owner-check",
		Match:   domain.PolicyRuleMatch{Codeowners: []string{"@acme/payments"}},
		Actions: domain.PolicyRuleActions{RequiredChecks: []string{"pci-audit"}},
	}}
	if _, err := eng.evaluatePRPolicyRules(ctx, "acme", "app", "main", effOwners, pr2); err == nil {
		t.Fatal("expected fail-closed error when CODEOWNERS fetch fails")
	}
}

func TestCrossRepoDependsOnNoFlappingAndTerminalPruningAndEnforcement(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	ff := newFakeForge()
	ff.addRepo("acme/app", "base-sha-1")
	ff.addRepo("acme/lib", "lib-sha-1")
	ff.pulls["acme/app#10"] = &forge.PullRequest{
		Number: 10, State: "open", Title: "cross-dep PR", Body: "Depends-On: acme/lib#5",
		BaseBranch: "main", BaseSHA: "base-sha-1", HeadBranch: "feat/10", HeadSHA: "head-10",
		MergeBase: "base-sha-1", Mergeable: true, Labels: []forge.Label{{Name: "merge-queue"}},
	}
	ff.pulls["acme/lib#5"] = &forge.PullRequest{
		Number: 5, State: "open", Merged: false, Title: "upstream dep",
		BaseBranch: "main", HeadBranch: "feat/5", HeadSHA: "head-5",
	}

	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	pm, err := policy.NewManager(ctx, st, ff, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if _, err := pm.UpdateGlobal(ctx, gp); err != nil {
		t.Fatalf("UpdateGlobal: %v", err)
	}
	eng := NewEngine(st, ff, pm, nil, nil)

	// Reconcile 3 ticks while acme/lib#5 is still open: PR #10 must stay WAITING_DEP with ZERO flapping!
	for range 3 {
		if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
			t.Fatalf("ReconcileRepo: %v", err)
		}
	}
	openItem, err := st.GetOpenQueueItem(ctx, "acme/app", 10)
	if err != nil || openItem == nil || openItem.State != domain.StateWaitingDep {
		t.Fatalf("expected PR #10 in WAITING_DEP, got %+v err=%v", openItem, err)
	}
	events, _, err := st.ListEvents(ctx, store.EventFilter{RepoFullName: "acme/app", PRNumber: 10, Limit: 50})
	if err != nil {
		t.Fatalf("ListEvents: %v", err)
	}
	for _, ev := range events {
		if ev.ToState == string(domain.StateQueued) {
			t.Fatalf("unexpected flapping transition to QUEUED while cross-repo dep unmerged: %+v", ev)
		}
	}

	// Enforcement in validateActiveHeadPR & confirmSerialCandidate rejects unmerged cross-repo dep.
	deps, err := st.ListCrossRepoDependencies(ctx, "acme/app")
	if err != nil || len(deps) != 1 {
		t.Fatalf("expected 1 persisted cross-repo dep, got %+v err=%v", deps, err)
	}
	pr10 := *ff.pulls["acme/app#10"]
	if _, ok := eng.allPRDepsMerged(ctx, "acme", "app", pr10, map[int]forge.PullRequest{10: pr10}); ok {
		t.Fatal("expected allPRDepsMerged=false while acme/lib#5 is open")
	}

	// Terminal transition prunes cross_repo_dependencies.
	eng.transitionLocalized(ctx, openItem, domain.StateRemoved, domain.QueueEventRemoved, "removed for test", "", nil)
	afterDeps, err := st.ListCrossRepoDependencies(ctx, "acme/app")
	if err != nil || len(afterDeps) != 0 {
		t.Fatalf("expected cross_repo_dependencies pruned on terminal transition, got %+v err=%v", afterDeps, err)
	}
}

func TestMultiForgeBisectFlakyTrainAndCarryForwardFixes(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	ff := newFakeForge()
	ff.branches["acme/app:main"] = "base-sha-1"
	pm, err := policy.NewManager(ctx, st, ff, nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// 1. bisect_parallel: BatchMerging with BatchPRNumber == 0 does not panic or call GetPull(0).
	eng := NewEngine(st, ff, pm, nil, nil)
	batch := domain.QueueBatch{
		ID: "b-temp-1", RepoFullName: "acme/app", BaseBranch: "main", BaseSHA: "base-sha-1",
		State: domain.BatchMerging, BatchPRNumber: 0, BatchHeadSHA: "batch-sha-1",
		MemberPRs: []int{1, 2},
	}
	eff := domain.EffectivePolicy{GlobalPolicy: domain.DefaultGlobalPolicy()}
	eff.DryRun = false
	eng.advanceParallelBisectBatch(ctx, "acme", "app", forge.Repository{FullName: "acme/app", DefaultBranch: "main"}, eff, batch, nil, map[int]forge.PullRequest{}, map[int]domain.QueueItem{})

	// 2. flaky_retry: matchCandidateRuns matches push/merge_group runs when !verifiedOnly;
	// resolveManualRerunTarget accepts BatchHeadSHA when BatchPRNumber == 0.
	runs := []forge.ActionRun{{
		ID: 42, RunNumber: 42, Event: "push", HeadSHA: "batch-sha-1",
		Status: "completed", Conclusion: "failure",
	}}
	matched := matchCandidateRuns(runs, 0, "batch-sha-1", false)
	if len(matched) != 1 || matched[0].ID != 42 {
		t.Fatalf("expected matchCandidateRuns to match push run on temp branch, got %+v", matched)
	}
	createdBatch, err := st.CreateBatch(ctx, domain.QueueBatch{
		RepoFullName: "acme/app", BaseBranch: "main", State: domain.BatchWaitingCI,
		BatchPRNumber: 0, BatchHeadSHA: "batch-sha-1", MemberPRs: []int{7},
	})
	if err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}
	prNum, sha, activeBatch := eng.resolveManualRerunTarget(ctx, "acme/app", domain.QueueItem{
		PRNumber: 7, BatchID: createdBatch.ID, State: domain.StateWaitingCI, HeadSHA: "pr-sha-7",
	})
	if activeBatch == nil || sha != "batch-sha-1" || prNum != 0 {
		t.Fatalf("expected resolveManualRerunTarget to return batch SHA with PR=0, got pr=%d sha=%q batch=%v", prNum, sha, activeBatch)
	}

	// 3. train: resolveSpeculativeTrainParent uses GitLab caps.PRRefFormat ("refs/merge-requests/%d/head").
	glForge := &tempBranchForge{fakeForge: newFakeForge(), providerType: forge.TypeGitLab}
	glCaps := forge.CapabilitiesOf(glForge, forge.TypeGitLab)
	serialHead := &domain.QueueItem{
		RepoFullName: "acme/gl", PRNumber: 88, BaseBranch: "main", HeadBranch: "feat/88",
		HeadSHA: "sha-88", State: domain.StateWaitingCI, EnqueuedAt: time.Now().UTC(),
	}
	parent, ok := resolveSpeculativeTrainParent(nil, serialHead, 2, glCaps.PRRefFormat)
	if !ok || parent.parentRef != "refs/merge-requests/88/head" || parent.parentSHA != "sha-88" {
		t.Fatalf("expected GitLab PRRefFormat refs/merge-requests/88/head, got ok=%v parent=%+v", ok, parent)
	}

	// 4. lanes_carry: carry-forward from MERGING refreshes HeadSHA, resets StateEnteredAt/CIObservation, and re-enters WAITING_CI.
	carryBuilder := &fakeDisjointGitBuilder{
		diffFiles:   []string{"app/main.go"},
		carriedHead: "carried-head-sha-2",
	}
	carryForge := newFakeForge()
	carryForge.branches["acme/carry:main"] = "new-base-sha"
	carryForge.pulls["acme/carry#12"] = &forge.PullRequest{
		Number: 12, State: "open", BaseBranch: "main", HeadBranch: "feat/12", HeadSHA: "old-head-sha",
	}
	carryEng := NewEngine(st, carryForge, pm, nil, nil).WithGitBuilder(carryBuilder)
	oldTime := time.Now().UTC().Add(-10 * time.Minute)
	carryItem, err := st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/carry", PRNumber: 12, BaseBranch: "main", HeadBranch: "feat/12",
		BaseSHA: "old-base-sha", HeadSHA: "old-head-sha", Lane: "docs", State: domain.StateMerging,
		StateEnteredAt: oldTime, CIStartedAt: oldTime,
		CIObservation: domain.CIObservation{HeadSHA: "old-head-sha", Reason: "checks_running"},
	})
	if err != nil {
		t.Fatalf("UpsertQueueItem carry: %v", err)
	}
	carryEff := domain.EffectivePolicy{GlobalPolicy: domain.DefaultGlobalPolicy()}
	carryEff.DryRun = false
	carryEff.Lanes = []domain.QueueLane{
		{Name: "docs", Paths: []string{"docs/**"}},
		{Name: "app", Paths: []string{"app/**"}},
	}
	carryEff.LaneCarryGreenOnDisjointBase = true
	carried := carryEng.tryCarryGreenSerialOnDisjointBase(ctx, "acme", "carry", carryEff, &carryItem, *carryForge.pulls["acme/carry#12"], "new-base-sha")
	if !carried {
		t.Fatal("expected carry-forward to succeed")
	}
	reloaded, err := st.GetOpenQueueItem(ctx, "acme/carry", 12)
	if err != nil || reloaded == nil {
		t.Fatalf("reload carry item: %+v err=%v", reloaded, err)
	}
	if reloaded.State != domain.StateWaitingCI || reloaded.HeadSHA != "carried-head-sha-2" || reloaded.BaseSHA != "new-base-sha" {
		t.Fatalf("expected carry-forward item in WAITING_CI with refreshed SHAs, got %+v", reloaded)
	}
	if reloaded.CIObservation.HeadSHA != "" || !reloaded.StateEnteredAt.After(oldTime) {
		t.Fatalf("expected carry-forward to reset CIObservation and StateEnteredAt, got obs=%+v entered=%v", reloaded.CIObservation, reloaded.StateEnteredAt)
	}
	_ = gitops.CarryForwardRequest{}
}
