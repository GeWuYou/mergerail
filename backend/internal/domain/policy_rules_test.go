package domain

import (
	"testing"
)

func TestParseAndResolveCodeowners(t *testing.T) {
	raw := `
# Global fallback owner
* @org/core-maintainers
*.sql @org/dba # inline comment
/backend/internal/auth/ @org/security @alice
docs/** @org/docs
`
	entries := ParseCodeowners(raw)
	if len(entries) != 4 {
		t.Fatalf("expected 4 codeowners entries, got %d", len(entries))
	}

	got := ResolveCodeowners(entries, []string{
		"backend/internal/auth/jwt.go",
		"migrations/025_init.sql",
		"README.md",
	})
	want := []string{"@alice", "@org/core-maintainers", "@org/dba", "@org/security"}
	if len(got) != len(want) {
		t.Fatalf("resolved owners mismatch: got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("owner[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	rootOnly := ParseCodeowners("/* @org/root-owners\n")
	if got := ResolveCodeowners(rootOnly, []string{"README.md"}); len(got) != 1 || got[0] != "@org/root-owners" {
		t.Fatalf("expected /* to match root file README.md, got %v", got)
	}
	if got := ResolveCodeowners(rootOnly, []string{"dir/file.go"}); len(got) != 0 {
		t.Fatalf("expected /* NOT to match nested dir/file.go, got %v", got)
	}
}

func TestEvaluatePolicyRulesAndValidation(t *testing.T) {
	prioHigh := 5
	extraOne := 1
	extraTwo := 2
	holdTrue := true
	freezeBypass := true
	disabled := false

	rules := []PolicyRule{
		{
			Name: "security-paths",
			Match: PolicyRuleMatch{
				BaseBranches: []string{"main", "release/*"},
				Paths:        []string{"backend/internal/auth/**"},
				Codeowners:   []string{"@org/security"},
			},
			Actions: PolicyRuleActions{
				ExtraApprovals: &extraOne,
				RequiredChecks: []string{"security-scan", "unit-tests"},
				Lane:           "security",
			},
		},
		{
			Name:    "disabled-rule",
			Enabled: &disabled,
			Match:   PolicyRuleMatch{Labels: []string{"hotfix"}},
			Actions: PolicyRuleActions{AutoHold: &holdTrue},
		},
		{
			Name: "hotfix-override",
			Match: PolicyRuleMatch{
				BaseBranches: []string{"release/*"},
				Labels:       []string{"hotfix"},
			},
			Actions: PolicyRuleActions{
				PriorityWeight: &prioHigh,
				ExtraApprovals: &extraTwo,
				RequiredChecks: []string{"smoke-test"},
				FreezeOverride: &freezeBypass,
			},
		},
	}

	if err := ValidatePolicyRules(rules); err != nil {
		t.Fatalf("ValidatePolicyRules failed: %v", err)
	}

	res := EvaluatePolicyRules(rules, RuleEvalInput{
		BaseBranch:   "release/2.0",
		ChangedFiles: []string{"backend/internal/auth/token.go"},
		Labels:       []string{"HotFix"},
		Codeowners:   []string{"@ORG/SECURITY"},
	})
	if len(res.MatchedRules) != 2 {
		t.Fatalf("expected 2 matched rules, got %v", res.MatchedRules)
	}
	if res.PriorityWeight == nil || *res.PriorityWeight != 5 {
		t.Fatalf("expected priority_weight=5, got %v", res.PriorityWeight)
	}
	if res.Lane != "security" {
		t.Fatalf("expected lane=security, got %q", res.Lane)
	}
	if res.ExtraApprovals != 3 {
		t.Fatalf("expected extra_approvals=3, got %d", res.ExtraApprovals)
	}
	if len(res.RequiredChecks) != 3 {
		t.Fatalf("expected 3 required_checks, got %v", res.RequiredChecks)
	}
	if res.FreezeOverride == nil || !*res.FreezeOverride {
		t.Fatalf("expected freeze_override=true, got %v", res.FreezeOverride)
	}
	if res.AutoHold {
		t.Fatal("disabled rule should not apply auto_hold")
	}

	// Invalid rule (no match predicate) must fail validation.
	if err := ValidatePolicyRules([]PolicyRule{{Name: "empty"}}); err == nil {
		t.Fatal("expected error for rule with no match predicates")
	}
}
