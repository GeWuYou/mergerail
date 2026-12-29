package scheduler

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

const (
	maxFreezeWakeDelay = 15 * time.Minute
	freezeWakeBuffer   = 500 * time.Millisecond
)

type freezeWakeTracker struct {
	mu     sync.Mutex
	wakeAt map[string]time.Time
}

func newFreezeWakeTracker() *freezeWakeTracker {
	return &freezeWakeTracker{wakeAt: make(map[string]time.Time)}
}

func (e *Engine) ensureFreezeWakeTracker() *freezeWakeTracker {
	if e.freezeWake == nil {
		e.freezeWake = newFreezeWakeTracker()
	}
	return e.freezeWake
}

func isUrgentFreezeBypass(fw *domain.FreezeWindow, item domain.QueueItem) bool {
	return fw != nil && fw.AllowUrgentBypass && item.PriorityWeight <= domain.PriorityUrgent
}

// isFreezeBypassAllowed reports whether item may be promoted during freeze window fw.
// Rule-level FreezeOverride takes precedence (true permits bypass even if AllowUrgentBypass
// is false; false blocks bypass even for urgent PRs); when unset, urgent bypass applies.
func isFreezeBypassAllowed(fw *domain.FreezeWindow, item domain.QueueItem) bool {
	if fw == nil {
		return true
	}
	if item.RuleFreezeOverride != nil {
		return *item.RuleFreezeOverride
	}
	return isUrgentFreezeBypass(fw, item)
}

func freezeBlockReason(fw *domain.FreezeWindow) string {
	if fw == nil {
		return "merge freeze active"
	}
	name := strings.TrimSpace(fw.Name)
	reason := strings.TrimSpace(fw.Reason)
	if reason != "" {
		return fmt.Sprintf("merge freeze %q active: %s", name, reason)
	}
	return fmt.Sprintf("merge freeze %q active", name)
}

// filterFreezeItems retains all non-queued items (preserving active-branch occupancy)
// and retains queued items only when no freeze is active or freeze bypass applies.
func filterFreezeItems(fw *domain.FreezeWindow, items []domain.QueueItem) []domain.QueueItem {
	if fw == nil {
		return items
	}
	out := make([]domain.QueueItem, 0, len(items))
	for _, it := range items {
		if it.State != domain.StateQueued || isFreezeBypassAllowed(fw, it) {
			out = append(out, it)
		}
	}
	return out
}

func hasFreezeBlockedQueuedItems(fw *domain.FreezeWindow, items []domain.QueueItem) bool {
	if fw == nil {
		return false
	}
	for _, it := range items {
		if it.State == domain.StateQueued && !isFreezeBypassAllowed(fw, it) {
			return true
		}
	}
	return false
}

func computeFreezeWakeDelay(eff domain.EffectivePolicy, now time.Time) (time.Duration, bool) {
	endAt, ok := eff.FreezeEndsAt(now)
	if !ok {
		return 0, false
	}
	delay := endAt.Sub(now)
	if delay <= 0 {
		delay = time.Second
	} else if delay < maxFreezeWakeDelay {
		delay += freezeWakeBuffer
	}
	if delay > maxFreezeWakeDelay {
		delay = maxFreezeWakeDelay
	}
	return delay, true
}

func (e *Engine) scheduleFreezeWake(owner, repo string, eff domain.EffectivePolicy, now time.Time) {
	delay, ok := computeFreezeWakeDelay(eff, now)
	if !ok {
		return
	}
	key := strings.ToLower(owner + "/" + repo)
	target := now.Add(delay)
	tracker := e.ensureFreezeWakeTracker()
	tracker.mu.Lock()
	if existing, exists := tracker.wakeAt[key]; exists && existing.After(now) && !existing.After(target) {
		tracker.mu.Unlock()
		return
	}
	tracker.wakeAt[key] = target
	tracker.mu.Unlock()

	e.scheduleDelayedWake(owner, repo, delay)
}

func (e *Engine) applyFreezeFilter(owner, repo string, eff domain.EffectivePolicy, items []domain.QueueItem) []domain.QueueItem {
	now := e.now()
	fw, frozen := eff.ActiveFreezeWindow(now)
	if !frozen {
		return items
	}
	if hasFreezeBlockedQueuedItems(fw, items) {
		e.scheduleFreezeWake(owner, repo, eff, now)
	}
	return filterFreezeItems(fw, items)
}

func (e *Engine) maybeScheduleFreezeWake(owner, repo string, eff domain.EffectivePolicy, items []domain.QueueItem) {
	now := e.now()
	if fw, frozen := eff.ActiveFreezeWindow(now); frozen && hasFreezeBlockedQueuedItems(fw, items) {
		e.scheduleFreezeWake(owner, repo, eff, now)
	}
}

// annotateRuleFreezeOverrides populates transient RuleFreezeOverride on QUEUED items
// whenever an active merge freeze window and conditional [[rules]] are both present.
// On rule evaluation errors, it fails closed (blocking freeze bypass).
func (e *Engine) annotateRuleFreezeOverrides(
	ctx context.Context,
	owner, repo, defaultBranch string,
	eff domain.EffectivePolicy,
	items []domain.QueueItem,
	prByNum map[int]forge.PullRequest,
) {
	if len(eff.Rules) == 0 || len(items) == 0 {
		return
	}
	if _, frozen := eff.ActiveFreezeWindow(e.now()); !frozen {
		return
	}
	for i := range items {
		if items[i].State != domain.StateQueued {
			continue
		}
		var pr forge.PullRequest
		var ok bool
		if prByNum != nil {
			pr, ok = prByNum[items[i].PRNumber]
		}
		if !ok {
			fetched, err := e.forge.GetPull(ctx, owner, repo, items[i].PRNumber)
			if err != nil {
				denied := false
				items[i].RuleFreezeOverride = &denied
				continue
			}
			pr = fetched
		}
		ruleEval, err := e.evaluatePRPolicyRules(ctx, owner, repo, defaultBranch, eff, pr)
		if err != nil {
			denied := false
			items[i].RuleFreezeOverride = &denied
			continue
		}
		items[i].RuleFreezeOverride = ruleEval.FreezeOverride
	}
}
