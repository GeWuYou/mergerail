package scheduler

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

func indexStackCandidatePRs(repoFullName, defaultBranch string, openPRs []forge.PullRequest) (map[int]forge.PullRequest, map[string]forge.PullRequest) {
	prByNum := make(map[int]forge.PullRequest, len(openPRs))
	byHeadBranch := make(map[string]forge.PullRequest, len(openPRs))
	for _, pr := range openPRs {
		if pr.State != "open" || pr.Merged || isInternalBatchPR(pr) {
			continue
		}
		if pr.HeadRepoFullName != "" && !strings.EqualFold(pr.HeadRepoFullName, repoFullName) {
			continue
		}
		head := strings.TrimSpace(pr.HeadBranch)
		if head == "" || head == defaultBranch {
			continue
		}
		prByNum[pr.Number] = pr
		if existing, exists := byHeadBranch[head]; !exists || pr.Number < existing.Number {
			byHeadBranch[head] = pr
		}
	}
	return prByNum, byHeadBranch
}

func traceStackChainFromTip(tip int, parentOf map[int]int) ([]int, bool) {
	chain := make([]int, 0, 4)
	seen := make(map[int]bool)
	cur := tip
	for {
		if seen[cur] {
			return nil, false
		}
		seen[cur] = true
		chain = append(chain, cur)
		p, hasParent := parentOf[cur]
		if !hasParent {
			break
		}
		cur = p
	}
	if len(chain) < 2 {
		return nil, false
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	return chain, true
}

// DiscoverPRStacks detects stacked pull request chains among openPRs where child PR's BaseBranch
// equals parent PR's HeadBranch (same-repo non-internal PRs), returning ordered chains [root, ..., tip].
func DiscoverPRStacks(repoFullName, defaultBranch string, openPRs []forge.PullRequest) []domain.PRStack {
	prByNum, byHeadBranch := indexStackCandidatePRs(repoFullName, defaultBranch, openPRs)
	parentOf := make(map[int]int)
	childrenByParent := make(map[int][]int)
	for _, pr := range prByNum {
		base := strings.TrimSpace(pr.BaseBranch)
		if base == "" || base == strings.TrimSpace(pr.HeadBranch) {
			continue
		}
		if parent, ok := byHeadBranch[base]; ok && parent.Number != pr.Number {
			parentOf[pr.Number] = parent.Number
			childrenByParent[parent.Number] = append(childrenByParent[parent.Number], pr.Number)
		}
	}

	tips := make([]int, 0)
	for prNum := range parentOf {
		if len(childrenByParent[prNum]) == 0 {
			tips = append(tips, prNum)
		}
	}
	sort.Ints(tips)

	stacks := make([]domain.PRStack, 0, len(tips))
	for _, tip := range tips {
		chain, ok := traceStackChainFromTip(tip, parentOf)
		if !ok {
			continue
		}
		rootBase := strings.TrimSpace(prByNum[chain[0]].BaseBranch)
		if rootBase == "" {
			rootBase = defaultBranch
		}
		stacks = append(stacks, domain.PRStack{
			RepoFullName:   repoFullName,
			RootBaseBranch: rootBase,
			TipPRNumber:    tip,
			MemberPRs:      chain,
			State:          "ACTIVE",
		})
	}
	return stacks
}

// reconcilePRStacks discovers active stacked PR chains and syncs them into SQLite pr_stacks.
func (e *Engine) reconcilePRStacks(ctx context.Context, owner, repo, defaultBranch string, openPRs []forge.PullRequest) {
	fullName := owner + "/" + repo
	discovered := DiscoverPRStacks(fullName, defaultBranch, openPRs)
	activeTips := make(map[int]bool, len(discovered))
	for _, st := range discovered {
		activeTips[st.TipPRNumber] = true
		if _, err := e.store.UpsertPRStack(ctx, st); err != nil {
			e.logger.Warn("upsert discovered PR stack failed", "repo", fullName, "tip", st.TipPRNumber, "error", err)
		}
	}
	existing, err := e.store.ListPRStacksByRepo(ctx, fullName)
	if err != nil {
		return
	}
	for _, old := range existing {
		if !activeTips[old.TipPRNumber] {
			_ = e.store.DeletePRStack(ctx, fullName, old.TipPRNumber)
		}
	}
}

// retargetStackedChildren retargets any open child PRs whose BaseBranch was mergedPR.HeadBranch
// onto mergedPR.BaseBranch (e.g. main) when the parent PR lands.
func (e *Engine) retargetStackedChildren(ctx context.Context, owner, repo string, mergedPR forge.PullRequest) {
	updater, ok := e.forge.(forge.PullBaseUpdater)
	if !ok {
		return
	}
	headBranch := strings.TrimSpace(mergedPR.HeadBranch)
	targetBase := strings.TrimSpace(mergedPR.BaseBranch)
	if headBranch == "" || targetBase == "" || headBranch == targetBase {
		return
	}
	openPRs, err := e.forge.ListOpenPulls(ctx, owner, repo)
	if err != nil {
		return
	}
	fullName := owner + "/" + repo
	retargeted := false
	for _, child := range openPRs {
		if child.Number == mergedPR.Number || child.Merged || child.State != "open" {
			continue
		}
		if strings.TrimSpace(child.BaseBranch) != headBranch {
			continue
		}
		if err := updater.UpdatePullBase(ctx, owner, repo, child.Number, targetBase); err != nil {
			e.logger.Warn("retarget stacked child PR failed", "repo", fullName, "parent", mergedPR.Number, "child", child.Number, "base", targetBase, "error", err)
			continue
		}
		retargeted = true
		if it, err := e.store.GetOpenQueueItem(ctx, fullName, child.Number); err == nil && it != nil {
			it.BaseBranch = targetBase
			it.UpdatedAt = e.now()
			_ = e.store.UpdateQueueItem(ctx, *it)
		}
		_ = e.store.AppendEvent(ctx, domain.AuditEvent{
			RepoFullName:  fullName,
			PRNumber:      child.Number,
			Kind:          string(domain.QueueEventBaseRetargeted),
			HeadSHA:       child.HeadSHA,
			Message:       fmt.Sprintf("Auto-retargeted stacked child PR #%d onto %s after parent PR #%d merged", child.Number, targetBase, mergedPR.Number),
			MessageKey:    "event_msg.base_retargeted",
			MessageParams: map[string]string{"base": targetBase},
		})
	}
	if retargeted {
		e.NotifyRepo(owner, repo)
	}
}

func collectQueuedStackMembers(memberPRs []int, queuedByPR map[int]domain.QueueItem) ([]domain.QueueItem, bool) {
	if len(memberPRs) < 2 {
		return nil, false
	}
	members := make([]domain.QueueItem, 0, len(memberPRs))
	for _, prNum := range memberPRs {
		it, ok := queuedByPR[prNum]
		if !ok {
			return nil, false
		}
		members = append(members, it)
	}
	return members, true
}

func batchMemberIndex(memberPRs []int, prNum int) int {
	for idx, n := range memberPRs {
		if n == prNum {
			return idx
		}
	}
	return -1
}

// batchMemberPredecessorHeadBranch resolves the HeadBranch of batch.MemberPRs[memberIdx-1]
// for stacked atomic batches using live PRs, tracked queue items, or a pre-captured head map.
func batchMemberPredecessorHeadBranch(
	batch domain.QueueBatch,
	memberIdx int,
	prByNum map[int]forge.PullRequest,
	itemByPR map[int]domain.QueueItem,
	headByPR map[int]string,
) string {
	if memberIdx <= 0 || memberIdx >= len(batch.MemberPRs) {
		return ""
	}
	predNum := batch.MemberPRs[memberIdx-1]
	if prByNum != nil {
		if predPR, ok := prByNum[predNum]; ok && strings.TrimSpace(predPR.HeadBranch) != "" {
			return strings.TrimSpace(predPR.HeadBranch)
		}
	}
	if headByPR != nil {
		if head := strings.TrimSpace(headByPR[predNum]); head != "" {
			return head
		}
	}
	if itemByPR != nil {
		if predIt, ok := itemByPR[predNum]; ok && strings.TrimSpace(predIt.HeadBranch) != "" {
			return strings.TrimSpace(predIt.HeadBranch)
		}
	}
	return ""
}

// isBatchMemberBaseValid reports whether memberBaseBranch is a valid target branch for
// batch.MemberPRs[memberIdx]. Every member may target batch.BaseBranch; stacked child
// members (memberIdx > 0) may also target their immediate predecessor's HeadBranch so
// long as their tracked queue item also targeted that predecessor branch.
func isBatchMemberBaseValid(
	batch domain.QueueBatch,
	memberIdx int,
	memberBaseBranch, trackedBaseBranch, predHeadBranch string,
) bool {
	if memberBaseBranch == batch.BaseBranch {
		return true
	}
	if memberIdx <= 0 || predHeadBranch == "" {
		return false
	}
	if memberBaseBranch != predHeadBranch {
		return false
	}
	return trackedBaseBranch == "" || trackedBaseBranch == predHeadBranch
}

// tryStartStackedBatch launches an atomic batch testing all members of a queued PR stack
// (root -> child1 -> ... -> tip) together onto the stack's root base branch.
func (e *Engine) tryStartStackedBatch(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	reloaded []domain.QueueItem,
	activeBatches []domain.QueueBatch,
) bool {
	if !eff.Enabled || eff.Paused || eff.DryRun || !eff.BatchEnabled || e.gitBuilder == nil {
		return false
	}
	fullName := owner + "/" + repo
	if e.shouldApplyRunnerBackpressure(eff, fullName) {
		return false
	}
	stacks, err := e.store.ListPRStacksByRepo(ctx, fullName)
	if err != nil || len(stacks) == 0 {
		return false
	}
	queuedByPR := make(map[int]domain.QueueItem, len(reloaded))
	for _, it := range reloaded {
		if it.State == domain.StateQueued && !it.ForceSerial {
			queuedByPR[it.PRNumber] = it
		}
	}
	maxSize := eff.EffectiveBatchMaxSize()
	now := e.now()
	activeLanes := collectActiveBranchLanes(reloaded, activeBatches)
	for _, st := range stacks {
		if e.tryStartSingleStack(ctx, owner, repo, fullName, repoInfo, eff, st, queuedByPR, activeLanes, maxSize, now) {
			return true
		}
	}
	return false
}

func (e *Engine) tryStartSingleStack(
	ctx context.Context,
	owner, repo, fullName string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	st domain.PRStack,
	queuedByPR map[int]domain.QueueItem,
	activeLanes activeBranchLanes,
	maxSize int,
	now time.Time,
) bool {
	members, ok := collectQueuedStackMembers(st.MemberPRs, queuedByPR)
	if !ok || len(members) > maxSize {
		return false
	}
	lane := aggregateStackLane(members)
	if activeLanes.blocks(st.RootBaseBranch, lane) {
		return false
	}
	if waitRem := e.batchRetryBackoffRemaining(fullName, st.RootBaseBranch, lane, now); waitRem > 0 {
		e.scheduleDelayedWake(owner, repo, waitRem)
		return false
	}
	compatible, _, _ := e.checkBatchCompatibility(ctx, owner, repo, repoInfo, st.RootBaseBranch, eff.EffectiveBatchCommitStyle())
	if !compatible {
		return false
	}
	opts := candidateOpts{
		BaseBranch:       st.RootBaseBranch,
		Lane:             lane,
		AllowManualMerge: repoInfo.AllowManualMerge,
		ReserveSlot:      true,
	}
	return e.startCandidateWithOpts(ctx, owner, repo, eff, members, opts)
}

// aggregateStackLane computes the worst-case lane across all members of an atomic PR stack:
// if any member is LaneShared or members span multiple lanes, the stack requires LaneShared.
func aggregateStackLane(members []domain.QueueItem) string {
	if len(members) == 0 {
		return domain.LaneShared
	}
	lane := normalizeLane(members[0].Lane)
	if lane == domain.LaneShared {
		return domain.LaneShared
	}
	for _, m := range members[1:] {
		if normalizeLane(m.Lane) != lane {
			return domain.LaneShared
		}
	}
	return lane
}
