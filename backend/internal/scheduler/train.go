package scheduler

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

const maxDeferredConflictKeys = 256

type trainState struct {
	mu                  sync.Mutex
	bisectCaps          map[string]int
	bisectMeta          map[string]serialBisectMeta
	deferredConflicts   map[string]struct{}
	retryNotBefore      map[string]time.Time
	batchTimeoutRetries map[string]int
}

func newTrainState() *trainState {
	return &trainState{
		bisectCaps:          make(map[string]int),
		bisectMeta:          make(map[string]serialBisectMeta),
		deferredConflicts:   make(map[string]struct{}),
		retryNotBefore:      make(map[string]time.Time),
		batchTimeoutRetries: make(map[string]int),
	}
}

func (e *Engine) ensureTrainState() *trainState {
	if e.train == nil {
		e.train = newTrainState()
	}
	return e.train
}

func (e *Engine) getBisectCap(fullName, baseBranch, lane string) int {
	ts := e.ensureTrainState()
	key := repoBranchLaneKey(fullName, baseBranch, lane)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	return ts.bisectCaps[key]
}

func (e *Engine) setBisectCap(fullName, baseBranch, lane string, capSize int) {
	ts := e.ensureTrainState()
	key := repoBranchLaneKey(fullName, baseBranch, lane)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if capSize <= 0 {
		delete(ts.bisectCaps, key)
		delete(ts.bisectMeta, key)
	} else {
		ts.bisectCaps[key] = capSize
	}
}

func (e *Engine) setBatchRetryBackoff(fullName, baseBranch, lane string, until time.Time) {
	ts := e.ensureTrainState()
	key := repoBranchLaneKey(fullName, baseBranch, lane)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if ts.retryNotBefore == nil {
		ts.retryNotBefore = make(map[string]time.Time)
	}
	if until.IsZero() {
		delete(ts.retryNotBefore, key)
	} else {
		ts.retryNotBefore[key] = until
	}
}

func (e *Engine) batchRetryBackoffRemaining(fullName, baseBranch, lane string, now time.Time) time.Duration {
	ts := e.ensureTrainState()
	key := repoBranchLaneKey(fullName, baseBranch, lane)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	until, ok := ts.retryNotBefore[key]
	if !ok {
		return 0
	}
	rem := until.Sub(now)
	if rem <= 0 {
		delete(ts.retryNotBefore, key)
		return 0
	}
	return rem
}

func deferredConflictKey(fullName, baseBranch, lane, parentSHA string, prNum int, headSHA string) string {
	return repoBranchLaneKey(fullName, baseBranch, lane) + "\x00" + strings.ToLower(parentSHA) + "\x00" + strconv.Itoa(prNum) + "\x00" + strings.ToLower(headSHA)
}

func (e *Engine) isDeferredConflict(fullName, baseBranch, lane, parentSHA string, prNum int, headSHA string) bool {
	if parentSHA == "" || headSHA == "" {
		return false
	}
	ts := e.ensureTrainState()
	key := deferredConflictKey(fullName, baseBranch, lane, parentSHA, prNum, headSHA)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	_, ok := ts.deferredConflicts[key]
	return ok
}

func (e *Engine) markDeferredConflict(fullName, baseBranch, lane, parentSHA string, prNum int, headSHA string) bool {
	if parentSHA == "" || headSHA == "" {
		return false
	}
	ts := e.ensureTrainState()
	key := deferredConflictKey(fullName, baseBranch, lane, parentSHA, prNum, headSHA)
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if _, exists := ts.deferredConflicts[key]; exists {
		return false
	}
	if len(ts.deferredConflicts) >= maxDeferredConflictKeys {
		clear(ts.deferredConflicts)
	}
	ts.deferredConflicts[key] = struct{}{}
	return true
}

func (e *Engine) clearDeferredConflictsForBranch(fullName, baseBranch, lane string) {
	ts := e.ensureTrainState()
	prefix := repoBranchLaneKey(fullName, baseBranch, lane) + "\x00"
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for k := range ts.deferredConflicts {
		if strings.HasPrefix(k, prefix) {
			delete(ts.deferredConflicts, k)
		}
	}
}

func (e *Engine) usesSpeculativeTrain(eff domain.EffectivePolicy) bool {
	return eff.Enabled && !eff.Paused && !eff.DryRun &&
		eff.BatchEnabled && eff.EffectiveSpeculativeDepth() > 1 &&
		e.usesVerifiedFastForward(eff) && e.gitBuilder != nil
}

type trainParentSpec struct {
	parentSHA     string
	parentRef     string
	parentBatchID string
	nextPos       int
}

// tryStartSpeculativeTrainSlot launches a trailing speculative slot (TrainPosition >= 1)
// behind an active deterministic head/batch when speculative_depth > 1 and pool capacity permits.
func (e *Engine) tryStartSpeculativeTrainSlot(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	reloaded []domain.QueueItem,
	activeBatches []domain.QueueBatch,
) bool {
	if !e.usesSpeculativeTrain(eff) {
		return false
	}
	if eff.EffectiveBatchCommitStyle() == "squash" {
		if !repoInfo.AllowManualMerge {
			return false
		}
	} else if !repoInfo.AutodetectManualMerge {
		return false
	}
	fullName := owner + "/" + repo
	if e.shouldPauseForOfflineRunners(eff, fullName) || e.isSpeculativeBackpressured(eff, fullName) {
		return false
	}
	reloaded = e.applyFreezeFilter(owner, repo, eff, reloaded)
	bySlotQueued := groupNonSerialQueuedBySlot(reloaded)
	if len(bySlotQueued) == 0 {
		return false
	}
	activeLanes := collectActiveBranchLanes(reloaded, activeBatches)
	batchesBySlot := groupActiveBatchesBySlot(activeBatches)
	serialHeadBySlot := indexActiveSerialHeadsBySlot(reloaded)

	slotKeys := make([]string, 0, len(bySlotQueued))
	for slotKey, queued := range bySlotQueued {
		sort.Slice(queued, func(i, j int) bool { return domain.PriorityLess(queued[i], queued[j]) })
		bySlotQueued[slotKey] = queued
		slotKeys = append(slotKeys, slotKey)
	}
	sort.Slice(slotKeys, func(i, j int) bool {
		a, b := bySlotQueued[slotKeys[i]][0], bySlotQueued[slotKeys[j]][0]
		if domain.PriorityLess(a, b) {
			return true
		}
		if domain.PriorityLess(b, a) {
			return false
		}
		return slotKeys[i] < slotKeys[j]
	})

	started := false
	for _, slotKey := range slotKeys {
		baseBranch, lane := splitBranchLaneKey(slotKey)
		if activeLanes.hasOtherConflictingLane(baseBranch, lane) {
			continue
		}
		if e.tryStartSpeculativeSlotForBranch(ctx, owner, repo, repoInfo, eff, baseBranch, lane, bySlotQueued[slotKey], batchesBySlot[slotKey], serialHeadBySlot[slotKey]) {
			started = true
		}
	}
	return started
}

func (e *Engine) tryStartSpeculativeSlotForBranch(
	ctx context.Context,
	owner, repo string,
	repoInfo forge.Repository,
	eff domain.EffectivePolicy,
	baseBranch, lane string,
	queued []domain.QueueItem,
	branchBatches []domain.QueueBatch,
	serialHead *domain.QueueItem,
) bool {
	depth := eff.EffectiveSpeculativeDepth()
	parent, ok := resolveSpeculativeTrainParent(branchBatches, serialHead, depth)
	if !ok {
		return false
	}
	eligible := e.selectEligibleTrainCandidates(eff, owner+"/"+repo, baseBranch, lane, parent.parentSHA, queued, eff.EffectiveBatchMaxSize())
	if len(eligible) == 0 {
		return false
	}
	compatible, _, _ := e.checkBatchCompatibility(ctx, owner, repo, repoInfo, baseBranch, eff.EffectiveBatchCommitStyle())
	if !compatible {
		return false
	}
	return e.startCandidateWithOpts(ctx, owner, repo, eff, eligible, candidateOpts{
		BaseBranch:             baseBranch,
		Lane:                   lane,
		BaseSHA:                parent.parentSHA,
		BaseRef:                parent.parentRef,
		ParentBatchID:          parent.parentBatchID,
		TrainPosition:          parent.nextPos,
		Single:                 len(eligible) == 1,
		AllowManualMerge:       repoInfo.AllowManualMerge,
		AllowBaseConflictDefer: true,
		ReserveSlot:            true,
	})
}

func groupNonSerialQueuedBySlot(items []domain.QueueItem) map[string][]domain.QueueItem {
	bySlot := make(map[string][]domain.QueueItem)
	for _, it := range items {
		if it.State == domain.StateQueued && !it.ForceSerial {
			key := branchLaneKey(it.BaseBranch, it.Lane)
			bySlot[key] = append(bySlot[key], it)
		}
	}
	return bySlot
}

func groupActiveBatchesBySlot(activeBatches []domain.QueueBatch) map[string][]domain.QueueBatch {
	bySlot := make(map[string][]domain.QueueBatch)
	for _, b := range activeBatches {
		if b.State.IsActive() {
			key := branchLaneKey(b.BaseBranch, b.Lane)
			bySlot[key] = append(bySlot[key], b)
		}
	}
	return bySlot
}

func indexActiveSerialHeadsBySlot(items []domain.QueueItem) map[string]*domain.QueueItem {
	heads := make(map[string]*domain.QueueItem)
	for i := range items {
		it := items[i]
		if it.BatchID == "" && it.State.IsActive() {
			cp := it
			heads[branchLaneKey(it.BaseBranch, it.Lane)] = &cp
		}
	}
	return heads
}

func resolveSpeculativeTrainParent(branchBatches []domain.QueueBatch, serialHead *domain.QueueItem, depth int) (trainParentSpec, bool) {
	for _, b := range branchBatches {
		if b.CandidateKind == domain.CandidateKindBisect {
			return trainParentSpec{}, false
		}
	}
	sort.Slice(branchBatches, func(i, j int) bool {
		if branchBatches[i].TrainPosition != branchBatches[j].TrainPosition {
			return branchBatches[i].TrainPosition < branchBatches[j].TrainPosition
		}
		return branchBatches[i].ID < branchBatches[j].ID
	})
	chainLen := len(branchBatches)
	if serialHead != nil && (len(branchBatches) == 0 || branchBatches[0].TrainPosition > 0) {
		chainLen++
	}
	if chainLen == 0 || chainLen >= depth {
		return trainParentSpec{}, false
	}
	if len(branchBatches) > 0 {
		tail := branchBatches[len(branchBatches)-1]
		if tail.State == domain.BatchBuilding || tail.BatchHeadSHA == "" || tail.BatchBranch == "" || tail.TrainPosition+1 >= depth {
			return trainParentSpec{}, false
		}
		return trainParentSpec{
			parentSHA:     tail.BatchHeadSHA,
			parentRef:     "refs/heads/" + tail.BatchBranch,
			parentBatchID: tail.ID,
			nextPos:       tail.TrainPosition + 1,
		}, true
	}
	if serialHead == nil || (serialHead.State != domain.StateWaitingCI && serialHead.State != domain.StateMerging) || serialHead.HeadSHA == "" || 1 >= depth {
		return trainParentSpec{}, false
	}
	return trainParentSpec{
		parentSHA: serialHead.HeadSHA,
		parentRef: fmt.Sprintf("refs/pull/%d/head", serialHead.PRNumber),
		nextPos:   1,
	}, true
}

func (e *Engine) selectEligibleTrainCandidates(eff domain.EffectivePolicy, fullName, baseBranch, lane, parentSHA string, queued []domain.QueueItem, maxSize int) []domain.QueueItem {
	sort.Slice(queued, func(i, j int) bool { return domain.PriorityLess(queued[i], queued[j]) })
	eligible := make([]domain.QueueItem, 0, len(queued))
	for _, cand := range queued {
		if !e.isDeferredConflict(fullName, baseBranch, lane, parentSHA, cand.PRNumber, cand.HeadSHA) {
			eligible = append(eligible, cand)
		}
	}
	eligible, _ = isolatePriorityLaneCandidates(eligible)
	eligible = isolateBatchCandidatesByAuthorClass(eff, eligible)
	if len(eligible) > maxSize {
		eligible = eligible[:maxSize]
	}
	return eligible
}

func (e *Engine) ensureRepoItemMap(ctx context.Context, fullName string, itemByPR map[int]domain.QueueItem) map[int]domain.QueueItem {
	if itemByPR != nil {
		return itemByPR
	}
	items, err := e.store.ListOpenQueueItemsByRepo(ctx, fullName)
	if err != nil {
		return map[int]domain.QueueItem{}
	}
	out := make(map[int]domain.QueueItem, len(items))
	for _, it := range items {
		out[it.PRNumber] = it
	}
	return out
}

// promoteSpeculativeTrain advances remaining active batches on (repo, baseBranch, lane)
// by decrementing TrainPosition after slot 0 merges into main at mergedSHA.
func (e *Engine) promoteSpeculativeTrain(
	ctx context.Context,
	owner, repo, baseBranch, lane, mergedSHA string,
	itemByPR map[int]domain.QueueItem,
) {
	fullName := owner + "/" + repo
	e.clearDeferredConflictsForBranch(fullName, baseBranch, lane)
	e.clearBatchTimeoutRetriesForBranch(fullName, baseBranch, lane)
	trailing := e.listTrailingBatches(ctx, fullName, baseBranch, lane, 0)
	if len(trailing) == 0 {
		return
	}
	sort.Slice(trailing, func(i, j int) bool { return trailing[i].TrainPosition < trailing[j].TrainPosition })
	itemByPR = e.ensureRepoItemMap(ctx, fullName, itemByPR)

	if mergedSHA != "" && !strings.EqualFold(trailing[0].BaseSHA, mergedSHA) {
		e.abortSpeculativeDescendants(ctx, owner, repo, baseBranch, lane, 0, itemByPR,
			fmt.Sprintf("Head merged at %s but trailing %s expected %s; rebuilding train", shortSHA(mergedSHA), domain.FormatCandidateRef(trailing[0].ID), shortSHA(trailing[0].BaseSHA)))
		return
	}

	now := e.now()
	for _, b := range trailing {
		oldPos := b.TrainPosition
		b.TrainPosition = oldPos - 1
		if b.TrainPosition == 0 {
			b.ParentBatchID = ""
		}
		b.UpdatedAt = now
		if err := e.store.UpdateBatch(ctx, b); err != nil {
			e.logger.Warn("promote speculative train slot failed", "repo", fullName, "batch", b.ID, "error", err)
			return
		}
		_ = e.store.AppendEvent(ctx, domain.AuditEvent{
			RepoFullName:  fullName,
			PRNumber:      b.BatchPRNumber,
			Kind:          string(domain.QueueEventTrainPromoted),
			FromState:     string(b.State),
			ToState:       string(b.State),
			HeadSHA:       b.BatchHeadSHA,
			Message:       fmt.Sprintf("Promoted %s (%s) from train slot %d to slot %d after predecessor merged (%s)", domain.FormatCandidateRef(b.ID), formatPRList(b.MemberPRs), oldPos, b.TrainPosition, shortSHA(mergedSHA)),
			MessageKey:    "event_msg.train_promoted",
			MessageParams: map[string]string{"ref": domain.FormatCandidateRef(b.ID), "prs": formatPRList(b.MemberPRs), "from_slot": strconv.Itoa(oldPos), "to_slot": strconv.Itoa(b.TrainPosition), "sha": shortSHA(mergedSHA)},
		})
	}
	e.NotifyRepo(owner, repo)
}

func (e *Engine) listTrailingBatches(ctx context.Context, fullName, baseBranch, lane string, minPosition int) []domain.QueueBatch {
	batches, err := e.store.ListActiveBatchesByRepo(ctx, fullName)
	if err != nil || len(batches) == 0 {
		return nil
	}
	normLane := normalizeLane(lane)
	var trailing []domain.QueueBatch
	for _, b := range batches {
		if b.BaseBranch == baseBranch && normalizeLane(b.Lane) == normLane && b.TrainPosition > minPosition && b.CandidateKind != domain.CandidateKindBisect {
			trailing = append(trailing, b)
		}
	}
	return trailing
}

func (e *Engine) cascadeAbortBatchAndDescendants(
	ctx context.Context,
	owner, repo string,
	batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
	reason string,
) bool {
	e.abortSpeculativeDescendants(ctx, owner, repo, batch.BaseBranch, batch.Lane, batch.TrainPosition, itemByPR, reason)
	return e.abortBatch(ctx, owner, repo, batch, itemByPR, reason, false)
}

// abortSpeculativeDescendants aborts all active batches strictly behind fromPosition
// (TrainPosition > fromPosition) in descending position order, returning members to QUEUED.
func (e *Engine) abortSpeculativeDescendants(
	ctx context.Context,
	owner, repo, baseBranch, lane string,
	fromPosition int,
	itemByPR map[int]domain.QueueItem,
	reason string,
) {
	fullName := owner + "/" + repo
	e.clearDeferredConflictsForBranch(fullName, baseBranch, lane)
	descendants := e.listTrailingBatches(ctx, fullName, baseBranch, lane, fromPosition)
	if len(descendants) == 0 {
		return
	}
	itemByPR = e.ensureRepoItemMap(ctx, fullName, itemByPR)
	sort.Slice(descendants, func(i, j int) bool { return descendants[i].TrainPosition > descendants[j].TrainPosition })
	for _, b := range descendants {
		e.cleanupBatchRemote(ctx, owner, repo, b)
		e.finishTrainCascadeAbort(ctx, owner, repo, b, itemByPR, reason)
	}
}

func (e *Engine) finishTrainCascadeAbort(
	ctx context.Context,
	owner, repo string,
	batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
	reason string,
) {
	now := e.now()
	previous := batch.State
	batch.State = domain.BatchAborted
	batch.LastError = reason
	batch.CompletedAt = now
	batch.UpdatedAt = now
	for _, prNum := range batch.MemberPRs {
		if it, ok := itemByPR[prNum]; ok && it.BatchID == batch.ID {
			it.BatchID = ""
			it.ForceSerial = false
			if !e.transition(ctx, &it, domain.StateQueued, domain.QueueEventTrainCascadeAborted, reason) {
				return
			}
			itemByPR[prNum] = it
		}
	}
	if err := e.store.UpdateBatch(ctx, batch); err != nil {
		e.logger.Warn("persist cascade-aborted batch failed", "repo", batch.RepoFullName, "batch", batch.ID, "error", err)
		return
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: batch.RepoFullName,
		PRNumber:     batch.BatchPRNumber,
		Kind:         string(domain.QueueEventTrainCascadeAborted),
		FromState:    string(previous),
		ToState:      string(domain.BatchAborted),
		HeadSHA:      batch.BatchHeadSHA,
		Message:      reason,
	})
	e.NotifyRepo(owner, repo)
}
