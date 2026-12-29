package scheduler

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/gitops"
)

// usesTempBranchBatch reports whether the configured forge adapter supports
// temporary-branch speculative batching & trains (GitHub & GitLab) without requiring
// Gitea's manually-merged API or ephemeral batch PR self-approval.
func (e *Engine) usesTempBranchBatch() bool {
	return forge.CapabilitiesOf(e.forge, e.forgeType).SupportsTempBranchBatch
}

func (e *Engine) canStartSpeculativeTrain(repoInfo forge.Repository, eff domain.EffectivePolicy, fullName string) bool {
	if !e.usesSpeculativeTrain(eff) {
		return false
	}
	if !e.usesTempBranchBatch() {
		if eff.EffectiveBatchCommitStyle() == "squash" {
			if !repoInfo.AllowManualMerge {
				return false
			}
		} else if !repoInfo.AutodetectManualMerge {
			return false
		}
	}
	return !e.shouldPauseForOfflineRunners(eff, fullName) && !e.isSpeculativeBackpressured(eff, fullName)
}

func (e *Engine) activateTempBranchCandidate(
	ctx context.Context,
	owner, repo string,
	batchRow domain.QueueBatch,
	baseSHA string,
	buildRes gitops.BuildBatchResult,
	candByPR map[int]domain.QueueItem,
	opts candidateOpts,
) bool {
	fullName := owner + "/" + repo
	startedAt := e.now()
	includedPRs := batchRow.MemberPRs
	batchRow.CandidateKind = deriveCandidateKind(opts, len(buildRes.Included))
	batchRow.BatchPRNumber = 0
	batchRow.BatchPRURL = ""
	batchRow.BatchHeadSHA = buildRes.BatchHeadSHA
	batchRow.State = domain.BatchWaitingCI
	batchRow.MemberPRs = includedPRs
	batchRow.LastError = ""
	batchRow.StateEnteredAt = startedAt
	batchRow.UpdatedAt = startedAt
	ref := domain.FormatCandidateRef(batchRow.ID)
	transitions := make([]batchMemberTransition, 0, len(includedPRs))
	for _, prNum := range includedPRs {
		if it, ok := candByPR[prNum]; ok {
			prev := it.State
			it.BatchID = batchRow.ID
			it.BaseSHA = baseSHA
			if it.PromotedAt.IsZero() {
				it.PromotedAt = startedAt
			}
			it.CIStartedAt = startedAt
			it.LastCISummary = fmt.Sprintf("[%s] Waiting for temp branch %s CI", ref, batchRow.BatchBranch)
			it.LastCISummaryKey = "ci.batch_waiting_ci"
			it.LastCISummaryParams = map[string]string{"ref": ref, "pr": "0"}
			transitions = append(transitions, batchMemberTransition{
				item:      it,
				prevState: prev,
				nextState: domain.StateWaitingCI,
				kind:      domain.QueueEventBatchCreated,
				msg:       fmt.Sprintf("Included in %s on %s @ %s", ref, batchRow.BatchBranch, shortSHA(buildRes.BatchHeadSHA)),
				msgKey:    "event_msg.batch_created",
				msgParams: map[string]string{"ref": ref, "pr": "0", "sha": shortSHA(buildRes.BatchHeadSHA)},
			})
		}
	}
	if err := e.commitBatchAndMemberTransitions(ctx, batchRow, transitions); err != nil {
		e.logger.Warn("persist temp-branch candidate failed", "repo", fullName, "batch", batchRow.ID, "error", err)
		return true
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName:  fullName,
		Kind:          string(domain.QueueEventBatchCreated),
		FromState:     string(domain.BatchBuilding),
		ToState:       string(domain.BatchWaitingCI),
		HeadSHA:       buildRes.BatchHeadSHA,
		Message:       fmt.Sprintf("Created temp-branch %s (%s) on %s", ref, formatPRList(includedPRs), batchRow.BatchBranch),
		MessageKey:    "event_msg.batch_created",
		MessageParams: map[string]string{"ref": ref, "pr": "0", "sha": shortSHA(buildRes.BatchHeadSHA)},
	})
	return true
}

func (e *Engine) confirmTempBranchCandidate(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
) bool {
	br, err := e.forge.GetBranch(ctx, owner, repo, batch.BatchBranch)
	if err != nil {
		e.logger.Warn("read temp batch branch before merge failed", "repo", batch.RepoFullName, "batch", batch.ID, "error", err)
		return false
	}
	if !strings.EqualFold(br.CommitID, batch.BatchHeadSHA) {
		e.abortOrRecordPendingBatch(ctx, owner, repo, batch, itemByPR,
			"Candidate temp branch changed before merge",
			"Candidate temp branch changed while prior write remains unconfirmed")
		return false
	}
	for _, number := range batch.MemberPRs {
		if !e.confirmBatchMemberPR(ctx, owner, repo, repoInfo, eff, batch, itemByPR, number) {
			return false
		}
	}
	base, err := e.forge.GetBranch(ctx, owner, repo, batch.BaseBranch)
	if err != nil {
		e.logger.Warn("read target before temp-branch merge failed", "repo", batch.RepoFullName, "batch", batch.ID, "error", err)
		return false
	}
	if !strings.EqualFold(base.CommitID, batch.BaseSHA) {
		if batch.LastError == "" {
			e.abortBatch(ctx, owner, repo, batch, itemByPR, "Base moved during the final CI check", false)
		}
		return false
	}
	return true
}

// mergeTempBranchBatch lands a CI-verified temporary batch branch onto baseBranch for GitHub & GitLab:
//  1. When RefUpdater is supported and commit style is not squash, attempts a fast-forward protected
//     ref update directly to BatchHeadSHA.
//  2. Otherwise (or when branch protection blocks direct ref updates), reconciles via sequential
//     fast/squash MergePull calls across each verified member PR in order.
func (e *Engine) mergeTempBranchBatch(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
) {
	if !e.confirmTempBranchCandidate(ctx, owner, repo, repoInfo, eff, batch, itemByPR) {
		return
	}
	hadPendingAttempt := batch.LastError != ""
	if !hadPendingAttempt && !e.recordPendingBatchMergeIntent(ctx, &batch) {
		return
	}
	e.publishBatchReadyCommitStatuses(ctx, owner, repo, eff, batch, itemByPR)

	commitStyle := eff.EffectiveBatchCommitStyle()
	if handled := e.tryDirectTempBranchRefUpdate(ctx, owner, repo, repoInfo, eff, batch, itemByPR, hadPendingAttempt, commitStyle); handled {
		return
	}
	finalSHA, ok := e.mergeTempBranchSequentialPRs(ctx, owner, repo, repoInfo, eff, batch, itemByPR, commitStyle)
	if !ok {
		return
	}
	e.finalizeTempBranchBatch(ctx, owner, repo, repoInfo, eff, batch, itemByPR, finalSHA)
}

func (e *Engine) tryDirectTempBranchRefUpdate(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
	hadPendingAttempt bool,
	commitStyle string,
) bool {
	updater, ok := e.forge.(forge.RefUpdater)
	if !ok || commitStyle == "squash" {
		return false
	}
	err := updater.UpdateBranchRef(ctx, owner, repo, batch.BaseBranch, batch.BatchHeadSHA, false)
	if err == nil {
		e.finalizeTempBranchBatch(ctx, owner, repo, repoInfo, eff, batch, itemByPR, batch.BatchHeadSHA)
		return true
	}
	if !errors.Is(err, domain.ErrProtectionBlocked) && !errors.Is(err, domain.ErrPermissionDenied) {
		e.handleBatchMergeError(ctx, owner, repo, eff, batch, itemByPR, hadPendingAttempt, err)
		return true
	}
	e.logger.Info("direct ref update blocked by branch protection; reconciling verified batch via sequential PR merges",
		"repo", batch.RepoFullName, "batch", batch.ID, "error", err)
	return false
}

func resolveSequentialMergeMethod(eff domain.EffectivePolicy, commitStyle string) string {
	if commitStyle == "squash" {
		return "squash"
	}
	if eff.MergeMethod == "" || eff.MergeMethod == "auto" || eff.MergeMethod == "fast-forward-only" {
		return "merge"
	}
	return eff.MergeMethod
}

func (e *Engine) reconcileMergingTempBranchBatch(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	batch domain.QueueBatch,
	baseBranch forge.Branch,
	itemByPR map[int]domain.QueueItem,
) bool {
	if batch.BatchHeadSHA != "" && strings.EqualFold(baseBranch.CommitID, batch.BatchHeadSHA) {
		if eff.DryRun {
			e.recordBatchMergeProblem(ctx, batch, "Temp-branch candidate landed; member finalization is paused during dry-run")
			return false
		}
		e.finalizeTempBranchBatch(ctx, owner, repo, repoInfo, eff, batch, itemByPR, batch.BatchHeadSHA)
		return false
	}
	if batch.LastError == "" {
		return true
	}
	mergedCount, lastMergeSHA, ok := e.inspectTempBranchMemberMerges(ctx, owner, repo, &batch)
	if !ok {
		return false
	}
	if mergedCount > 0 {
		return e.completeRecoveredTempBranchMerge(ctx, owner, repo, repoInfo, eff, batch, itemByPR, mergedCount, lastMergeSHA)
	}
	if batch.BaseSHA != "" && !strings.EqualFold(baseBranch.CommitID, batch.BaseSHA) {
		e.abortBatch(ctx, owner, repo, batch, itemByPR,
			fmt.Sprintf("Base branch %s advanced externally to %s before temp-branch merge landed; rebuilding batch", batch.BaseBranch, shortSHA(baseBranch.CommitID)),
			false)
		return false
	}
	return true
}

func (e *Engine) inspectTempBranchMemberMerges(
	ctx context.Context,
	owner, repo string,
	batch *domain.QueueBatch,
) (int, string, bool) {
	if batch.MemberCommits == nil {
		batch.MemberCommits = make(map[int]string, len(batch.MemberPRs))
	}
	mergedCount := 0
	lastMergeSHA := batch.BatchHeadSHA
	for _, prNum := range batch.MemberPRs {
		pr, err := e.forge.GetPull(ctx, owner, repo, prNum)
		if err != nil {
			e.recordBatchMergeProblem(ctx, *batch, fmt.Sprintf("Read member PR #%d during temp-branch recovery failed: %v", prNum, err))
			return 0, "", false
		}
		if pr.Merged {
			mergedCount++
			if sha := strings.TrimSpace(pr.MergeCommitSHA); sha != "" {
				lastMergeSHA = sha
				batch.MemberCommits[prNum] = sha
			}
		}
	}
	return mergedCount, lastMergeSHA, true
}

func (e *Engine) completeRecoveredTempBranchMerge(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
	mergedCount int,
	lastMergeSHA string,
) bool {
	if eff.DryRun {
		e.recordBatchMergeProblem(ctx, batch, "Temp-branch member PRs merged; finalization is paused during dry-run")
		return false
	}
	if mergedCount == len(batch.MemberPRs) {
		e.finalizeTempBranchBatch(ctx, owner, repo, repoInfo, eff, batch, itemByPR, lastMergeSHA)
		return false
	}
	finalSHA, ok := e.mergeTempBranchSequentialPRs(ctx, owner, repo, repoInfo, eff, batch, itemByPR, eff.EffectiveBatchCommitStyle())
	if ok {
		e.finalizeTempBranchBatch(ctx, owner, repo, repoInfo, eff, batch, itemByPR, finalSHA)
	}
	return false
}

func (e *Engine) mergeTempBranchSequentialPRs(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
	commitStyle string,
) (string, bool) {
	deleteBranch := resolveDeleteBranchSetting(repoInfo, eff)
	mergeMethod := resolveSequentialMergeMethod(eff, commitStyle)
	finalSHA := batch.BatchHeadSHA
	if batch.MemberCommits == nil {
		batch.MemberCommits = make(map[int]string, len(batch.MemberPRs))
	}
	for _, prNum := range batch.MemberPRs {
		pr, err := e.forge.GetPull(ctx, owner, repo, prNum)
		if err != nil {
			e.recordBatchMergeProblem(ctx, batch, fmt.Sprintf("Read member PR #%d during batch merge failed: %v", prNum, err))
			return "", false
		}
		if pr.Merged {
			if pr.MergeCommitSHA != "" {
				finalSHA = pr.MergeCommitSHA
				batch.MemberCommits[prNum] = pr.MergeCommitSHA
			}
			continue
		}
		sha, err := e.forge.MergePull(ctx, owner, repo, prNum, forge.MergeOptions{
			Method:                 mergeMethod,
			HeadCommitID:           pr.HeadSHA,
			DeleteBranchAfterMerge: deleteBranch,
		})
		if err != nil {
			if delay, limited := rateLimitRetryDelay(err); limited {
				e.logger.Warn("forge rate limited during sequential temp-branch merge; retrying after backoff",
					"repo", batch.RepoFullName, "batch", batch.ID, "pr", prNum, "retry_after", delay, "error", err)
				e.recordBatchMergeProblem(ctx, batch, fmt.Sprintf("Rate limited while merging PR #%d; retrying in %s", prNum, delay.Round(time.Second)))
				e.scheduleDelayedWake(owner, repo, delay)
				return "", false
			}
			if errors.Is(err, domain.ErrMergeConflict) || errors.Is(err, domain.ErrHeadDrift) {
				e.abortBatch(ctx, owner, repo, batch, itemByPR, fmt.Sprintf("Sequential merge for PR #%d conflicted or drifted (%v); rebuilding", prNum, err), false)
				return "", false
			}
			e.recordBatchMergeProblem(ctx, batch, fmt.Sprintf("Sequential merge for PR #%d failed: %v", prNum, err))
			return "", false
		}
		if sha != "" {
			finalSHA = sha
			batch.MemberCommits[prNum] = sha
		}
	}
	return finalSHA, true
}

func (e *Engine) finalizeTempBranchBatch(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
	mergeSHA string,
) {
	deleteBranch := resolveDeleteBranchSetting(repoInfo, eff)
	now := e.now()
	for _, prNum := range batch.MemberPRs {
		commitSHA := batch.MemberCommits[prNum]
		if commitSHA == "" {
			commitSHA = mergeSHA
		}
		it, tracked := itemByPR[prNum]
		effectiveMergeSHA := strings.TrimSpace(commitSHA)
		if pr, err := e.forge.GetPull(ctx, owner, repo, prNum); err == nil {
			if strings.TrimSpace(pr.MergeCommitSHA) != "" {
				effectiveMergeSHA = strings.TrimSpace(pr.MergeCommitSHA)
			}
			if deleteBranch && tracked && it.BatchID == batch.ID {
				e.deleteMergedBatchMemberBranch(ctx, owner, repo, repoInfo, batch, pr, it.HeadBranch, prNum)
			}
			e.retargetStackedChildren(ctx, owner, repo, pr)
		}
		if tracked && it.BatchID == batch.ID {
			it.ForceSerial = false
			it.MergedByQueue = true
			it.MergeCommitSHA = effectiveMergeSHA
			clearItemLastError(&it)
			if !e.transitionLocalized(ctx, &it, domain.StateMerged, domain.QueueEventMerged,
				fmt.Sprintf("Merged PR #%d via temp-branch %s (sha=%s)", prNum, domain.FormatCandidateRef(batch.ID), shortSHA(commitSHA)),
				"event_msg.merged", map[string]string{"pr": strconv.Itoa(prNum), "sha": shortSHA(commitSHA)}) {
				return
			}
			delete(itemByPR, prNum)
		}
	}
	e.deleteCandidateBranch(ctx, owner, repo, batch)

	batch.State = domain.BatchMerged
	batch.CompletedAt = now
	batch.UpdatedAt = now
	clearBatchLastError(&batch)
	if err := e.store.UpdateBatch(ctx, batch); err != nil {
		e.logger.Warn("persist merged temp-branch candidate failed", "repo", batch.RepoFullName, "batch", batch.ID, "error", err)
		return
	}
	e.setBisectCap(batch.RepoFullName, batch.BaseBranch, batch.Lane, 0)
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName:  batch.RepoFullName,
		Kind:          string(domain.QueueEventBatchMerged),
		FromState:     string(domain.BatchMerging),
		ToState:       string(domain.BatchMerged),
		HeadSHA:       mergeSHA,
		Message:       fmt.Sprintf("Merged %s (%s) via temp-branch batch (sha=%s)", domain.FormatCandidateRef(batch.ID), formatPRList(batch.MemberPRs), shortSHA(mergeSHA)),
		MessageKey:    "event_msg.batch_merged",
		MessageParams: map[string]string{"ref": domain.FormatCandidateRef(batch.ID), "prs": formatPRList(batch.MemberPRs), "sha": shortSHA(mergeSHA)},
	})
	e.abortStaleBisectSiblings(ctx, owner, repo, batch, mergeSHA, itemByPR)
	e.promoteSpeculativeTrain(ctx, owner, repo, batch.BaseBranch, batch.Lane, mergeSHA, itemByPR)
	e.wakeRemainingAfterBatchMerge(ctx, owner, repo, eff, batch, mergeSHA)
}

// evaluateTempBranchChecks evaluates CI checks for a pushed temporary batch branch (BatchPRNumber == 0),
// accepting commit statuses/check runs plus merge_group or push workflow runs targeting BatchHeadSHA.
func evaluateTempBranchChecks(
	ctx context.Context,
	client forge.Client,
	owner, repo string,
	batch domain.QueueBatch,
	eff domain.EffectivePolicy,
	now time.Time,
) (CheckEvaluation, error) {
	requiredContexts, err := resolveRequiredCheckContexts(ctx, client, owner, repo, batch.BaseBranch, eff)
	if err != nil {
		return CheckEvaluation{}, err
	}
	combined, err := client.GetCombinedStatus(ctx, owner, repo, batch.BatchHeadSHA)
	if err != nil {
		return CheckEvaluation{}, fmt.Errorf("get combined status: %w", err)
	}
	runs, actionsErr := listActionRunsCached(ctx, client, owner, repo, 30)
	if actionsErr != nil {
		runs = nil
	}
	statusByCtx, _ := indexLatestCommitStatuses(combined.Statuses)
	candRuns := latestTempBranchRunsByWorkflow(runs, batch.BatchHeadSHA, batch.BatchBranch)
	if len(requiredContexts) > 0 {
		return evaluateRequiredContextChecks(requiredContexts, statusByCtx, candRuns, batch.StateEnteredAt, eff, now), nil
	}
	if failEval, failed := findFailedActionRun(candRuns, eff, now); failed {
		return failEval, nil
	}
	return evaluateFallbackChecks(statusByCtx, candRuns, batch.BatchHeadSHA, batch.StateEnteredAt, actionsErr, eff, now), nil
}

func latestTempBranchRunsByWorkflow(runs []forge.ActionRun, headSHA, branch string) []forge.ActionRun {
	byWorkflow := make(map[string]forge.ActionRun)
	for _, r := range runs {
		if !strings.EqualFold(r.HeadSHA, headSHA) {
			continue
		}
		if r.Event != "" && r.Event != "pull_request" && r.Event != "pull_request_sync" && r.Event != "merge_group" && r.Event != "push" {
			continue
		}
		if r.Event == "push" && branch != "" && r.HeadBranch != "" && r.HeadBranch != branch {
			continue
		}
		key := workflowKey(r)
		cur, exists := byWorkflow[key]
		if !exists || r.RunNumber > cur.RunNumber || (r.RunNumber == cur.RunNumber && r.ID > cur.ID) {
			byWorkflow[key] = r
		}
	}
	out := make([]forge.ActionRun, 0, len(byWorkflow))
	for _, r := range byWorkflow {
		out = append(out, r)
	}
	return out
}
