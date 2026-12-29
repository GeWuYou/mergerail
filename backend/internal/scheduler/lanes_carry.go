package scheduler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/gitops"
)

// tryCarryGreenBatchOnDisjointBase checks whether baseBranch's advance from batch.BaseSHA to newBaseSHA
// modified ZERO files overlapping batch.Lane's path globs and ZERO global/shared config files.
// When disjoint, it rebases/merges-forward the candidate onto newBaseSHA and preserves green CI state.
func (e *Engine) tryCarryGreenBatchOnDisjointBase(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	batch *domain.QueueBatch,
	newBaseSHA string,
	itemByPR map[int]domain.QueueItem,
) bool {
	if !eff.LaneCarryGreenOnDisjointBase || eff.DryRun || e.gitBuilder == nil {
		return false
	}
	if batch.State != domain.BatchWaitingCI && batch.State != domain.BatchMerging {
		return false
	}
	lane := normalizeLane(batch.Lane)
	if lane == "" || lane == domain.LaneShared || len(eff.Lanes) == 0 {
		return false
	}
	carrier, ok := e.gitBuilder.(gitops.DisjointLaneCarrier)
	if !ok {
		return false
	}
	changedFiles, err := carrier.DiffChangedFiles(ctx, owner, repo, batch.BaseBranch, batch.BaseSHA, newBaseSHA)
	if err != nil {
		e.logger.Warn("disjoint lane diff failed; falling back to normal batch rebuild",
			"repo", batch.RepoFullName, "batch", batch.ID, "lane", lane, "error", err)
		return false
	}
	if !domain.BaseChangesDisjointFromLane(eff.Lanes, lane, changedFiles) {
		return false
	}
	botLogin := "merge-queue-bot"
	if u, ok := e.BotUser(); ok && u.Login != "" {
		botLogin = u.Login
	}
	newHeadSHA, err := carrier.CarryForwardCandidate(ctx, gitops.CarryForwardRequest{
		Owner:         owner,
		Repo:          repo,
		BaseBranch:    batch.BaseBranch,
		OldBaseSHA:    batch.BaseSHA,
		NewBaseSHA:    newBaseSHA,
		CandidateRef:  "refs/heads/" + batch.BatchBranch,
		TargetBranch:  batch.BatchBranch,
		CandidateSHA:  batch.BatchHeadSHA,
		AuthorName:    botLogin,
		AuthorEmail:   botLogin + "@noreply.localhost",
		CommitMessage: fmt.Sprintf("Carry forward lane %s candidate %s onto %s (%s)", lane, domain.FormatCandidateRef(batch.ID), batch.BaseBranch, shortSHA(newBaseSHA)),
	})
	if err != nil {
		e.logger.Warn("disjoint lane batch carry-forward failed; falling back to rebuild",
			"repo", batch.RepoFullName, "batch", batch.ID, "lane", lane, "error", err)
		return false
	}
	now := e.now()
	prevState := batch.State
	batch.BaseSHA = newBaseSHA
	batch.BatchHeadSHA = newHeadSHA
	batch.State = domain.BatchWaitingCI
	batch.StateEnteredAt = now
	batch.CIObservation = domain.CIObservation{}
	batch.UpdatedAt = now
	clearBatchLastError(batch)
	if err := e.store.UpdateBatch(ctx, *batch); err != nil {
		e.logger.Warn("persist carried-forward batch failed", "repo", batch.RepoFullName, "batch", batch.ID, "error", err)
		return false
	}
	for _, prNum := range batch.MemberPRs {
		if it, ok := itemByPR[prNum]; ok {
			it.BaseSHA = newBaseSHA
			it.CIStartedAt = now
			it.UpdatedAt = now
			if it.State == domain.StateMerging {
				it.State = domain.StateWaitingCI
				it.StateEnteredAt = now
			}
			_ = e.store.UpdateQueueItem(ctx, it)
			itemByPR[prNum] = it
		}
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: batch.RepoFullName,
		PRNumber:     batch.BatchPRNumber,
		Kind:         string(domain.QueueEventBranchUpdated),
		FromState:    string(prevState),
		ToState:      string(batch.State),
		HeadSHA:      newHeadSHA,
		Message:      fmt.Sprintf("Carried lane %q candidate %s forward onto disjoint %s (%s); re-entering CI verification", lane, domain.FormatCandidateRef(batch.ID), batch.BaseBranch, shortSHA(newBaseSHA)),
	})
	e.scheduleDelayedWake(owner, repo, 3*time.Second)
	return true
}

// tryCarryGreenSerialOnDisjointBase rebases/merges-forward an active serial PR in WAITING_CI or MERGING
// onto newBaseSHA when all files changed between item.BaseSHA and newBaseSHA are strictly disjoint from item.Lane.
func (e *Engine) tryCarryGreenSerialOnDisjointBase(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	item *domain.QueueItem,
	pr forge.PullRequest,
	newBaseSHA string,
) bool {
	if !eff.LaneCarryGreenOnDisjointBase || eff.DryRun || e.gitBuilder == nil {
		return false
	}
	if item.State != domain.StateWaitingCI && item.State != domain.StateMerging {
		return false
	}
	lane := normalizeLane(item.Lane)
	if lane == "" || lane == domain.LaneShared || len(eff.Lanes) == 0 {
		return false
	}
	if pr.HeadRepoFullName != "" && !strings.EqualFold(pr.HeadRepoFullName, item.RepoFullName) {
		return false
	}
	carrier, ok := e.gitBuilder.(gitops.DisjointLaneCarrier)
	if !ok {
		return false
	}
	changedFiles, err := carrier.DiffChangedFiles(ctx, owner, repo, pr.BaseBranch, item.BaseSHA, newBaseSHA)
	if err != nil || !domain.BaseChangesDisjointFromLane(eff.Lanes, lane, changedFiles) {
		return false
	}
	botLogin := "merge-queue-bot"
	if u, ok := e.BotUser(); ok && u.Login != "" {
		botLogin = u.Login
	}
	newHeadSHA, err := carrier.CarryForwardCandidate(ctx, gitops.CarryForwardRequest{
		Owner:         owner,
		Repo:          repo,
		BaseBranch:    pr.BaseBranch,
		OldBaseSHA:    item.BaseSHA,
		NewBaseSHA:    newBaseSHA,
		CandidateRef:  "refs/heads/" + pr.HeadBranch,
		TargetBranch:  pr.HeadBranch,
		CandidateSHA:  item.HeadSHA,
		AuthorName:    botLogin,
		AuthorEmail:   botLogin + "@noreply.localhost",
		CommitMessage: fmt.Sprintf("Carry forward lane %s PR #%d onto disjoint %s (%s)", lane, pr.Number, pr.BaseBranch, shortSHA(newBaseSHA)),
	})
	if err != nil {
		e.logger.Warn("disjoint lane serial carry-forward failed; falling back to branch update",
			"repo", item.RepoFullName, "pr", item.PRNumber, "lane", lane, "error", err)
		return false
	}
	now := e.now()
	prevState := item.State
	item.BaseSHA = newBaseSHA
	item.HeadSHA = newHeadSHA
	item.BotUpdatedSHA = newHeadSHA
	item.State = domain.StateWaitingCI
	item.StateEnteredAt = now
	item.CIStartedAt = now
	item.CIObservation = domain.CIObservation{}
	item.UpdatedAt = now
	clearItemLastError(item)
	if err := e.store.UpdateQueueItem(ctx, *item); err != nil {
		return false
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: item.RepoFullName,
		PRNumber:     item.PRNumber,
		Kind:         string(domain.QueueEventBranchUpdated),
		FromState:    string(prevState),
		ToState:      string(item.State),
		HeadSHA:      newHeadSHA,
		Message:      fmt.Sprintf("Carried lane %q PR #%d forward onto disjoint %s (%s); re-entering CI verification", lane, item.PRNumber, pr.BaseBranch, shortSHA(newBaseSHA)),
	})
	e.scheduleDelayedWake(owner, repo, 3*time.Second)
	return true
}
