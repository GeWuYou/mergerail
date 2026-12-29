package handler

import (
	"context"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
)

// EvaluatePolicyRules validates and dry-run evaluates ordered conditional [[rules]]
// against PR branch, changed paths, labels, and resolved CODEOWNERS.
func (s *Server) EvaluatePolicyRules(ctx context.Context, request generated.EvaluatePolicyRulesRequestObject) (generated.EvaluatePolicyRulesResponseObject, error) {
	ctx = requestContext(ctx)
	if request.Body == nil {
		return generated.EvaluatePolicyRules400JSONResponse(buildErrorResponse(ctx, "invalid_request", "request body is required")), nil
	}
	repoFullName, errResp, err := s.authorizeRulesEval(ctx, request.Body.Repo)
	if err != nil || errResp != nil {
		return errResp, err
	}
	if s.engine == nil {
		return nil, domain.ErrServiceUnavailable
	}

	var overrideRules []domain.PolicyRule
	if request.Body.Rules != nil {
		overrideRules = fromPolicyRulesDTO(request.Body.Rules)
		if overrideRules == nil {
			overrideRules = []domain.PolicyRule{}
		}
	}

	eval, resolvedOwners, err := s.engine.EvaluateRulesDryRun(
		ctx,
		repoFullName,
		strings.TrimSpace(request.Body.BaseBranch),
		copyStringSlicePtr(request.Body.ChangedFiles),
		copyStringSlicePtr(request.Body.Labels),
		copyStringSlicePtr(request.Body.Codeowners),
		derefString(request.Body.CodeownersContent),
		overrideRules,
	)
	if err != nil {
		if isErr(err, domain.ErrInvalidPolicy) {
			httpresponse.RecordRejection(ctx, "invalid_policy", err)
			return generated.EvaluatePolicyRules400JSONResponse(buildErrorResponse(ctx, "invalid_policy", err.Error())), nil
		}
		return nil, err
	}

	return generated.EvaluatePolicyRules200JSONResponse{
		MatchedRules:       nonNilStringSlice(eval.MatchedRules),
		Explanations:       toPolicyRuleExplanationsDTO(eval.Explanations),
		PriorityWeight:     eval.PriorityWeight,
		Lane:               strPtrOrNil(eval.Lane),
		ExtraApprovals:     eval.ExtraApprovals,
		RequiredChecks:     nonNilStringSlice(eval.RequiredChecks),
		AutoHold:           eval.AutoHold,
		AutoHoldReason:     strPtrOrNil(eval.AutoHoldReason),
		FreezeOverride:     eval.FreezeOverride,
		ResolvedCodeowners: nonNilStringSlice(resolvedOwners),
	}, nil
}

func (s *Server) authorizeRulesEval(ctx context.Context, repoPtr *string) (string, generated.EvaluatePolicyRulesResponseObject, error) {
	if repoPtr == nil || strings.TrimSpace(*repoPtr) == "" {
		if _, err := s.authorize(ctx, auth.CapPoliciesRead); err != nil {
			if isErr(err, domain.ErrForbidden) {
				return "", generated.EvaluatePolicyRules403JSONResponse(buildErrorResponse(ctx, "forbidden", err.Error())), nil
			}
			return "", nil, err
		}
		return "", nil, nil
	}
	owner, repoName, ok := splitValidRepo(*repoPtr)
	if !ok {
		return "", generated.EvaluatePolicyRules400JSONResponse(buildErrorResponse(ctx, "invalid_request", "repo must be formatted as owner/repo")), nil
	}
	repoFullName := owner + "/" + repoName
	if _, err := s.authorizeRepo(ctx, auth.CapPoliciesRead, repoFullName); err != nil {
		if isErr(err, domain.ErrForbidden) {
			return "", generated.EvaluatePolicyRules403JSONResponse(buildErrorResponse(ctx, "forbidden", err.Error())), nil
		}
		return "", nil, err
	}
	return repoFullName, nil, nil
}

func copyStringSlicePtr(src *[]string) []string {
	if src == nil {
		return nil
	}
	return append([]string(nil), (*src)...)
}

func derefString(src *string) string {
	if src == nil {
		return ""
	}
	return *src
}

func toPolicyRuleExplanationsDTO(src []domain.RuleMatchExplanation) []generated.PolicyRuleExplanation {
	exps := make([]generated.PolicyRuleExplanation, 0, len(src))
	for _, ex := range src {
		var applied *[]string
		if len(ex.AppliedActions) > 0 {
			cp := append([]string(nil), ex.AppliedActions...)
			applied = &cp
		}
		exps = append(exps, generated.PolicyRuleExplanation{
			Index:          ex.Index,
			RuleName:       ex.RuleName,
			Enabled:        ex.Enabled,
			Matched:        ex.Matched,
			Reasons:        nonNilStringSlice(ex.Reasons),
			AppliedActions: applied,
		})
	}
	return exps
}

func toPolicyRulesDTO(src []domain.PolicyRule) *[]generated.PolicyRule {
	if len(src) == 0 {
		return nil
	}
	out := make([]generated.PolicyRule, 0, len(src))
	for _, r := range src {
		match := generated.PolicyRuleMatch{}
		if len(r.Match.BaseBranches) > 0 {
			cp := append([]string(nil), r.Match.BaseBranches...)
			match.BaseBranches = &cp
		}
		if len(r.Match.Paths) > 0 {
			cp := append([]string(nil), r.Match.Paths...)
			match.Paths = &cp
		}
		if len(r.Match.Labels) > 0 {
			cp := append([]string(nil), r.Match.Labels...)
			match.Labels = &cp
		}
		if len(r.Match.Codeowners) > 0 {
			cp := append([]string(nil), r.Match.Codeowners...)
			match.Codeowners = &cp
		}
		actions := generated.PolicyRuleActions{
			PriorityWeight: r.Actions.PriorityWeight,
			Lane:           strPtrOrNil(r.Actions.Lane),
			ExtraApprovals: r.Actions.ExtraApprovals,
			AutoHold:       r.Actions.AutoHold,
			AutoHoldReason: strPtrOrNil(r.Actions.AutoHoldReason),
			FreezeOverride: r.Actions.FreezeOverride,
		}
		if len(r.Actions.RequiredChecks) > 0 {
			cp := append([]string(nil), r.Actions.RequiredChecks...)
			actions.RequiredChecks = &cp
		}
		out = append(out, generated.PolicyRule{
			Name:    r.Name,
			Enabled: r.Enabled,
			Match:   match,
			Actions: actions,
		})
	}
	return &out
}

func fromPolicyRulesDTO(src *[]generated.PolicyRule) []domain.PolicyRule {
	if src == nil || len(*src) == 0 {
		return nil
	}
	out := make([]domain.PolicyRule, 0, len(*src))
	for _, r := range *src {
		rule := domain.PolicyRule{
			Name:    r.Name,
			Enabled: r.Enabled,
			Actions: domain.PolicyRuleActions{
				PriorityWeight: r.Actions.PriorityWeight,
				ExtraApprovals: r.Actions.ExtraApprovals,
				AutoHold:       r.Actions.AutoHold,
				FreezeOverride: r.Actions.FreezeOverride,
			},
		}
		if r.Match.BaseBranches != nil {
			rule.Match.BaseBranches = append([]string(nil), (*r.Match.BaseBranches)...)
		}
		if r.Match.Paths != nil {
			rule.Match.Paths = append([]string(nil), (*r.Match.Paths)...)
		}
		if r.Match.Labels != nil {
			rule.Match.Labels = append([]string(nil), (*r.Match.Labels)...)
		}
		if r.Match.Codeowners != nil {
			rule.Match.Codeowners = append([]string(nil), (*r.Match.Codeowners)...)
		}
		if r.Actions.Lane != nil {
			rule.Actions.Lane = *r.Actions.Lane
		}
		if r.Actions.RequiredChecks != nil {
			rule.Actions.RequiredChecks = append([]string(nil), (*r.Actions.RequiredChecks)...)
		}
		if r.Actions.AutoHoldReason != nil {
			rule.Actions.AutoHoldReason = *r.Actions.AutoHoldReason
		}
		out = append(out, rule)
	}
	return out
}
