package scheduler

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

const maxConflictChecks = 3

// reconcileRepoLocked synchronizes open labeled PRs with SQLite and advances the active head state machine.
// Caller must hold the per-repo mutex.
func (e *Engine) reconcileRepoLocked(ctx context.Context, owner, repo string) error {
	ctx = withActionRunsCache(ctx)
	ctx = withBranchProtectionsCache(ctx)
	fullName := owner + "/" + repo
	if !e.policy.Global().IsRepoAllowed(fullName) {
		return nil
	}

	repoInfo, err := e.forge.GetRepo(ctx, owner, repo)
	if err != nil {
		return fmt.Errorf("get repo %s: %w", fullName, err)
	}
	_ = e.store.UpsertKnownRepo(ctx, domain.KnownRepo{
		FullName:          repoInfo.FullName,
		DefaultBranch:     repoInfo.DefaultBranch,
		DefaultMergeStyle: repoInfo.DefaultMergeStyle,
		HTMLURL:           repoInfo.HTMLURL,
		LastSeenAt:        e.now(),
	})

	eff := e.policy.Effective(ctx, owner, repo, repoInfo.DefaultBranch)
	eff = e.checkRedMainCircuitBreaker(ctx, owner, repo, repoInfo.DefaultBranch, eff)
	if e.prStatusEnabledForRepo(eff, fullName) {
		defer e.submitLivePRStatuses(ctx, fullName, repoInfo.DefaultBranch, eff)
	}
	openPRs, err := e.forge.ListOpenPulls(ctx, owner, repo)
	if err != nil {
		return fmt.Errorf("list open pulls %s: %w", fullName, err)
	}
	prByNum := indexPullRequests(openPRs)

	existingItems, err := e.store.ListOpenQueueItemsByRepo(ctx, fullName)
	if err != nil {
		return fmt.Errorf("list open queue items %s: %w", fullName, err)
	}
	itemByPR := indexQueueItems(existingItems)

	ineligibleReason, deferredRulePRs := e.syncEligiblePRs(ctx, owner, repo, repoInfo.DefaultBranch, eff, openPRs, prByNum, itemByPR)
	e.cleanupTrackedItems(ctx, owner, repo, prByNum, itemByPR, ineligibleReason)
	e.reconcilePRStacks(ctx, owner, repo, repoInfo.DefaultBranch, openPRs)
	e.reconcileDependencies(ctx, owner, repo, eff, prByNum, itemByPR)

	if err := e.advanceActiveRepoWork(ctx, owner, repo, repoInfo, eff, prByNum); err != nil {
		return err
	}
	if eff.DryRun {
		return nil
	}
	e.maybePreemptForUrgentFiltered(ctx, owner, repo, eff, deferredRulePRs)
	if err := e.runPromotionLoop(ctx, owner, repo, repoInfo, eff, prByNum, deferredRulePRs); err != nil {
		return err
	}
	if err := e.runSpeculativeTrainLoop(ctx, owner, repo, repoInfo, eff, prByNum, deferredRulePRs); err != nil {
		return err
	}
	if eff.CancelQueuedPRCI {
		e.cancelPreemptedRepoQueuedCI(ctx, owner, repo)
	}
	return nil
}

func indexPullRequests(openPRs []forge.PullRequest) map[int]forge.PullRequest {
	prByNum := make(map[int]forge.PullRequest, len(openPRs))
	for _, pr := range openPRs {
		prByNum[pr.Number] = pr
	}
	return prByNum
}

func indexQueueItems(items []domain.QueueItem) map[int]domain.QueueItem {
	itemByPR := make(map[int]domain.QueueItem, len(items))
	for _, it := range items {
		itemByPR[it.PRNumber] = it
	}
	return itemByPR
}

func (e *Engine) syncEligiblePRs(
	ctx context.Context,
	owner, repo, defaultBranch string,
	eff domain.EffectivePolicy,
	openPRs []forge.PullRequest,
	prByNum map[int]forge.PullRequest,
	itemByPR map[int]domain.QueueItem,
) (map[int]string, map[int]bool) {
	fullName := owner + "/" + repo
	ineligibleReason := make(map[int]string)
	deferredRulePRs := make(map[int]bool)
	var runsCache repoActionRunsCache
	orderedPRs := orderPRsDefaultBaseFirst(openPRs, defaultBranch)
	for _, pr := range orderedPRs {
		existing, alreadyTracked := itemByPR[pr.Number]
		eligible, reason, ruleEval, deferred := e.evaluatePREligibilityWithRules(ctx, owner, repo, defaultBranch, eff, pr)
		if deferred {
			e.deferPRForRuleRetry(ctx, owner, repo, pr.Number, reason, existing, alreadyTracked, itemByPR, deferredRulePRs)
			continue
		}
		if !eligible {
			ineligibleReason[pr.Number] = reason
			continue
		}
		if !alreadyTracked && e.shouldBlockPreEnqueueCI(ctx, owner, repo, fullName, eff, pr, ruleEval.PreEnqueueRequiredChecks, &runsCache, ineligibleReason) {
			continue
		}
		weight, prioLabel := eff.ResolvePriorityForPR(pr.LabelNames(), pr.Author)
		if ruleEval.PriorityWeight != nil {
			weight = *ruleEval.PriorityWeight
		}
		deps := ParseDependsOn(pr.Body, pr.Number)
		if alreadyTracked {
			e.refreshTrackedQueueItem(ctx, owner, repo, eff, existing, pr, weight, prioLabel, ruleEval.Lane, deps, itemByPR)
			continue
		}
		e.enqueueNewPullRequest(ctx, owner, repo, fullName, eff, pr, weight, prioLabel, ruleEval.Lane, deps, prByNum, itemByPR)
		e.clearManualRetryBypass(fullName, pr.Number)
	}
	return ineligibleReason, deferredRulePRs
}

func (e *Engine) deferPRForRuleRetry(
	ctx context.Context,
	owner, repo string,
	prNumber int,
	reason string,
	existing domain.QueueItem,
	alreadyTracked bool,
	itemByPR map[int]domain.QueueItem,
	deferredRulePRs map[int]bool,
) {
	deferredRulePRs[prNumber] = true
	if alreadyTracked && !existing.State.IsActive() {
		setItemLastError(&existing, reason, "queue_err.raw_detail", rawDetailParams(reason))
		existing.UpdatedAt = e.now()
		_ = e.store.UpdateQueueItem(ctx, existing)
		itemByPR[prNumber] = existing
	}
	e.scheduleDelayedWake(owner, repo, 5*time.Second)
}

func (e *Engine) shouldSkipAutoReadyFailedHead(
	ctx context.Context,
	owner, repo, fullName string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
	runsCache *repoActionRunsCache,
	ineligibleReason map[int]string,
) bool {
	if eff.EffectiveEnrollmentMode() != "auto_ready" || !eff.AutoReadySkipFailedCI {
		return false
	}
	if e.hasManualRetryBypass(fullName, pr.Number, pr.HeadSHA) {
		return false
	}
	failed, failReason := e.isHeadCIDefinitivelyFailed(ctx, owner, repo, eff, pr, runsCache)
	if !failed {
		return false
	}
	e.logger.Debug("skipping auto-ready PR with failing head CI", "repo", fullName, "pr", pr.Number, "sha", shortSHA(pr.HeadSHA), "reason", failReason)
	ineligibleReason[pr.Number] = failReason
	return true
}

func (e *Engine) refreshTrackedQueueItem(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	existing domain.QueueItem,
	pr forge.PullRequest,
	weight int,
	prioLabel string,
	ruleLane string,
	deps []int,
	itemByPR map[int]domain.QueueItem,
) {
	changed := false
	if existing.Title != pr.Title || existing.HeadBranch != pr.HeadBranch {
		existing.Title = pr.Title
		existing.HeadBranch = pr.HeadBranch
		changed = true
	}
	// Keep the target of any active merge intent stable until reconciled.
	if !existing.State.IsActive() && existing.BaseBranch != pr.BaseBranch {
		existing.BaseBranch = pr.BaseBranch
		clearDryRunObservation(&existing)
		changed = true
	}
	// Preserve manual promote (weight < 0) unless explicitly overridden.
	if existing.PriorityWeight >= 0 && (existing.PriorityWeight != weight || existing.PriorityLabel != prioLabel) {
		existing.PriorityWeight = weight
		existing.PriorityLabel = prioLabel
		changed = true
	}
	if !sameIntSlice(existing.DependsOn, deps) {
		existing.DependsOn = deps
		changed = true
	}
	// Non-active queued PRs absorb new pushes cleanly without resetting queue order.
	headChanged := false
	if !existing.State.IsActive() && existing.HeadSHA != pr.HeadSHA {
		existing.HeadSHA = pr.HeadSHA
		clearDryRunObservation(&existing)
		headChanged = true
		changed = true
	}
	if e.refreshItemLane(ctx, owner, repo, eff, &existing, headChanged, ruleLane) {
		changed = true
	}
	if !changed {
		return
	}
	existing.UpdatedAt = e.now()
	_ = e.store.UpdateQueueItem(ctx, existing)
	itemByPR[pr.Number] = existing
}

func (e *Engine) enqueueNewPullRequest(
	ctx context.Context,
	owner, repo, fullName string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
	weight int,
	prioLabel string,
	ruleLane string,
	deps []int,
	prByNum map[int]forge.PullRequest,
	itemByPR map[int]domain.QueueItem,
) {
	initialState := domain.StateQueued
	crossDeps := ParseCrossRepoDependsOn(pr.Body, fullName, pr.Number)
	if (len(deps) > 0 && !e.allDepsMerged(ctx, owner, repo, deps, prByNum)) ||
		(len(crossDeps) > 0 && func() bool { st, _ := e.evaluateCrossRepoDeps(ctx, crossDeps); return st != depAllMerged }()) {
		initialState = domain.StateWaitingDep
	}
	if len(crossDeps) > 0 {
		_ = e.store.ReplaceCrossRepoDependencies(ctx, fullName, pr.Number, crossDeps)
	}
	now := e.now()
	lane := normalizeLane(ruleLane)
	if lane == "" {
		lane = e.classifyPRLane(ctx, owner, repo, eff, pr.Number)
	}
	created, err := e.store.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName:   fullName,
		PRNumber:       pr.Number,
		BaseBranch:     pr.BaseBranch,
		Lane:           lane,
		HeadBranch:     pr.HeadBranch,
		HeadSHA:        pr.HeadSHA,
		BaseSHA:        pr.BaseSHA,
		Title:          pr.Title,
		Author:         pr.Author,
		HTMLURL:        pr.HTMLURL,
		State:          initialState,
		PriorityWeight: weight,
		PriorityLabel:  prioLabel,
		DependsOn:      deps,
		EnqueuedAt:     now,
		StateEnteredAt: now,
		UpdatedAt:      now,
	})
	if err != nil {
		e.logger.Error("enqueue item failed", "repo", fullName, "pr", pr.Number, "error", err)
		return
	}
	itemByPR[pr.Number] = created
	e.publishPRCommitStatus(ctx, owner, repo, eff, pr.Number, pr.HeadSHA, "pending", "Queued in MergeRail", false)
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: fullName, PRNumber: pr.Number, Kind: string(domain.QueueEventEnqueued),
		ToState: string(initialState), HeadSHA: pr.HeadSHA,
		Message:    fmt.Sprintf("Enqueued PR #%d (%s) with priority %d", pr.Number, pr.Title, weight),
		MessageKey: "event_msg.enqueued", MessageParams: map[string]string{"pr": strconv.Itoa(pr.Number), "title": pr.Title, "priority": strconv.Itoa(weight)},
	})
}

func (e *Engine) cleanupTrackedItems(
	ctx context.Context,
	owner, repo string,
	prByNum map[int]forge.PullRequest,
	itemByPR map[int]domain.QueueItem,
	ineligibleReason map[int]string,
) {
	fullName := owner + "/" + repo
	for prNum, it := range itemByPR {
		// A pending merge must see authoritative PR readback before removing it,
		// including members whose temporary PR has already advanced the base.
		if it.State == domain.StateMerging {
			continue
		}
		if _, stillOpen := prByNum[prNum]; !stillOpen {
			fetched, err := e.forge.GetPull(ctx, owner, repo, prNum)
			if err != nil {
				e.logger.Warn("read missing pull request failed", "repo", fullName, "pr", prNum, "error", err)
				continue
			}
			if fetched.Merged {
				it.MergeCommitSHA = strings.TrimSpace(fetched.MergeCommitSHA)
				e.transitionLocalized(ctx, &it, domain.StateMerged, domain.QueueEventMergedExternally, "PR was merged outside the merge queue", "event_msg.merged_externally", nil)
			} else if strings.EqualFold(fetched.State, "open") {
				prByNum[prNum] = fetched
				continue
			} else {
				e.removeItem(ctx, it, "PR closed")
			}
			delete(itemByPR, prNum)
			continue
		}
		if reason, ineligible := ineligibleReason[prNum]; ineligible {
			e.removeItem(ctx, it, reason)
			delete(itemByPR, prNum)
		}
	}
}

func (e *Engine) advanceActiveRepoWork(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	prByNum map[int]forge.PullRequest,
) error {
	fullName := owner + "/" + repo
	reloaded, err := e.store.ListOpenQueueItemsByRepo(ctx, fullName)
	if err != nil {
		return err
	}
	e.advanceActiveBatches(ctx, owner, repo, repoInfo, eff, prByNum, indexQueueItems(reloaded))

	reloaded, err = e.store.ListOpenQueueItemsByRepo(ctx, fullName)
	if err != nil {
		return err
	}
	for i := range reloaded {
		if !reloaded[i].State.IsActive() || reloaded[i].BatchID != "" {
			continue
		}
		if eff.DryRun && reloaded[i].MergeAttemptMethod == "" {
			e.transitionLocalized(ctx, &reloaded[i], domain.StateQueued, domain.QueueEventDryRunRequeued, "Released the serial slot for dry-run observation", "event_msg.dry_run_requeued", nil)
			continue
		}
		e.advanceActiveHead(ctx, owner, repo, repoInfo, eff, reloaded[i])
	}
	if eff.DryRun {
		e.observeDryRun(ctx, owner, repo, eff, reloaded, prByNum)
	}
	return nil
}

func (e *Engine) runPromotionLoop(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	prByNum map[int]forge.PullRequest,
	deferredRulePRs map[int]bool,
) error {
	fullName := owner + "/" + repo
	// Promote eligible queued PRs via speculative batching (when enabled & compatible)
	// or bounded serial domino loop.
	const maxDominoIterations = 16
	for range maxDominoIterations {
		reloaded, err := e.store.ListOpenQueueItemsByRepo(ctx, fullName)
		if err != nil {
			return err
		}
		activeBatches, err := e.store.ListActiveBatchesByRepo(ctx, fullName)
		if err != nil {
			return err
		}
		if e.shouldPauseQueuedAdmission(eff, fullName, reloaded) {
			break
		}
		reloaded = excludeDeferredPRs(reloaded, deferredRulePRs)
		e.annotateRuleFreezeOverrides(ctx, owner, repo, repoInfo.DefaultBranch, eff, reloaded, prByNum)
		batchRes, waitingBases := e.tryStartBatch(ctx, owner, repo, repoInfo, eff, reloaded, activeBatches, prByNum)
		if batchRes == batchAttemptBlocked {
			break
		}
		if batchRes == batchAttemptStarted {
			continue
		}
		reloaded = excludeBatchOwnedQueuedItems(reloaded, activeBatches)
		reloaded = excludeWaitingBases(reloaded, waitingBases)
		e.maybeScheduleFreezeWake(owner, repo, eff, reloaded)
		decision := e.selectNext(eff, reloaded)
		if decision.Promote == nil {
			break
		}
		head := *decision.Promote
		if head.PromotedAt.IsZero() {
			head.PromotedAt = e.now()
		}
		if !e.reserveRunnerSlot(ctx, fullName, func() bool {
			clearDryRunObservation(&head)
			return e.transitionLocalized(ctx, &head, domain.StateCheckingHead, domain.QueueEventPromotedToHead, "Promoted to active queue head", "event_msg.promoted_to_head", nil)
		}) {
			break
		}
		e.advanceActiveHead(ctx, owner, repo, repoInfo, eff, head)
		if e.shouldStopPromotionLoop(ctx, fullName, head.PRNumber) {
			break
		}
	}
	return nil
}

func (e *Engine) shouldStopPromotionLoop(ctx context.Context, fullName string, prNumber int) bool {
	after, err := e.store.GetOpenQueueItem(ctx, fullName, prNumber)
	if err != nil {
		return true
	}
	// Stop if the promoted head was immediately requeued without making progress;
	// otherwise allow other base branches (or domino merges on this branch) to advance.
	return after != nil && after.State == domain.StateQueued
}

func (e *Engine) runSpeculativeTrainLoop(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	prByNum map[int]forge.PullRequest,
	deferredRulePRs map[int]bool,
) error {
	if !e.usesSpeculativeTrain(eff) {
		return nil
	}
	fullName := owner + "/" + repo
	for range eff.EffectiveSpeculativeDepth() {
		reloaded, err := e.store.ListOpenQueueItemsByRepo(ctx, fullName)
		if err != nil {
			return err
		}
		activeBatches, err := e.store.ListActiveBatchesByRepo(ctx, fullName)
		if err != nil {
			return err
		}
		reloaded = excludeDeferredPRs(reloaded, deferredRulePRs)
		e.annotateRuleFreezeOverrides(ctx, owner, repo, repoInfo.DefaultBranch, eff, reloaded, prByNum)
		if !e.tryStartSpeculativeTrainSlot(ctx, owner, repo, repoInfo, eff, reloaded, activeBatches) {
			break
		}
	}
	return nil
}
