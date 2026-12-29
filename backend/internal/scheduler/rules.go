package scheduler

import (
	"context"
	"fmt"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

// evaluatePRPolicyRules evaluates ordered [[rules]] for pr using changed files and repository CODEOWNERS.
// Returns an empty result with zero outbound Forge calls when eff.Rules is empty.
// Fails closed (returns an error) when configured rules require changed files or CODEOWNERS and fetching them fails.
func (e *Engine) evaluatePRPolicyRules(
	ctx context.Context,
	owner, repo, defaultBranch string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
) (domain.RuleEvaluationResult, error) {
	if len(eff.Rules) == 0 {
		return domain.RuleEvaluationResult{}, nil
	}
	needsFiles := false
	needsCodeowners := false
	for _, r := range eff.Rules {
		if !r.IsEnabled() {
			continue
		}
		if len(r.Match.Paths) > 0 {
			needsFiles = true
		}
		if len(r.Match.Codeowners) > 0 {
			needsFiles = true
			needsCodeowners = true
		}
	}
	var changedFiles []string
	if needsFiles {
		inspector, ok := e.forge.(forge.PullFilesInspector)
		if !ok {
			return domain.RuleEvaluationResult{}, fmt.Errorf("forge adapter does not support listing pull files required by policy rules")
		}
		files, err := inspector.ListPullFiles(ctx, owner, repo, pr.Number)
		if err != nil {
			e.logger.Warn("list pull files for policy rule evaluation failed; failing closed",
				"repo", owner+"/"+repo, "pr", pr.Number, "error", err)
			return domain.RuleEvaluationResult{}, fmt.Errorf("list pull files for PR #%d: %w", pr.Number, err)
		}
		changedFiles = files
	}
	var owners []string
	if needsCodeowners {
		ref := defaultBranch
		if strings.TrimSpace(ref) == "" {
			ref = pr.BaseBranch
		}
		entries, _, err := e.policy.CodeownersStrict(ctx, owner, repo, ref)
		if err != nil {
			e.logger.Warn("fetch CODEOWNERS for policy rule evaluation failed; failing closed",
				"repo", owner+"/"+repo, "pr", pr.Number, "ref", ref, "error", err)
			return domain.RuleEvaluationResult{}, fmt.Errorf("load CODEOWNERS at %s: %w", ref, err)
		}
		if len(changedFiles) > 0 {
			owners = domain.ResolveCodeowners(entries, changedFiles)
		}
	}
	return domain.EvaluatePolicyRules(eff.Rules, domain.RuleEvalInput{
		BaseBranch:   pr.BaseBranch,
		ChangedFiles: changedFiles,
		Labels:       pr.LabelNames(),
		Codeowners:   owners,
	}), nil
}

// applyBatchMemberRuleChecks evaluates policy rules for every member PR of batch and returns
// a shallow copy of eff with all member required_checks unioned into ExplicitRequiredChecks.
// Fails closed if any member PR or its required rule evidence cannot be loaded.
func (e *Engine) applyBatchMemberRuleChecks(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	batch domain.QueueBatch,
) (domain.EffectivePolicy, error) {
	if len(eff.Rules) == 0 || len(batch.MemberPRs) == 0 {
		return eff, nil
	}
	var unioned []string
	for _, prNum := range batch.MemberPRs {
		pr, err := e.forge.GetPull(ctx, owner, repo, prNum)
		if err != nil {
			return eff, fmt.Errorf("load member PR #%d for batch rule checks: %w", prNum, err)
		}
		ruleEval, err := e.evaluatePRPolicyRules(ctx, owner, repo, batch.BaseBranch, eff, pr)
		if err != nil {
			return eff, err
		}
		unioned = mergeUniqueCI(unioned, ruleEval.RequiredChecks)
	}
	return applyRuleChecksToPolicy(eff, unioned), nil
}

// applyRuleRequiredChecks returns a shallow copy of eff with rule-required checks merged into ExplicitRequiredChecks
// or passed through for check evaluation.
func applyRuleChecksToPolicy(eff domain.EffectivePolicy, ruleChecks []string) domain.EffectivePolicy {
	if len(ruleChecks) == 0 {
		return eff
	}
	seen := make(map[string]struct{}, len(eff.ExplicitRequiredChecks)+len(ruleChecks))
	merged := make([]string, 0, len(eff.ExplicitRequiredChecks)+len(ruleChecks))
	for _, c := range eff.ExplicitRequiredChecks {
		trimmed := strings.TrimSpace(c)
		if trimmed == "" {
			continue
		}
		seen[strings.ToLower(trimmed)] = struct{}{}
		merged = append(merged, trimmed)
	}
	for _, c := range ruleChecks {
		trimmed := strings.TrimSpace(c)
		if trimmed == "" {
			continue
		}
		key := strings.ToLower(trimmed)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		merged = append(merged, trimmed)
	}
	eff.ExplicitRequiredChecks = merged
	return eff
}

// EvaluateRulesDryRun evaluates supplied rules (or the repository's effective rules when rules is nil)
// against synthetic or fetched CODEOWNERS and returns a full dry-run explanation.
func (e *Engine) EvaluateRulesDryRun(
	ctx context.Context,
	repoFullName string,
	baseBranch string,
	changedFiles []string,
	labels []string,
	explicitCodeowners []string,
	codeownersContent string,
	overrideRules []domain.PolicyRule,
) (domain.RuleEvaluationResult, []string, error) {
	rules := overrideRules
	if rules != nil {
		if err := domain.ValidatePolicyRules(rules); err != nil {
			return domain.RuleEvaluationResult{}, nil, err
		}
	}
	resolvedOwners := append([]string(nil), explicitCodeowners...)
	if strings.TrimSpace(codeownersContent) != "" && len(changedFiles) > 0 {
		entries := domain.ParseCodeowners(codeownersContent)
		resolvedOwners = mergeUniqueCI(resolvedOwners, domain.ResolveCodeowners(entries, changedFiles))
	}
	rules, resolvedOwners = e.resolveDryRunRepoContext(ctx, repoFullName, baseBranch, changedFiles, codeownersContent, rules, resolvedOwners)

	eval := domain.EvaluatePolicyRules(rules, domain.RuleEvalInput{
		BaseBranch:   baseBranch,
		ChangedFiles: changedFiles,
		Labels:       labels,
		Codeowners:   resolvedOwners,
	})
	return eval, resolvedOwners, nil
}

func (e *Engine) resolveDryRunRepoContext(
	ctx context.Context,
	repoFullName, baseBranch string,
	changedFiles []string,
	codeownersContent string,
	rules []domain.PolicyRule,
	resolvedOwners []string,
) ([]domain.PolicyRule, []string) {
	if repoFullName == "" {
		if rules == nil {
			rules = e.policy.Global().Rules
		}
		return rules, resolvedOwners
	}
	owner, repo, ok := splitRepoFullName(repoFullName)
	if !ok {
		return rules, resolvedOwners
	}
	ref := strings.TrimSpace(baseBranch)
	if ref == "" {
		ref = "main"
	}
	if rules == nil {
		rules = e.policy.Effective(ctx, owner, repo, ref).Rules
	}
	if len(changedFiles) > 0 && strings.TrimSpace(codeownersContent) == "" {
		entries, _ := e.policy.Codeowners(ctx, owner, repo, ref)
		resolvedOwners = mergeUniqueCI(resolvedOwners, domain.ResolveCodeowners(entries, changedFiles))
	}
	return rules, resolvedOwners
}

func mergeUniqueCI(base, extra []string) []string {
	seen := make(map[string]struct{}, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, list := range [][]string{base, extra} {
		for _, item := range list {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				continue
			}
			k := strings.ToLower(trimmed)
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			out = append(out, trimmed)
		}
	}
	return out
}

func excludeDeferredPRs(items []domain.QueueItem, deferred map[int]bool) []domain.QueueItem {
	if len(deferred) == 0 {
		return items
	}
	out := make([]domain.QueueItem, 0, len(items))
	for _, it := range items {
		if deferred[it.PRNumber] {
			continue
		}
		out = append(out, it)
	}
	return out
}
