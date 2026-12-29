package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/GeWuYou/mergerail/internal/forge"
)

type apiBranchRule struct {
	Type       string          `json:"type"`
	RulesetID  int64           `json:"ruleset_id"`
	Parameters json.RawMessage `json:"parameters"`
}

type apiRequiredStatusChecksRuleParams struct {
	StrictRequiredStatusChecksPolicy bool `json:"strict_required_status_checks_policy"`
	RequiredStatusChecks             []struct {
		Context string `json:"context"`
	} `json:"required_status_checks"`
}

type apiPullRequestRuleParams struct {
	RequiredApprovingReviewCount int `json:"required_approving_review_count"`
}

// getBranchRuleset fetches active GitHub Repository Rulesets targeting branch via
// GET /repos/{owner}/{repo}/rules/branches/{branch} (with ETag caching).
func (c *Client) getBranchRuleset(ctx context.Context, owner, repo, branch string) (forge.BranchProtection, bool, error) {
	p := fmt.Sprintf("/repos/%s/%s/rules/branches/%s",
		url.PathEscape(owner), url.PathEscape(repo), escapeBranchPath(branch))
	rawBody, status, err := c.doGETWithETag(ctx, p)
	if status == http.StatusNotFound || status == http.StatusForbidden {
		return forge.BranchProtection{}, false, nil
	}
	if err != nil {
		return forge.BranchProtection{}, false, err
	}
	var rules []apiBranchRule
	if err := json.Unmarshal(rawBody, &rules); err != nil {
		return forge.BranchProtection{}, false, fmt.Errorf("decode github branch rules %s: %w", p, err)
	}
	if len(rules) == 0 {
		return forge.BranchProtection{}, false, nil
	}
	bp := forge.BranchProtection{
		RuleName:   branch,
		BranchName: branch,
	}
	seenCtx := make(map[string]struct{})
	hasRelevantRule := false
	for _, r := range rules {
		if applyBranchRule(&bp, r, seenCtx) {
			hasRelevantRule = true
		}
	}
	if !hasRelevantRule {
		return forge.BranchProtection{}, false, nil
	}
	return bp, true, nil
}

func applyBranchRule(bp *forge.BranchProtection, r apiBranchRule, seenCtx map[string]struct{}) bool {
	switch strings.ToLower(strings.TrimSpace(r.Type)) {
	case "required_status_checks":
		var params apiRequiredStatusChecksRuleParams
		if json.Unmarshal(r.Parameters, &params) != nil {
			return false
		}
		bp.EnableStatusCheck = true
		if params.StrictRequiredStatusChecksPolicy {
			bp.BlockOnOutdatedBranch = true
		}
		for _, ch := range params.RequiredStatusChecks {
			name := strings.TrimSpace(ch.Context)
			if name == "" {
				continue
			}
			if _, dup := seenCtx[name]; !dup {
				seenCtx[name] = struct{}{}
				bp.StatusCheckContexts = append(bp.StatusCheckContexts, name)
			}
		}
		return true
	case "pull_request":
		var params apiPullRequestRuleParams
		if json.Unmarshal(r.Parameters, &params) != nil {
			return false
		}
		if params.RequiredApprovingReviewCount > bp.RequiredApprovals {
			bp.RequiredApprovals = params.RequiredApprovingReviewCount
		}
		return true
	default:
		return false
	}
}

func mergeBranchProtections(legacy, ruleset forge.BranchProtection) forge.BranchProtection {
	merged := legacy
	if merged.BranchName == "" {
		merged.BranchName = ruleset.BranchName
	}
	if merged.RuleName == "" {
		merged.RuleName = ruleset.RuleName
	}
	if ruleset.EnableStatusCheck {
		merged.EnableStatusCheck = true
	}
	if ruleset.BlockOnOutdatedBranch {
		merged.BlockOnOutdatedBranch = true
	}
	if ruleset.BlockAdminMergeOverride {
		merged.BlockAdminMergeOverride = true
	}
	if ruleset.RequiredApprovals > merged.RequiredApprovals {
		merged.RequiredApprovals = ruleset.RequiredApprovals
	}
	seen := make(map[string]struct{}, len(merged.StatusCheckContexts)+len(ruleset.StatusCheckContexts))
	out := make([]string, 0, len(merged.StatusCheckContexts)+len(ruleset.StatusCheckContexts))
	for _, ctxName := range append(merged.StatusCheckContexts, ruleset.StatusCheckContexts...) {
		s := strings.TrimSpace(ctxName)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; !dup {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	merged.StatusCheckContexts = out
	return merged
}
