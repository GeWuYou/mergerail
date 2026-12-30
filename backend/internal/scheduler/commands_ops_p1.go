package scheduler

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

// ParsePRCommandArgs scans all non-fenced, non-quoted lines of body for a `/mergerail <subcommand> [args...]`
// directive so multi-line review comments like "LGTM\n/mergerail merge" are recognized cleanly.
func ParsePRCommandArgs(body string) (string, []string, bool) {
	cleaned := stripMarkdownFencedCodeBlocks(body)
	for _, rawLine := range strings.Split(cleaned, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, ">") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "/mergerail") {
			sub := strings.ToLower(strings.TrimSpace(fields[1]))
			args := make([]string, 0, len(fields)-2)
			for _, a := range fields[2:] {
				if trimmed := strings.TrimSpace(a); trimmed != "" {
					args = append(args, trimmed)
				}
			}
			return sub, args, true
		}
	}
	return "", nil, false
}

// ManualEnqueue attaches the repository's queue label (clearing failed/hold labels) so the PR enters the merge queue.
func (e *Engine) ManualEnqueue(ctx context.Context, owner, repo string, prNumber int) error {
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
		if err := e.applyEnqueueLabels(ctx, owner, repo, prNumber, pr, eff); err != nil {
			return err
		}
	}
	weight, _ := eff.ResolvePriorityForPR(pr.LabelNames(), pr.Author)
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: fullName,
		PRNumber:     prNumber,
		Kind:         string(domain.QueueEventPRCommand),
		HeadSHA:      pr.HeadSHA,
		Actor:        auth.ActorUsername(ctx),
		Message:      fmt.Sprintf("Enqueued PR #%d via PR command", prNumber),
		MessageKey:   "event_msg.enqueued",
		MessageParams: map[string]string{
			"pr":       strconv.Itoa(prNumber),
			"title":    pr.Title,
			"priority": strconv.Itoa(weight),
		},
	})
	e.NotifyRepo(owner, repo)
	return nil
}

func (e *Engine) applyEnqueueLabels(
	ctx context.Context,
	owner, repo string,
	prNumber int,
	pr forge.PullRequest,
	eff domain.EffectivePolicy,
) error {
	if eff.Labels.Failed != "" && pr.HasLabel(eff.Labels.Failed) {
		e.removeLabelByName(ctx, owner, repo, prNumber, eff.Labels.Failed)
	}
	if eff.Labels.Paused != "" && pr.HasLabel(eff.Labels.Paused) {
		e.removeLabelByName(ctx, owner, repo, prNumber, eff.Labels.Paused)
	}
	for _, hold := range eff.HoldLabels {
		if strings.TrimSpace(hold) != "" && pr.HasLabel(hold) {
			e.removeLabelByName(ctx, owner, repo, prNumber, hold)
		}
	}
	if eff.Labels.Queue == "" || pr.HasLabel(eff.Labels.Queue) {
		return nil
	}
	labelID := e.ensureLabelID(ctx, owner, repo, eff.Labels.Queue, "#0e8a16", "Enqueue pull request for automated merge queue")
	if labelID <= 0 {
		return nil
	}
	if err := e.forge.AddIssueLabels(ctx, owner, repo, prNumber, []int64{labelID}); err != nil {
		return fmt.Errorf("add queue label %q: %w", eff.Labels.Queue, err)
	}
	return nil
}

// ManualSetPriority updates a queued pull request's scheduling priority tier (urgent, high, normal, low).
func (e *Engine) ManualSetPriority(ctx context.Context, owner, repo string, prNumber int, tier string) error {
	weight, normTier, err := parsePriorityTier(tier)
	if err != nil {
		return err
	}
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
	item.PriorityWeight = weight
	item.PriorityLabel = "priority/" + normTier
	item.UpdatedAt = e.now()
	if err := e.store.UpdateQueueItem(ctx, *item); err != nil {
		return err
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: fullName,
		PRNumber:     prNumber,
		Kind:         string(domain.QueueEventPRCommand),
		HeadSHA:      item.HeadSHA,
		Actor:        auth.ActorUsername(ctx),
		Message:      fmt.Sprintf("Updated PR #%d priority to %s (weight=%d) via PR command", prNumber, normTier, weight),
	})
	e.NotifyRepo(owner, repo)
	return nil
}

func parsePriorityTier(raw string) (int, string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "urgent":
		return 0, "urgent", nil
	case "high":
		return 10, "high", nil
	case "normal":
		return domain.DefaultPriorityWeight, "normal", nil
	case "low":
		return 80, "low", nil
	default:
		return 0, "", fmt.Errorf("invalid priority tier %q (expected urgent, high, normal, or low)", raw)
	}
}

// ManualRebase triggers a rebase branch update on an open PR against its base branch.
func (e *Engine) ManualRebase(ctx context.Context, owner, repo string, prNumber int) error {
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
	if err := e.forge.UpdatePullBranch(ctx, owner, repo, prNumber, "rebase"); err != nil {
		return err
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: fullName,
		PRNumber:     prNumber,
		Kind:         string(domain.QueueEventPRCommand),
		HeadSHA:      pr.HeadSHA,
		Actor:        auth.ActorUsername(ctx),
		Message:      fmt.Sprintf("Requested rebase of PR #%d onto %s via PR command", prNumber, pr.BaseBranch),
	})
	e.NotifyRepo(owner, repo)
	return nil
}

// ManualRequestBatch clears ForceSerial on a queued PR so it is eligible for immediate speculative batching.
func (e *Engine) ManualRequestBatch(ctx context.Context, owner, repo string, prNumber int) error {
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
	item.ForceSerial = false
	item.UpdatedAt = e.now()
	if err := e.store.UpdateQueueItem(ctx, *item); err != nil {
		return err
	}
	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: fullName,
		PRNumber:     prNumber,
		Kind:         string(domain.QueueEventPRCommand),
		HeadSHA:      item.HeadSHA,
		Actor:        auth.ActorUsername(ctx),
		Message:      fmt.Sprintf("Cleared serial-only flag on PR #%d for batch scheduling via PR command", prNumber),
	})
	e.NotifyRepo(owner, repo)
	return nil
}
