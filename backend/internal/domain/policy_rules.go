package domain

import (
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
)

const (
	maxPolicyRules          = 64
	maxPolicyRuleNameLen    = 128
	maxPolicyRuleConditions = 64
	maxPolicyRuleChecks     = 32
	maxPolicyRuleApprovals  = 20
)

// PolicyRule defines an ordered conditional rule matching PR branch, changed paths, labels,
// and CODEOWNERS owners, then applying scheduling overrides (configured via [[rules]]).
type PolicyRule struct {
	Name    string            `json:"name" yaml:"name" toml:"name"`
	Enabled *bool             `json:"enabled,omitempty" yaml:"enabled,omitempty" toml:"enabled,omitempty"`
	Match   PolicyRuleMatch   `json:"match" yaml:"match" toml:"match"`
	Actions PolicyRuleActions `json:"actions" yaml:"actions" toml:"actions"`
}

// PolicyRuleMatch specifies match predicates. Across non-empty fields, ALL fields must match (AND);
// within a single field list, ANY pattern/value matches (OR).
type PolicyRuleMatch struct {
	BaseBranches []string `json:"base_branches,omitempty" yaml:"base_branches,omitempty" toml:"base_branches,omitempty"`
	Paths        []string `json:"paths,omitempty" yaml:"paths,omitempty" toml:"paths,omitempty"`
	Labels       []string `json:"labels,omitempty" yaml:"labels,omitempty" toml:"labels,omitempty"`
	Codeowners   []string `json:"codeowners,omitempty" yaml:"codeowners,omitempty" toml:"codeowners,omitempty"`
}

// PolicyRuleActions defines the scheduling overrides applied when a rule matches.
type PolicyRuleActions struct {
	PriorityWeight                    *int                `json:"priority_weight,omitempty" yaml:"priority_weight,omitempty" toml:"priority_weight,omitempty"`
	Lane                              string              `json:"lane,omitempty" yaml:"lane,omitempty" toml:"lane,omitempty"`
	ExtraApprovals                    *int                `json:"extra_approvals,omitempty" yaml:"extra_approvals,omitempty" toml:"extra_approvals,omitempty"`
	RequiredChecks                    []string            `json:"required_checks,omitempty" yaml:"required_checks,omitempty" toml:"required_checks,omitempty"`
	PreEnqueueRequiredChecks          []string            `json:"pre_enqueue_required_checks,omitempty" yaml:"pre_enqueue_required_checks,omitempty" toml:"pre_enqueue_required_checks,omitempty"`
	QueueRequiredChecks               []string            `json:"queue_required_checks,omitempty" yaml:"queue_required_checks,omitempty" toml:"queue_required_checks,omitempty"`
	RequireCodeownersApproval         *bool               `json:"require_codeowners_approval,omitempty" yaml:"require_codeowners_approval,omitempty" toml:"require_codeowners_approval,omitempty"`
	DismissStaleApprovalsOnHeadChange *bool               `json:"dismiss_stale_approvals_on_head_change,omitempty" yaml:"dismiss_stale_approvals_on_head_change,omitempty" toml:"dismiss_stale_approvals_on_head_change,omitempty"`
	CodeownersTeamMembers             map[string][]string `json:"codeowners_team_members,omitempty" yaml:"codeowners_team_members,omitempty" toml:"codeowners_team_members,omitempty"`
	AutoHold                          *bool               `json:"auto_hold,omitempty" yaml:"auto_hold,omitempty" toml:"auto_hold,omitempty"`
	AutoHoldReason                    string              `json:"auto_hold_reason,omitempty" yaml:"auto_hold_reason,omitempty" toml:"auto_hold_reason,omitempty"`
	FreezeOverride                    *bool               `json:"freeze_override,omitempty" yaml:"freeze_override,omitempty" toml:"freeze_override,omitempty"`
}

// RuleEvalInput provides the PR context used to evaluate ordered PolicyRules.
type RuleEvalInput struct {
	BaseBranch   string   `json:"base_branch"`
	ChangedFiles []string `json:"changed_files,omitempty"`
	Labels       []string `json:"labels,omitempty"`
	Codeowners   []string `json:"codeowners,omitempty"`
}

// RuleMatchExplanation records whether one ordered rule matched and why.
type RuleMatchExplanation struct {
	Index          int      `json:"index"`
	RuleName       string   `json:"rule_name"`
	Enabled        bool     `json:"enabled"`
	Matched        bool     `json:"matched"`
	Reasons        []string `json:"reasons"`
	AppliedActions []string `json:"applied_actions,omitempty"`
}

// RuleEvaluationResult holds the ordered dry-run explanation and merged effective actions.
type RuleEvaluationResult struct {
	MatchedRules                      []string               `json:"matched_rules"`
	Explanations                      []RuleMatchExplanation `json:"explanations"`
	PriorityWeight                    *int                   `json:"priority_weight,omitempty"`
	Lane                              string                 `json:"lane,omitempty"`
	ExtraApprovals                    int                    `json:"extra_approvals"`
	RequiredChecks                    []string               `json:"required_checks"`
	PreEnqueueRequiredChecks          []string               `json:"pre_enqueue_required_checks,omitempty"`
	QueueRequiredChecks               []string               `json:"queue_required_checks,omitempty"`
	RequireCodeownersApproval         *bool                  `json:"require_codeowners_approval,omitempty"`
	DismissStaleApprovalsOnHeadChange *bool                  `json:"dismiss_stale_approvals_on_head_change,omitempty"`
	CodeownersTeamMembers             map[string][]string    `json:"codeowners_team_members,omitempty"`
	AutoHold                          bool                   `json:"auto_hold"`
	AutoHoldReason                    string                 `json:"auto_hold_reason,omitempty"`
	FreezeOverride                    *bool                  `json:"freeze_override,omitempty"`
}

// IsEnabled reports whether the rule is active (defaults to true when Enabled is nil).
func (r PolicyRule) IsEnabled() bool {
	return r.Enabled == nil || *r.Enabled
}

// ClonePolicyRules returns a deep copy of rules.
func ClonePolicyRules(rules []PolicyRule) []PolicyRule {
	if len(rules) == 0 {
		return nil
	}
	out := make([]PolicyRule, len(rules))
	for i, r := range rules {
		cp := PolicyRule{
			Name: r.Name,
			Match: PolicyRuleMatch{
				BaseBranches: append([]string(nil), r.Match.BaseBranches...),
				Paths:        append([]string(nil), r.Match.Paths...),
				Labels:       append([]string(nil), r.Match.Labels...),
				Codeowners:   append([]string(nil), r.Match.Codeowners...),
			},
			Actions: PolicyRuleActions{
				Lane:                     r.Actions.Lane,
				RequiredChecks:           append([]string(nil), r.Actions.RequiredChecks...),
				PreEnqueueRequiredChecks: append([]string(nil), r.Actions.PreEnqueueRequiredChecks...),
				QueueRequiredChecks:      append([]string(nil), r.Actions.QueueRequiredChecks...),
				CodeownersTeamMembers:    CloneStringSliceMap(r.Actions.CodeownersTeamMembers),
				AutoHoldReason:           r.Actions.AutoHoldReason,
			},
		}
		if r.Actions.RequireCodeownersApproval != nil {
			v := *r.Actions.RequireCodeownersApproval
			cp.Actions.RequireCodeownersApproval = &v
		}
		if r.Actions.DismissStaleApprovalsOnHeadChange != nil {
			v := *r.Actions.DismissStaleApprovalsOnHeadChange
			cp.Actions.DismissStaleApprovalsOnHeadChange = &v
		}
		if r.Enabled != nil {
			v := *r.Enabled
			cp.Enabled = &v
		}
		if r.Actions.PriorityWeight != nil {
			v := *r.Actions.PriorityWeight
			cp.Actions.PriorityWeight = &v
		}
		if r.Actions.ExtraApprovals != nil {
			v := *r.Actions.ExtraApprovals
			cp.Actions.ExtraApprovals = &v
		}
		if r.Actions.AutoHold != nil {
			v := *r.Actions.AutoHold
			cp.Actions.AutoHold = &v
		}
		if r.Actions.FreezeOverride != nil {
			v := *r.Actions.FreezeOverride
			cp.Actions.FreezeOverride = &v
		}
		out[i] = cp
	}
	return out
}

// ValidatePolicyRules validates ordered conditional policy rules.
func ValidatePolicyRules(rules []PolicyRule) error {
	if len(rules) > maxPolicyRules {
		return fmt.Errorf("%w: rules exceeds maximum %d entries", ErrInvalidPolicy, maxPolicyRules)
	}
	for i, rule := range rules {
		if err := validatePolicyRule(i, rule); err != nil {
			return err
		}
	}
	return nil
}

func validatePolicyRule(idx int, rule PolicyRule) error {
	name := strings.TrimSpace(rule.Name)
	if name == "" {
		return fmt.Errorf("%w: rules[%d].name is required", ErrInvalidPolicy, idx)
	}
	if len(name) > maxPolicyRuleNameLen {
		return fmt.Errorf("%w: rules[%d].name exceeds %d characters", ErrInvalidPolicy, idx, maxPolicyRuleNameLen)
	}
	if err := validatePolicyRuleMatch(idx, name, rule.Match); err != nil {
		return err
	}
	return validatePolicyRuleActions(idx, name, rule.Actions)
}

func validatePolicyRuleMatch(idx int, name string, m PolicyRuleMatch) error {
	if len(m.BaseBranches) == 0 && len(m.Paths) == 0 && len(m.Labels) == 0 && len(m.Codeowners) == 0 {
		return fmt.Errorf("%w: rules[%d] (%q) must specify at least one match condition", ErrInvalidPolicy, idx, name)
	}
	if len(m.BaseBranches) > maxPolicyRuleConditions || len(m.Paths) > maxPolicyRuleConditions ||
		len(m.Labels) > maxPolicyRuleConditions || len(m.Codeowners) > maxPolicyRuleConditions {
		return fmt.Errorf("%w: rules[%d] (%q) match list exceeds maximum %d entries", ErrInvalidPolicy, idx, name, maxPolicyRuleConditions)
	}
	for _, br := range m.BaseBranches {
		p := strings.TrimSpace(br)
		if p == "" {
			return fmt.Errorf("%w: rules[%d] (%q) contains empty base_branch pattern", ErrInvalidPolicy, idx, name)
		}
		if _, err := path.Match(strings.ReplaceAll(p, "/", "\x00"), "main"); err != nil {
			return fmt.Errorf("%w: rules[%d] (%q) invalid base_branch glob %q: %w", ErrInvalidPolicy, idx, name, br, err)
		}
	}
	for _, rawPath := range m.Paths {
		pat := normalizeLanePattern(rawPath)
		if pat == "" || !isValidLaneGlob(pat) {
			return fmt.Errorf("%w: rules[%d] (%q) invalid path glob %q", ErrInvalidPolicy, idx, name, rawPath)
		}
	}
	for _, lbl := range m.Labels {
		if strings.TrimSpace(lbl) == "" {
			return fmt.Errorf("%w: rules[%d] (%q) contains empty label matcher", ErrInvalidPolicy, idx, name)
		}
	}
	for _, co := range m.Codeowners {
		if strings.TrimSpace(co) == "" {
			return fmt.Errorf("%w: rules[%d] (%q) contains empty codeowners matcher", ErrInvalidPolicy, idx, name)
		}
	}
	return nil
}

func validatePolicyRuleActions(idx int, name string, a PolicyRuleActions) error {
	hasAction := false
	if a.PriorityWeight != nil {
		hasAction = true
		if err := validateIntRange(fmt.Sprintf("rules[%d].actions.priority_weight", idx), *a.PriorityWeight, MinAuthorPriorityWeight, MaxAuthorPriorityWeight); err != nil {
			return err
		}
	}
	if lane := strings.TrimSpace(a.Lane); lane != "" {
		hasAction = true
		lower := strings.ToLower(lane)
		if lower != LaneShared && !laneNameRe.MatchString(lower) {
			return fmt.Errorf("%w: rules[%d] (%q) invalid action lane %q", ErrInvalidPolicy, idx, name, a.Lane)
		}
	}
	if a.ExtraApprovals != nil {
		hasAction = true
		if err := validateIntRange(fmt.Sprintf("rules[%d].actions.extra_approvals", idx), *a.ExtraApprovals, 0, maxPolicyRuleApprovals); err != nil {
			return err
		}
	}
	if len(a.RequiredChecks) > 0 {
		hasAction = true
		if err := validatePolicyRuleChecks(idx, name, a.RequiredChecks); err != nil {
			return err
		}
	}
	wave3HasAction, err := validatePolicyRuleWave3Actions(idx, a)
	if err != nil {
		return err
	}
	hasAction = hasAction || wave3HasAction
	if a.AutoHold != nil {
		hasAction = true
		if len(strings.TrimSpace(a.AutoHoldReason)) > 256 {
			return fmt.Errorf("%w: rules[%d] (%q) auto_hold_reason exceeds 256 characters", ErrInvalidPolicy, idx, name)
		}
	}
	if a.FreezeOverride != nil {
		hasAction = true
	}
	if !hasAction {
		return fmt.Errorf("%w: rules[%d] (%q) must specify at least one action", ErrInvalidPolicy, idx, name)
	}
	return nil
}

func validatePolicyRuleWave3Actions(idx int, a PolicyRuleActions) (bool, error) {
	hasAction := a.RequireCodeownersApproval != nil || a.DismissStaleApprovalsOnHeadChange != nil
	if len(a.PreEnqueueRequiredChecks) > 0 {
		hasAction = true
		if err := validateCheckNameList(fmt.Sprintf("rules[%d].actions.pre_enqueue_required_checks", idx), a.PreEnqueueRequiredChecks, maxPolicyRuleChecks); err != nil {
			return false, err
		}
	}
	if len(a.QueueRequiredChecks) > 0 {
		hasAction = true
		if err := validateCheckNameList(fmt.Sprintf("rules[%d].actions.queue_required_checks", idx), a.QueueRequiredChecks, maxPolicyRuleChecks); err != nil {
			return false, err
		}
	}
	if len(a.CodeownersTeamMembers) > 0 {
		hasAction = true
		if err := validateCodeownersTeamMembers(fmt.Sprintf("rules[%d].actions.codeowners_team_members", idx), a.CodeownersTeamMembers); err != nil {
			return false, err
		}
	}
	return hasAction, nil
}

func validatePolicyRuleChecks(idx int, name string, checks []string) error {
	if len(checks) > maxPolicyRuleChecks {
		return fmt.Errorf("%w: rules[%d] (%q) required_checks exceeds maximum %d", ErrInvalidPolicy, idx, name, maxPolicyRuleChecks)
	}
	for _, chk := range checks {
		if strings.TrimSpace(chk) == "" {
			return fmt.Errorf("%w: rules[%d] (%q) contains empty required_check", ErrInvalidPolicy, idx, name)
		}
	}
	return nil
}

// EvaluatePolicyRules evaluates ordered rules against input, merging actions deterministically:
// scalar overrides (priority_weight, lane, auto_hold, freeze_override) use last-matching-rule wins;
// required_checks are unioned; extra_approvals are summed (capped at 20).
func EvaluatePolicyRules(rules []PolicyRule, input RuleEvalInput) RuleEvaluationResult {
	res := RuleEvaluationResult{
		MatchedRules:   []string{},
		Explanations:   make([]RuleMatchExplanation, 0, len(rules)),
		RequiredChecks: []string{},
	}
	seenChecks := make(map[string]struct{})
	seenPreChecks := make(map[string]struct{})
	seenQueueChecks := make(map[string]struct{})
	for i, rule := range rules {
		exp := evaluateSingleRule(i, rule, input)
		if exp.Matched {
			res.MatchedRules = append(res.MatchedRules, rule.Name)
			exp.AppliedActions = applyRuleActions(&res, rule, seenChecks, seenPreChecks, seenQueueChecks)
		}
		res.Explanations = append(res.Explanations, exp)
	}
	sort.Strings(res.RequiredChecks)
	sort.Strings(res.PreEnqueueRequiredChecks)
	sort.Strings(res.QueueRequiredChecks)
	return res
}

func evaluateSingleRule(idx int, rule PolicyRule, input RuleEvalInput) RuleMatchExplanation {
	exp := RuleMatchExplanation{
		Index:    idx,
		RuleName: rule.Name,
		Enabled:  rule.IsEnabled(),
		Reasons:  []string{},
	}
	if !rule.IsEnabled() {
		exp.Reasons = append(exp.Reasons, "rule is disabled")
		return exp
	}
	matchedAll := true
	if len(rule.Match.BaseBranches) > 0 {
		if pat, ok := matchAnyBranchGlob(rule.Match.BaseBranches, input.BaseBranch); ok {
			exp.Reasons = append(exp.Reasons, fmt.Sprintf("base_branch %q matched %q", input.BaseBranch, pat))
		} else {
			matchedAll = false
			exp.Reasons = append(exp.Reasons, fmt.Sprintf("base_branch %q did not match %v", input.BaseBranch, rule.Match.BaseBranches))
		}
	}
	if len(rule.Match.Paths) > 0 {
		if file, pat, ok := matchAnyPathGlob(rule.Match.Paths, input.ChangedFiles); ok {
			exp.Reasons = append(exp.Reasons, fmt.Sprintf("changed path %q matched %q", file, pat))
		} else {
			matchedAll = false
			exp.Reasons = append(exp.Reasons, fmt.Sprintf("no changed files matched paths %v", rule.Match.Paths))
		}
	}
	if len(rule.Match.Labels) > 0 {
		if lbl, ok := matchAnyCaseInsensitive(rule.Match.Labels, input.Labels); ok {
			exp.Reasons = append(exp.Reasons, fmt.Sprintf("label %q matched", lbl))
		} else {
			matchedAll = false
			exp.Reasons = append(exp.Reasons, fmt.Sprintf("no PR labels matched %v", rule.Match.Labels))
		}
	}
	if len(rule.Match.Codeowners) > 0 {
		if owner, ok := matchAnyCaseInsensitive(rule.Match.Codeowners, input.Codeowners); ok {
			exp.Reasons = append(exp.Reasons, fmt.Sprintf("CODEOWNERS owner %q matched", owner))
		} else {
			matchedAll = false
			exp.Reasons = append(exp.Reasons, fmt.Sprintf("no CODEOWNERS owners matched %v", rule.Match.Codeowners))
		}
	}
	exp.Matched = matchedAll
	return exp
}

func applyRuleActions(res *RuleEvaluationResult, rule PolicyRule, seenChecks, seenPreChecks, seenQueueChecks map[string]struct{}) []string {
	var applied []string
	a := rule.Actions
	if a.PriorityWeight != nil {
		v := *a.PriorityWeight
		res.PriorityWeight = &v
		applied = append(applied, fmt.Sprintf("priority_weight=%d", v))
	}
	if lane := strings.ToLower(strings.TrimSpace(a.Lane)); lane != "" {
		res.Lane = lane
		applied = append(applied, fmt.Sprintf("lane=%s", lane))
	}
	if a.ExtraApprovals != nil && *a.ExtraApprovals > 0 {
		res.ExtraApprovals = min(res.ExtraApprovals+*a.ExtraApprovals, maxPolicyRuleApprovals)
		applied = append(applied, fmt.Sprintf("extra_approvals=+%d", *a.ExtraApprovals))
	}
	applied = appendUniqueRuleChecks(&res.RequiredChecks, a.RequiredChecks, seenChecks, "required_check", applied)
	applied = appendUniqueRuleChecks(&res.PreEnqueueRequiredChecks, a.PreEnqueueRequiredChecks, seenPreChecks, "pre_enqueue_required_check", applied)
	applied = appendUniqueRuleChecks(&res.QueueRequiredChecks, a.QueueRequiredChecks, seenQueueChecks, "queue_required_check", applied)
	if a.RequireCodeownersApproval != nil {
		v := *a.RequireCodeownersApproval
		res.RequireCodeownersApproval = &v
		applied = append(applied, fmt.Sprintf("require_codeowners_approval=%t", v))
	}
	if a.DismissStaleApprovalsOnHeadChange != nil {
		v := *a.DismissStaleApprovalsOnHeadChange
		res.DismissStaleApprovalsOnHeadChange = &v
		applied = append(applied, fmt.Sprintf("dismiss_stale_approvals_on_head_change=%t", v))
	}
	if len(a.CodeownersTeamMembers) > 0 {
		res.CodeownersTeamMembers = MergeStringSliceMaps(res.CodeownersTeamMembers, a.CodeownersTeamMembers)
		applied = append(applied, fmt.Sprintf("codeowners_team_members=%d", len(a.CodeownersTeamMembers)))
	}
	if a.AutoHold != nil {
		res.AutoHold = *a.AutoHold
		if *a.AutoHold {
			reason := strings.TrimSpace(a.AutoHoldReason)
			if reason == "" {
				reason = fmt.Sprintf("Held by policy rule %q", rule.Name)
			}
			res.AutoHoldReason = reason
			applied = append(applied, "auto_hold=true")
		} else {
			res.AutoHoldReason = ""
			applied = append(applied, "auto_hold=false")
		}
	}
	if a.FreezeOverride != nil {
		v := *a.FreezeOverride
		res.FreezeOverride = &v
		applied = append(applied, fmt.Sprintf("freeze_override=%t", v))
	}
	return applied
}

func appendUniqueRuleChecks(dst *[]string, checks []string, seen map[string]struct{}, prefix string, applied []string) []string {
	for _, raw := range checks {
		chk := strings.TrimSpace(raw)
		if chk == "" {
			continue
		}
		key := strings.ToLower(chk)
		if _, exists := seen[key]; !exists {
			seen[key] = struct{}{}
			*dst = append(*dst, chk)
		}
		applied = append(applied, fmt.Sprintf("%s=%s", prefix, chk))
	}
	return applied
}

func matchAnyBranchGlob(patterns []string, branch string) (string, bool) {
	b := strings.TrimSpace(branch)
	if b == "" {
		return "", false
	}
	for _, raw := range patterns {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		if p == b {
			return p, true
		}
		if ok, err := path.Match(strings.ReplaceAll(p, "/", "\x00"), strings.ReplaceAll(b, "/", "\x00")); err == nil && ok {
			return p, true
		}
	}
	return "", false
}

func matchAnyPathGlob(patterns, files []string) (string, string, bool) {
	for _, file := range files {
		for _, pat := range patterns {
			if MatchLanePath(pat, file) {
				return file, pat, true
			}
		}
	}
	return "", "", false
}

func matchAnyCaseInsensitive(targets, actuals []string) (string, bool) {
	for _, actual := range actuals {
		normActual := strings.TrimSpace(actual)
		if normActual == "" {
			continue
		}
		if slices.ContainsFunc(targets, func(t string) bool {
			return strings.EqualFold(strings.TrimSpace(t), normActual)
		}) {
			return normActual, true
		}
	}
	return "", false
}
