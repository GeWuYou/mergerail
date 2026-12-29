package scheduler

import (
	"context"
	"fmt"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

func (e *Engine) commitFallbackBatchAndMembers(
	ctx context.Context, owner, repo string,
	eff domain.EffectivePolicy, batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
	retryOnTimeout bool,
	strategy string, useBisect bool, reason, ciURL string,
) bool {
	ref := domain.FormatCandidateRef(batch.ID)
	prs := formatPRList(batch.MemberPRs)
	msg := fmt.Sprintf("Candidate %s failed CI; falling back to %s isolation (%s)", ref, strategy, reason)
	msgKey := "event_msg.batch_fallback"
	msgParams := map[string]string{"ref": ref, "prs": prs, "reason": reason, "strategy": strategy}
	if retryOnTimeout {
		msg = fmt.Sprintf("Candidate %s (%s) CI timed out (%s); requeuing for retry without bisecting", ref, prs, reason)
		msgKey = "event_msg.batch_timeout_retry"
		msgParams = map[string]string{"ref": ref, "prs": prs, "reason": reason}
	}
	transitions := make([]batchMemberTransition, 0, len(batch.MemberPRs))
	for _, prNum := range batch.MemberPRs {
		it, ok := itemByPR[prNum]
		if !ok || it.BatchID != batch.ID {
			continue
		}
		prev := it.State
		it.BatchID = ""
		if !useBisect && !retryOnTimeout {
			it.ForceSerial = true
		}
		transitions = append(transitions, batchMemberTransition{
			item:      it,
			prevState: prev,
			nextState: domain.StateQueued,
			kind:      domain.QueueEventBatchFallback,
			msg:       msg,
			msgKey:    msgKey,
			msgParams: msgParams,
		})
	}
	if err := e.commitBatchAndMemberTransitions(ctx, batch, transitions); err != nil {
		e.logger.Warn("persist candidate fallback failed", "repo", batch.RepoFullName, "batch", batch.ID, "error", err)
		return false
	}
	for _, tr := range transitions {
		itemByPR[tr.item.PRNumber] = tr.item
		e.postBatchFallbackComment(ctx, owner, repo, eff, batch, tr.item.PRNumber, retryOnTimeout, useBisect, reason, ciURL)
	}
	return true
}

type batchMemberTransition struct {
	item      domain.QueueItem
	prevState domain.QueueState
	nextState domain.QueueState
	kind      domain.QueueEventKind
	msg       string
	msgKey    string
	msgParams map[string]string
}

// commitBatchAndMemberTransitions atomically persists the updated batch and all member
// queue-item state transitions in a single store transaction when supported, then records
// lifecycle audit events and publishes PR commit statuses.
func (e *Engine) commitBatchAndMemberTransitions(
	ctx context.Context,
	batch domain.QueueBatch,
	transitions []batchMemberTransition,
) error {
	now := e.now()
	items := make([]domain.QueueItem, len(transitions))
	for i := range transitions {
		it := transitions[i].item
		it.State = transitions[i].nextState
		it.StateEnteredAt = now
		it.UpdatedAt = now
		if it.State.IsTerminal() {
			it.CompletedAt = now
			if it.State == domain.StateMerged {
				e.invalidateETACache(it.RepoFullName)
			}
			_ = e.store.ReplaceCrossRepoDependencies(ctx, it.RepoFullName, it.PRNumber, nil)
		}
		transitions[i].item = it
		items[i] = it
	}
	if txStore, ok := e.store.(store.BatchStateTransactioner); ok {
		if err := txStore.CommitBatchAndItems(ctx, batch, items); err != nil {
			return err
		}
	} else {
		for _, it := range items {
			if err := e.store.UpdateQueueItem(ctx, it); err != nil {
				return err
			}
		}
		if err := e.store.UpdateBatch(ctx, batch); err != nil {
			return err
		}
	}

	actor := auth.ActorUsername(ctx)
	for _, tr := range transitions {
		_ = e.store.AppendEvent(ctx, domain.AuditEvent{
			RepoFullName:  tr.item.RepoFullName,
			PRNumber:      tr.item.PRNumber,
			Kind:          string(tr.kind),
			FromState:     string(tr.prevState),
			ToState:       string(tr.nextState),
			HeadSHA:       tr.item.HeadSHA,
			Actor:         actor,
			Message:       tr.msg,
			MessageKey:    tr.msgKey,
			MessageParams: domain.CloneMessageParams(tr.msgParams),
			CreatedAt:     now,
		})
		e.publishTransitionCommitStatus(ctx, tr.item, tr.nextState, tr.msg)
	}
	return nil
}
