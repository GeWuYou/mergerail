package scheduler

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
)

// ManualHold applies the configured paused/hold label and removes any currently tracked queue item.
func (e *Engine) ManualHold(ctx context.Context, owner, repo string, prNumber int) error {
	fullName := owner + "/" + repo
	mu := e.repoMutex(fullName)
	mu.Lock()
	defer mu.Unlock()

	pr, err := e.forge.GetPull(ctx, owner, repo, prNumber)
	if err != nil {
		return err
	}
	if pr.Merged || pr.State != "open" {
		return domain.ErrPRNotOpen
	}

	eff := e.policy.Effective(ctx, owner, repo, pr.BaseBranch)
	existing, err := e.store.GetOpenQueueItem(ctx, fullName, prNumber)
	if err != nil {
		return err
	}
	if existing != nil {
		if err := e.guardPendingMergeIntent(ctx, fullName, *existing); err != nil {
			return err
		}
	}

	holdLabel := resolveHoldLabelName(eff)
	if !eff.DryRun && holdLabel != "" && !pr.HasLabel(holdLabel) {
		labelID := e.ensureLabelID(ctx, owner, repo, holdLabel, "#fbca04", "Hold pull request from automated merge queue")
		if labelID > 0 {
			if err := e.forge.AddIssueLabels(ctx, owner, repo, prNumber, []int64{labelID}); err != nil {
				return fmt.Errorf("add hold label %q: %w", holdLabel, err)
			}
		}
	}

	actor := auth.ActorUsername(ctx)
	fromState := ""
	toState := ""
	if existing != nil {
		fromState = string(existing.State)
		toState = string(domain.StateRemoved)
		e.removeItem(ctx, *existing, fmt.Sprintf("Placed on hold via PR command (label %q)", holdLabel))
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: fullName,
		PRNumber:     prNumber,
		Kind:         string(domain.QueueEventPRCommand),
		FromState:    fromState,
		ToState:      toState,
		HeadSHA:      pr.HeadSHA,
		Actor:        actor,
		Message:      fmt.Sprintf("Held PR #%d with label %q via PR command", prNumber, holdLabel),
		MessageKey:   "event_msg.pr_command_hold",
		MessageParams: map[string]string{
			"pr":    strconv.Itoa(prNumber),
			"label": holdLabel,
		},
	})
	e.NotifyRepo(owner, repo)
	return nil
}

// ManualUnhold removes configured paused/hold labels from an open PR and schedules reconciliation.
func (e *Engine) ManualUnhold(ctx context.Context, owner, repo string, prNumber int) error {
	fullName := owner + "/" + repo
	mu := e.repoMutex(fullName)
	mu.Lock()
	defer mu.Unlock()

	pr, err := e.forge.GetPull(ctx, owner, repo, prNumber)
	if err != nil {
		return err
	}
	if pr.Merged || pr.State != "open" {
		return domain.ErrPRNotOpen
	}

	eff := e.policy.Effective(ctx, owner, repo, pr.BaseBranch)
	if !eff.DryRun {
		if eff.Labels.Paused != "" && pr.HasLabel(eff.Labels.Paused) {
			e.removeLabelByName(ctx, owner, repo, prNumber, eff.Labels.Paused)
		}
		for _, hold := range eff.HoldLabels {
			if strings.TrimSpace(hold) != "" && pr.HasLabel(hold) {
				e.removeLabelByName(ctx, owner, repo, prNumber, hold)
			}
		}
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName:  fullName,
		PRNumber:      prNumber,
		Kind:          string(domain.QueueEventPRCommand),
		HeadSHA:       pr.HeadSHA,
		Actor:         auth.ActorUsername(ctx),
		Message:       fmt.Sprintf("Removed hold labels from PR #%d via PR command", prNumber),
		MessageKey:    "event_msg.pr_command_unhold",
		MessageParams: map[string]string{"pr": strconv.Itoa(prNumber)},
	})
	e.NotifyRepo(owner, repo)
	return nil
}

// ManualDequeue cleanly removes an open PR from the merge queue and removes its
// queue enrollment label without stamping the failed label or posting an ejection error.
// In auto_ready enrollment mode, it also applies the configured hold label so the next
// reconciliation does not immediately re-enqueue the manually dequeued PR.
func (e *Engine) ManualDequeue(ctx context.Context, owner, repo string, prNumber int, reason string) error {
	fullName := owner + "/" + repo
	mu := e.repoMutex(fullName)
	mu.Lock()
	defer mu.Unlock()

	item, err := e.store.GetOpenQueueItem(ctx, fullName, prNumber)
	if err != nil {
		return err
	}
	if item == nil {
		return domain.ErrNotFound
	}
	if err := e.guardPendingMergeIntent(ctx, fullName, *item); err != nil {
		return err
	}
	if strings.TrimSpace(reason) == "" {
		reason = "Dequeued via PR command"
	}
	eff := e.policy.Effective(ctx, owner, repo, item.BaseBranch)
	if !eff.DryRun {
		if eff.Labels.Queue != "" {
			e.removeLabelByName(ctx, owner, repo, prNumber, eff.Labels.Queue)
		}
		if mode := eff.EffectiveEnrollmentMode(); mode == "auto_ready" || mode == "auto_merge" {
			if err := e.applyDequeueHoldLabel(ctx, owner, repo, prNumber, eff); err != nil {
				return err
			}
		}
	}
	e.removeItem(ctx, *item, reason)
	return nil
}

func (e *Engine) applyDequeueHoldLabel(ctx context.Context, owner, repo string, prNumber int, eff domain.EffectivePolicy) error {
	holdLabel := resolveHoldLabelName(eff)
	if holdLabel == "" {
		return nil
	}
	if pr, err := e.forge.GetPull(ctx, owner, repo, prNumber); err == nil {
		if _, held := eff.HasHoldLabel(pr.LabelNames()); held {
			return nil
		}
	}
	labelID := e.ensureLabelID(ctx, owner, repo, holdLabel, "#fbca04", "Hold pull request from automated merge queue")
	if labelID <= 0 {
		return nil
	}
	if err := e.forge.AddIssueLabels(ctx, owner, repo, prNumber, []int64{labelID}); err != nil {
		return fmt.Errorf("add hold label %q on dequeue: %w", holdLabel, err)
	}
	return nil
}

func (e *Engine) guardPendingMergeIntent(ctx context.Context, fullName string, item domain.QueueItem) error {
	if item.State == domain.StateMerging && item.MergeAttemptMethod != "" {
		return fmt.Errorf("%w: PR #%d has a pending merge intent", domain.ErrVersionConflict, item.PRNumber)
	}
	if item.BatchID != "" {
		batches, err := e.store.ListActiveBatchesByRepo(ctx, fullName)
		if err != nil {
			return err
		}
		for _, batch := range batches {
			if batch.ID == item.BatchID && batch.State == domain.BatchMerging && batch.LastError != "" {
				return fmt.Errorf("%w: candidate for PR #%d has a pending merge intent", domain.ErrVersionConflict, item.PRNumber)
			}
		}
	}
	return nil
}

func resolveHoldLabelName(eff domain.EffectivePolicy) string {
	if lbl := strings.TrimSpace(eff.Labels.Paused); lbl != "" {
		return lbl
	}
	for _, hold := range eff.HoldLabels {
		if trimmed := strings.TrimSpace(hold); trimmed != "" {
			return trimmed
		}
	}
	return "merge-queue:paused"
}
