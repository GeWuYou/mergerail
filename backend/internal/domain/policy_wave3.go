package domain

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	// DefaultPRCommitStatusContext is the default commit status context published by MergeRail.
	DefaultPRCommitStatusContext = "mergerail/queue"
	// MaxPRCommitStatusContextLen bounds custom commit status context names.
	MaxPRCommitStatusContextLen = 128
	// MaxStageRequiredChecks bounds pre_enqueue_required_checks and queue_required_checks list lengths.
	MaxStageRequiredChecks = 64
	// MaxCodeownersTeams bounds the number of @org/team entries in codeowners_team_members.
	MaxCodeownersTeams = 100
	// MaxCodeownersMembersPerTeam bounds member entries per team in codeowners_team_members.
	MaxCodeownersMembersPerTeam = 200
	// MaxPriorityAgingSecPerPoint bounds priority_aging_sec_per_point (up to 24 hours per point).
	MaxPriorityAgingSecPerPoint = 86400
	// MaxPreemptionsPerPRLimit bounds max_preemptions_per_pr.
	MaxPreemptionsPerPRLimit = 100
)

// EffectivePRCommitStatusContext returns the configured commit status context or DefaultPRCommitStatusContext.
func (p GlobalPolicy) EffectivePRCommitStatusContext() string {
	trimmed := strings.TrimSpace(p.PRCommitStatusContext)
	if trimmed == "" {
		return DefaultPRCommitStatusContext
	}
	return trimmed
}

func (e *EffectivePolicy) applyWave3Override(o *RepoOverride) {
	if o.RedMainPaused {
		e.RedMainPaused = true
		e.RedMainFailedSHA = strings.TrimSpace(o.RedMainFailedSHA)
	} else if o.PausedOverride != nil && !*o.PausedOverride {
		e.RedMainPaused = false
		e.RedMainFailedSHA = ""
	}
	overridePtr(&e.PRCommitStatusEnabled, o.PRCommitStatusEnabled)
	overrideString(&e.PRCommitStatusContext, o.PRCommitStatusContext)
	if len(o.PreEnqueueRequiredChecks) > 0 {
		e.PreEnqueueRequiredChecks = append([]string(nil), o.PreEnqueueRequiredChecks...)
	}
	if len(o.QueueRequiredChecks) > 0 {
		e.QueueRequiredChecks = append([]string(nil), o.QueueRequiredChecks...)
	}
	overridePtr(&e.RequireCodeownersApproval, o.RequireCodeownersApproval)
	overridePtr(&e.DismissStaleApprovalsOnHeadChange, o.DismissStaleApprovalsOnHeadChange)
	if len(o.CodeownersTeamMembers) > 0 {
		e.CodeownersTeamMembers = CloneStringSliceMap(o.CodeownersTeamMembers)
	}
	overridePtr(&e.AutoPauseOnRedMain, o.AutoPauseOnRedMain)
	overridePtr(&e.AutoResumeOnGreenMain, o.AutoResumeOnGreenMain)
	if len(o.RedMainWorkflows) > 0 {
		e.RedMainWorkflows = append([]string(nil), o.RedMainWorkflows...)
	}
	overridePtr(&e.PriorityAgingSecPerPoint, o.PriorityAgingSecPerPoint)
	overridePtr(&e.MaxPreemptionsPerPR, o.MaxPreemptionsPerPR)
}

// CloneStringSliceMap returns a deep copy of a string -> []string map.
func CloneStringSliceMap(src map[string][]string) map[string][]string {
	if src == nil {
		return nil
	}
	out := make(map[string][]string, len(src))
	for k, v := range src {
		out[k] = append([]string(nil), v...)
	}
	return out
}

// MergeStringSliceMaps returns a deep-merged copy of base overlaid by extra (case-insensitive keys, deduplicated members).
func MergeStringSliceMaps(base, extra map[string][]string) map[string][]string {
	if len(base) == 0 && len(extra) == 0 {
		return nil
	}
	out := make(map[string][]string, len(base)+len(extra))
	keyCase := make(map[string]string, len(base)+len(extra))
	addEntry := func(rawTeam string, members []string) {
		team := strings.TrimSpace(rawTeam)
		if team == "" {
			return
		}
		lk := strings.ToLower(team)
		canonical, ok := keyCase[lk]
		if !ok {
			canonical = team
			keyCase[lk] = canonical
		}
		seen := make(map[string]struct{}, len(out[canonical])+len(members))
		for _, m := range out[canonical] {
			seen[strings.ToLower(strings.TrimSpace(m))] = struct{}{}
		}
		for _, rawM := range members {
			m := strings.TrimSpace(rawM)
			if m == "" {
				continue
			}
			lm := strings.ToLower(m)
			if _, dup := seen[lm]; dup {
				continue
			}
			seen[lm] = struct{}{}
			out[canonical] = append(out[canonical], m)
		}
	}
	for k, v := range base {
		addEntry(k, v)
	}
	for k, v := range extra {
		addEntry(k, v)
	}
	return out
}

// StringSliceMapsEqual reports whether two string -> []string maps are equal.
func StringSliceMapsEqual(a, b map[string][]string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return maps.EqualFunc(a, b, slices.Equal)
}

func validateWave3GlobalPolicy(p GlobalPolicy) error {
	if err := validateCommitStatusContext(p.PRCommitStatusContext); err != nil {
		return err
	}
	if err := validateCheckNameList("pre_enqueue_required_checks", p.PreEnqueueRequiredChecks, MaxStageRequiredChecks); err != nil {
		return err
	}
	if err := validateCheckNameList("queue_required_checks", p.QueueRequiredChecks, MaxStageRequiredChecks); err != nil {
		return err
	}
	if err := validateCodeownersTeamMembers("codeowners_team_members", p.CodeownersTeamMembers); err != nil {
		return err
	}
	if err := validateCheckNameList("red_main_workflows", p.RedMainWorkflows, MaxStageRequiredChecks); err != nil {
		return err
	}
	if err := validateIntRange("priority_aging_sec_per_point", p.PriorityAgingSecPerPoint, 0, MaxPriorityAgingSecPerPoint); err != nil {
		return err
	}
	return validateIntRange("max_preemptions_per_pr", p.MaxPreemptionsPerPR, 0, MaxPreemptionsPerPRLimit)
}

func validateWave3RepoOverride(o RepoOverride) error {
	if err := validateCommitStatusContext(o.PRCommitStatusContext); err != nil {
		return err
	}
	if err := validateCheckNameList("pre_enqueue_required_checks", o.PreEnqueueRequiredChecks, MaxStageRequiredChecks); err != nil {
		return err
	}
	if err := validateCheckNameList("queue_required_checks", o.QueueRequiredChecks, MaxStageRequiredChecks); err != nil {
		return err
	}
	if err := validateCodeownersTeamMembers("codeowners_team_members", o.CodeownersTeamMembers); err != nil {
		return err
	}
	if err := validateCheckNameList("red_main_workflows", o.RedMainWorkflows, MaxStageRequiredChecks); err != nil {
		return err
	}
	if o.PriorityAgingSecPerPoint != nil {
		if err := validateIntRange("priority_aging_sec_per_point", *o.PriorityAgingSecPerPoint, 0, MaxPriorityAgingSecPerPoint); err != nil {
			return err
		}
	}
	if o.MaxPreemptionsPerPR != nil {
		if err := validateIntRange("max_preemptions_per_pr", *o.MaxPreemptionsPerPR, 0, MaxPreemptionsPerPRLimit); err != nil {
			return err
		}
	}
	return nil
}

func validateCommitStatusContext(raw string) error {
	if raw == "" {
		return nil
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fmt.Errorf("%w: pr_commit_status_context must not be blank whitespace", ErrInvalidPolicy)
	}
	if len(trimmed) > MaxPRCommitStatusContextLen {
		return fmt.Errorf("%w: pr_commit_status_context exceeds %d characters", ErrInvalidPolicy, MaxPRCommitStatusContextLen)
	}
	if strings.ContainsAny(trimmed, "\r\n\t") {
		return fmt.Errorf("%w: pr_commit_status_context must not contain control whitespace", ErrInvalidPolicy)
	}
	return nil
}

func validateCheckNameList(field string, checks []string, maxLen int) error {
	if len(checks) > maxLen {
		return fmt.Errorf("%w: %s exceeds maximum %d entries", ErrInvalidPolicy, field, maxLen)
	}
	for _, raw := range checks {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return fmt.Errorf("%w: %s contains an empty entry", ErrInvalidPolicy, field)
		}
		if len(trimmed) > 256 {
			return fmt.Errorf("%w: %s entry %q exceeds 256 characters", ErrInvalidPolicy, field, trimmed)
		}
	}
	return nil
}

func validateCodeownersTeamMembers(field string, teams map[string][]string) error {
	if len(teams) > MaxCodeownersTeams {
		return fmt.Errorf("%w: %s exceeds maximum %d teams", ErrInvalidPolicy, field, MaxCodeownersTeams)
	}
	seenTeams := make(map[string]struct{}, len(teams))
	for rawTeam, members := range teams {
		team := strings.TrimSpace(rawTeam)
		if team == "" {
			return fmt.Errorf("%w: %s contains an empty team key", ErrInvalidPolicy, field)
		}
		if len(team) > MaxPolicyAuthorNameLen {
			return fmt.Errorf("%w: %s team key %q exceeds %d characters", ErrInvalidPolicy, field, team, MaxPolicyAuthorNameLen)
		}
		normKey := strings.ToLower(strings.TrimPrefix(team, "@"))
		if _, dup := seenTeams[normKey]; dup {
			return fmt.Errorf("%w: %s contains duplicate team %q", ErrInvalidPolicy, field, team)
		}
		seenTeams[normKey] = struct{}{}
		if len(members) > MaxCodeownersMembersPerTeam {
			return fmt.Errorf("%w: %s[%q] exceeds maximum %d members", ErrInvalidPolicy, field, team, MaxCodeownersMembersPerTeam)
		}
		for _, rawMember := range members {
			member := strings.TrimSpace(rawMember)
			if member == "" {
				return fmt.Errorf("%w: %s[%q] contains an empty member login", ErrInvalidPolicy, field, team)
			}
			if len(member) > MaxPolicyAuthorNameLen {
				return fmt.Errorf("%w: %s[%q] member %q exceeds %d characters", ErrInvalidPolicy, field, team, member, MaxPolicyAuthorNameLen)
			}
		}
	}
	return nil
}
