package domain

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestWave3GlobalPolicyDefaultsAndValidation(t *testing.T) {
	gp := DefaultGlobalPolicy()
	if gp.PRCommitStatusEnabled {
		t.Fatal("PRCommitStatusEnabled must default to false")
	}
	if gp.EffectivePRCommitStatusContext() != DefaultPRCommitStatusContext {
		t.Fatalf("expected default commit status context %q, got %q", DefaultPRCommitStatusContext, gp.EffectivePRCommitStatusContext())
	}
	if gp.RequireCodeownersApproval || gp.DismissStaleApprovalsOnHeadChange {
		t.Fatal("CODEOWNERS/stale approval flags must default to false")
	}
	if gp.AutoPauseOnRedMain || gp.AutoResumeOnGreenMain {
		t.Fatal("red-main circuit breaker flags must default to false")
	}
	if gp.PriorityAgingSecPerPoint != 0 || gp.MaxPreemptionsPerPR != 0 {
		t.Fatal("priority aging and preemption cap must default to 0")
	}
	if err := gp.Validate(); err != nil {
		t.Fatalf("default policy must validate: %v", err)
	}

	badCases := []struct {
		name   string
		mutate func(*GlobalPolicy)
	}{
		{"blank commit status context", func(p *GlobalPolicy) { p.PRCommitStatusContext = "   " }},
		{"newline in commit status context", func(p *GlobalPolicy) { p.PRCommitStatusContext = "mergerail\nqueue" }},
		{"too long commit status context", func(p *GlobalPolicy) { p.PRCommitStatusContext = strings.Repeat("a", MaxPRCommitStatusContextLen+1) }},
		{"empty pre_enqueue check", func(p *GlobalPolicy) { p.PreEnqueueRequiredChecks = []string{"lint", "  "} }},
		{"empty queue_required check", func(p *GlobalPolicy) { p.QueueRequiredChecks = []string{""} }},
		{"empty red_main workflow", func(p *GlobalPolicy) { p.RedMainWorkflows = []string{" "} }},
		{"negative aging", func(p *GlobalPolicy) { p.PriorityAgingSecPerPoint = -1 }},
		{"excessive aging", func(p *GlobalPolicy) { p.PriorityAgingSecPerPoint = MaxPriorityAgingSecPerPoint + 1 }},
		{"negative max preemptions", func(p *GlobalPolicy) { p.MaxPreemptionsPerPR = -1 }},
		{"excessive max preemptions", func(p *GlobalPolicy) { p.MaxPreemptionsPerPR = MaxPreemptionsPerPRLimit + 1 }},
		{"duplicate codeowners team ignoring @ and case", func(p *GlobalPolicy) {
			p.CodeownersTeamMembers = map[string][]string{
				"@Acme/Backend": {"alice"},
				"acme/backend":  {"bob"},
			}
		}},
		{"empty member in codeowners team", func(p *GlobalPolicy) {
			p.CodeownersTeamMembers = map[string][]string{"@acme/core": {"alice", ""}}
		}},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			p := DefaultGlobalPolicy()
			tc.mutate(&p)
			if err := p.Validate(); !errors.Is(err, ErrInvalidPolicy) {
				t.Fatalf("expected ErrInvalidPolicy for %s, got %v", tc.name, err)
			}
		})
	}
}

func TestWave3ApplyOverrideAndPolicyRules(t *testing.T) {
	gp := DefaultGlobalPolicy()
	gp.PRCommitStatusEnabled = false
	gp.PRCommitStatusContext = "mergerail/queue"
	gp.PreEnqueueRequiredChecks = []string{"lint"}
	gp.QueueRequiredChecks = []string{"unit"}
	gp.CodeownersTeamMembers = map[string][]string{"@acme/platform": {"alice"}}

	tTrue := true
	aging := 600
	maxPre := 2
	ov := RepoOverride{
		RepoFullName:                      "acme/app",
		Paused:                            true,
		RedMainPaused:                     true,
		PRCommitStatusEnabled:             &tTrue,
		PRCommitStatusContext:             "ci/mergerail-gate",
		PreEnqueueRequiredChecks:          []string{"lint", "typecheck"},
		QueueRequiredChecks:               []string{"unit", "e2e"},
		RequireCodeownersApproval:         &tTrue,
		DismissStaleApprovalsOnHeadChange: &tTrue,
		CodeownersTeamMembers:             map[string][]string{"@acme/sec": {"carol"}},
		AutoPauseOnRedMain:                &tTrue,
		AutoResumeOnGreenMain:             &tTrue,
		RedMainWorkflows:                  []string{"ci.yml"},
		PriorityAgingSecPerPoint:          &aging,
		MaxPreemptionsPerPR:               &maxPre,
	}
	if err := ov.Validate(); err != nil {
		t.Fatalf("valid Wave 3 RepoOverride failed validation: %v", err)
	}

	eff := EffectivePolicy{GlobalPolicy: gp}.ApplyOverride(&ov)

	if !eff.PRCommitStatusEnabled || eff.EffectivePRCommitStatusContext() != "ci/mergerail-gate" {
		t.Fatalf("unexpected commit status override: enabled=%v ctx=%q", eff.PRCommitStatusEnabled, eff.PRCommitStatusContext)
	}
	if !slices.Equal(eff.PreEnqueueRequiredChecks, []string{"lint", "typecheck"}) || !slices.Equal(eff.QueueRequiredChecks, []string{"unit", "e2e"}) {
		t.Fatalf("unexpected two-stage checks: pre=%v queue=%v", eff.PreEnqueueRequiredChecks, eff.QueueRequiredChecks)
	}
	if !eff.RequireCodeownersApproval || !eff.DismissStaleApprovalsOnHeadChange || !slices.Equal(eff.CodeownersTeamMembers["@acme/sec"], []string{"carol"}) {
		t.Fatalf("unexpected CODEOWNERS override: %+v", eff)
	}
	if !eff.AutoPauseOnRedMain || !eff.AutoResumeOnGreenMain || !eff.RedMainPaused || !slices.Equal(eff.RedMainWorkflows, []string{"ci.yml"}) {
		t.Fatalf("unexpected red-main override: %+v", eff)
	}
	if eff.PriorityAgingSecPerPoint != 600 || eff.MaxPreemptionsPerPR != 2 {
		t.Fatalf("unexpected aging/preemption override: aging=%d maxPre=%d", eff.PriorityAgingSecPerPoint, eff.MaxPreemptionsPerPR)
	}

	// Verify PolicyRule Wave 3 action fields validate and evaluate.
	rule := PolicyRule{
		Name: "security-files",
		Match: PolicyRuleMatch{
			Paths: []string{"security/**"},
		},
		Actions: PolicyRuleActions{
			PreEnqueueRequiredChecks:          []string{"sast-fast"},
			QueueRequiredChecks:               []string{"sast-deep"},
			RequireCodeownersApproval:         &tTrue,
			DismissStaleApprovalsOnHeadChange: &tTrue,
			CodeownersTeamMembers:             map[string][]string{"@acme/security": {"dave"}},
		},
	}
	if err := ValidatePolicyRules([]PolicyRule{rule}); err != nil {
		t.Fatalf("valid Wave 3 PolicyRule failed validation: %v", err)
	}
	eval := EvaluatePolicyRules([]PolicyRule{rule}, RuleEvalInput{
		ChangedFiles: []string{"security/auth.go"},
	})
	if len(eval.MatchedRules) != 1 || !slices.Equal(eval.PreEnqueueRequiredChecks, []string{"sast-fast"}) ||
		!slices.Equal(eval.QueueRequiredChecks, []string{"sast-deep"}) ||
		eval.RequireCodeownersApproval == nil || !*eval.RequireCodeownersApproval ||
		eval.DismissStaleApprovalsOnHeadChange == nil || !*eval.DismissStaleApprovalsOnHeadChange ||
		!slices.Equal(eval.CodeownersTeamMembers["@acme/security"], []string{"dave"}) {
		t.Fatalf("unexpected PolicyRule evaluation: %+v", eval)
	}
}

func TestResolveCodeownersForFileLastMatchWins(t *testing.T) {
	entries := ParseCodeowners(`
* @acme/general
/backend/** @acme/backend @lead
/backend/security/** @acme/security
`)
	if got := ResolveCodeownersForFile(entries, "README.md"); !slices.Equal(got, []string{"@acme/general"}) {
		t.Fatalf("README.md owners = %v", got)
	}
	if got := ResolveCodeownersForFile(entries, "backend/api.go"); !slices.Equal(got, []string{"@acme/backend", "@lead"}) {
		t.Fatalf("backend/api.go owners = %v", got)
	}
	if got := ResolveCodeownersForFile(entries, "backend/security/jwt.go"); !slices.Equal(got, []string{"@acme/security"}) {
		t.Fatalf("backend/security/jwt.go owners = %v", got)
	}
}
