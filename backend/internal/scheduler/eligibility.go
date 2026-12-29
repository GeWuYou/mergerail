package scheduler

import (
	"context"
	"fmt"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/store"
)

func (e *Engine) isPREligible(
	ctx context.Context,
	owner, repo, defaultBranch string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
) (bool, string) {
	eligible, reason, _, _ := e.evaluatePREligibilityWithRules(ctx, owner, repo, defaultBranch, eff, pr)
	return eligible, reason
}

func (e *Engine) evaluatePREligibilityWithRules(
	ctx context.Context,
	owner, repo, defaultBranch string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
) (bool, string, domain.RuleEvaluationResult, bool) {
	if isInternalBatchPR(pr) {
		return false, "internal merge-queue batch PR", domain.RuleEvaluationResult{}, false
	}
	if pr.Draft {
		return false, "PR is draft", domain.RuleEvaluationResult{}, false
	}
	if holdLbl, hasHold := eff.HasHoldLabel(pr.LabelNames()); hasHold {
		return false, fmt.Sprintf("PR has hold label %q", holdLbl), domain.RuleEvaluationResult{}, false
	}
	switch eff.EffectiveEnrollmentMode() {
	case "auto_ready":
		if ok, reason := e.isAutoReadyPREligible(ctx, owner, repo, defaultBranch, eff, pr); !ok {
			return false, reason, domain.RuleEvaluationResult{}, false
		}
	case "auto_merge":
		if ok, reason := e.isAutoMergePREligible(ctx, owner, repo, eff, pr); !ok {
			return false, reason, domain.RuleEvaluationResult{}, false
		}
	default:
		if !pr.HasLabel(eff.Labels.Queue) {
			return false, "queue label missing", domain.RuleEvaluationResult{}, false
		}
	}
	ruleEval, err := e.evaluatePRPolicyRules(ctx, owner, repo, defaultBranch, eff, pr)
	if err != nil {
		return false, fmt.Sprintf("Held for retry: policy rule evaluation failed (%v)", err), domain.RuleEvaluationResult{}, true
	}
	if ruleEval.AutoHold {
		return false, ruleEval.AutoHoldReason, ruleEval, false
	}
	requireCodeowners := eff.RequireCodeownersApproval
	if ruleEval.RequireCodeownersApproval != nil {
		requireCodeowners = *ruleEval.RequireCodeownersApproval
	}
	dismissStale := eff.DismissStaleApprovalsOnHeadChange
	if ruleEval.DismissStaleApprovalsOnHeadChange != nil {
		dismissStale = *ruleEval.DismissStaleApprovalsOnHeadChange
	}
	teamMembers := domain.MergeStringSliceMaps(eff.CodeownersTeamMembers, ruleEval.CodeownersTeamMembers)
	ok, reason := e.checkPRApprovalGate(ctx, owner, repo, defaultBranch, eff, pr, approvalGateOptions{
		ExtraApprovals:    ruleEval.ExtraApprovals,
		RequireCodeowners: requireCodeowners,
		DismissStale:      dismissStale,
		TeamMembers:       teamMembers,
	})
	return ok, reason, ruleEval, false
}

func (e *Engine) isAutoReadyPREligible(
	ctx context.Context,
	owner, repo, defaultBranch string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
) (bool, string) {
	if isWIPTitle(pr.Title) {
		return false, "PR title indicates WIP/Draft"
	}
	fullName := owner + "/" + repo
	if defaultBranch != "" && !strings.EqualFold(pr.BaseBranch, defaultBranch) && !pr.HasLabel(eff.Labels.Queue) {
		if !e.isEnrolledStackParentBranch(ctx, fullName, pr.Number, pr.BaseBranch) {
			return false, fmt.Sprintf("PR targets non-default branch %q", pr.BaseBranch)
		}
	}
	if eff.Labels.Failed != "" && pr.HasLabel(eff.Labels.Failed) {
		lastSHA, ok := e.lastEjectedHeadSHA(ctx, fullName, pr.Number)
		if ok && lastSHA != "" && !strings.EqualFold(lastSHA, pr.HeadSHA) {
			if !eff.DryRun {
				e.removeLabelByName(ctx, owner, repo, pr.Number, eff.Labels.Failed)
			}
			return true, ""
		}
		return false, fmt.Sprintf("PR has %q label on current commit", eff.Labels.Failed)
	}
	if eff.DryRun {
		if lastSHA, ok := e.lastEjectedHeadSHA(ctx, fullName, pr.Number); ok && strings.EqualFold(lastSHA, pr.HeadSHA) {
			return false, "PR was already ejected on current commit"
		}
	}
	return true, ""
}

func (e *Engine) isAutoMergePREligible(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
) (bool, string) {
	if !pr.AutoMergeEnabled && !pr.HasLabel(eff.Labels.Queue) {
		return false, "auto-merge not enabled and queue label missing"
	}
	fullName := owner + "/" + repo
	if eff.Labels.Failed != "" && pr.HasLabel(eff.Labels.Failed) {
		lastSHA, ok := e.lastEjectedHeadSHA(ctx, fullName, pr.Number)
		if ok && lastSHA != "" && !strings.EqualFold(lastSHA, pr.HeadSHA) {
			if !eff.DryRun {
				e.removeLabelByName(ctx, owner, repo, pr.Number, eff.Labels.Failed)
			}
			return true, ""
		}
		return false, fmt.Sprintf("PR has %q label on current commit", eff.Labels.Failed)
	}
	if eff.DryRun {
		if lastSHA, ok := e.lastEjectedHeadSHA(ctx, fullName, pr.Number); ok && strings.EqualFold(lastSHA, pr.HeadSHA) {
			return false, "PR was already ejected on current commit"
		}
	}
	return true, ""
}

func (e *Engine) lastEjectedHeadSHA(ctx context.Context, fullName string, prNumber int) (string, bool) {
	events, _, err := e.store.ListEvents(ctx, store.EventFilter{
		RepoFullName: fullName,
		PRNumber:     prNumber,
		Kind:         string(domain.QueueEventEjected),
		Limit:        1,
	})
	if err != nil || len(events) == 0 {
		return "", false
	}
	return events[0].HeadSHA, true
}

func orderPRsDefaultBaseFirst(openPRs []forge.PullRequest, defaultBranch string) []forge.PullRequest {
	if defaultBranch == "" || len(openPRs) <= 1 {
		return openPRs
	}
	ordered := make([]forge.PullRequest, 0, len(openPRs))
	var secondary []forge.PullRequest
	for _, pr := range openPRs {
		if strings.EqualFold(pr.BaseBranch, defaultBranch) {
			ordered = append(ordered, pr)
		} else {
			secondary = append(secondary, pr)
		}
	}
	return append(ordered, secondary...)
}

func (e *Engine) isEnrolledStackParentBranch(ctx context.Context, fullName string, selfPR int, targetBase string) bool {
	base := strings.TrimSpace(targetBase)
	if base == "" {
		return false
	}
	openItems, err := e.store.ListOpenQueueItemsByRepo(ctx, fullName)
	if err != nil {
		return false
	}
	for _, it := range openItems {
		if it.PRNumber != selfPR && strings.TrimSpace(it.HeadBranch) == base {
			return true
		}
	}
	return false
}

func (e *Engine) allDepsMerged(ctx context.Context, owner, repo string, deps []int, openPRs map[int]forge.PullRequest) bool {
	for _, depNum := range deps {
		if _, isOpen := openPRs[depNum]; isOpen {
			return false
		}
		pr, err := e.forge.GetPull(ctx, owner, repo, depNum)
		if err != nil || !pr.Merged {
			return false
		}
	}
	return true
}
