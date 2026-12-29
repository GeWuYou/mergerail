package scheduler

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

const maxCommitStatusCacheEntries = 2048

// WithPublicURL configures the public browser-reachable MergeRail base URL used
// for commit status target_url deep links (e.g. <publicBaseURL>/queues?inspect_repo=...&pr=...).
func (e *Engine) WithPublicURL(publicURL string) *Engine {
	e.publicURL = strings.TrimRight(strings.TrimSpace(publicURL), "/")
	return e
}

func (e *Engine) commitStatusTargetURL(repoFullName string, prNumber int) string {
	base := strings.TrimRight(strings.TrimSpace(e.publicURL), "/")
	if base == "" {
		return ""
	}
	if prNumber > 0 {
		return fmt.Sprintf("%s/queues?inspect_repo=%s&pr=%d", base, url.QueryEscape(repoFullName), prNumber)
	}
	return fmt.Sprintf("%s/queues?repo=%s", base, url.QueryEscape(repoFullName))
}

func (e *Engine) publishPRCommitStatus(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	prNumber int,
	sha, state, description string,
	force bool,
) {
	if !eff.PRCommitStatusEnabled || eff.DryRun {
		return
	}
	trimmedSHA := strings.TrimSpace(sha)
	if trimmedSHA == "" {
		return
	}
	reporter, ok := e.forge.(forge.StatusReporter)
	if !ok {
		return
	}
	fullName := owner + "/" + repo
	ctxName := eff.EffectivePRCommitStatusContext()
	desc := strings.TrimSpace(description)
	if len(desc) > 140 {
		desc = desc[:137] + "..."
	}
	targetURL := e.commitStatusTargetURL(fullName, prNumber)
	cacheKey := strings.ToLower(fullName) + "\x00" + strings.ToLower(trimmedSHA) + "\x00" + strings.ToLower(ctxName)
	cacheVal := state + "\x00" + desc + "\x00" + targetURL

	if !force {
		e.commitStatusMu.Lock()
		prev, seen := e.lastCommitStatus[cacheKey]
		e.commitStatusMu.Unlock()
		if seen && prev == cacheVal {
			return
		}
	}

	if err := reporter.ReportCommitStatus(ctx, owner, repo, trimmedSHA, state, ctxName, desc, targetURL); err != nil {
		e.logger.Warn("publish forge commit status failed",
			"repo", fullName, "pr", prNumber, "sha", shortSHA(trimmedSHA), "state", state, "context", ctxName, "error", err)
		return
	}
	e.commitStatusMu.Lock()
	if e.lastCommitStatus == nil || len(e.lastCommitStatus) >= maxCommitStatusCacheEntries {
		e.lastCommitStatus = make(map[string]string)
	}
	e.lastCommitStatus[cacheKey] = cacheVal
	e.commitStatusMu.Unlock()
}

func (e *Engine) publishTransitionCommitStatus(
	ctx context.Context,
	item domain.QueueItem,
	next domain.QueueState,
	msg string,
) {
	owner, repo, ok := splitRepoFullName(item.RepoFullName)
	if !ok {
		return
	}
	eff := e.policy.EffectiveLocal(owner, repo, item.BaseBranch)
	if !eff.PRCommitStatusEnabled || eff.DryRun {
		return
	}
	switch next {
	case domain.StateQueued:
		e.publishPRCommitStatus(ctx, owner, repo, eff, item.PRNumber, item.HeadSHA, "pending", "Queued in MergeRail", false)
	case domain.StateWaitingDep:
		e.publishPRCommitStatus(ctx, owner, repo, eff, item.PRNumber, item.HeadSHA, "pending", "Waiting for Depends-On PRs in MergeRail", false)
	case domain.StateCheckingHead:
		e.publishPRCommitStatus(ctx, owner, repo, eff, item.PRNumber, item.HeadSHA, "pending", "Checking PR head in MergeRail", false)
	case domain.StateUpdating, domain.StateAutoResolve:
		e.publishPRCommitStatus(ctx, owner, repo, eff, item.PRNumber, item.HeadSHA, "pending", "Updating PR branch in MergeRail", false)
	case domain.StateWaitingCI:
		e.publishPRCommitStatus(ctx, owner, repo, eff, item.PRNumber, item.HeadSHA, "pending", "Testing PR in MergeRail queue", false)
	case domain.StateEjected:
		desc := strings.TrimSpace(msg)
		if desc == "" {
			desc = "Ejected from MergeRail queue"
		}
		e.publishPRCommitStatus(ctx, owner, repo, eff, item.PRNumber, item.HeadSHA, "failure", desc, true)
	}
}

func (e *Engine) publishBatchReadyCommitStatuses(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	batch domain.QueueBatch,
	itemByPR map[int]domain.QueueItem,
) {
	if !eff.PRCommitStatusEnabled || eff.DryRun {
		return
	}
	for _, prNum := range batch.MemberPRs {
		if it, ok := itemByPR[prNum]; ok && it.HeadSHA != "" {
			e.publishPRCommitStatus(ctx, owner, repo, eff, prNum, it.HeadSHA, "success", "MergeRail batch verified; merging", true)
		}
	}
	if batch.BatchPRNumber > 0 && batch.BatchHeadSHA != "" {
		e.publishPRCommitStatus(ctx, owner, repo, eff, batch.BatchPRNumber, batch.BatchHeadSHA, "success", "MergeRail batch verified; merging", true)
	}
}
