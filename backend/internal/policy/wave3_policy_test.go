package policy

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func TestRepoConfigWave3TOMLParsingAndProvenance(t *testing.T) {
	ctx := context.Background()
	c := newRepoConfigCache(time.Minute)
	tomlSrc := `
pr_commit_status_enabled = true
pr_commit_status_context = "mergerail/custom-gate"
pre_enqueue_required_checks = ["lint", "typecheck"]
queue_required_checks = ["unit", "integration"]
require_codeowners_approval = true
dismiss_stale_approvals_on_head_change = true
auto_pause_on_red_main = true
auto_resume_on_green_main = true
red_main_workflows = ["ci.yml", "release-check.yml"]
priority_aging_sec_per_point = 300
max_preemptions_per_pr = 3

[codeowners_team_members]
"@acme/backend" = ["alice", "bob"]
`
	cli := &stubFileClient{files: map[string][]byte{".mergerail.toml": []byte(tomlSrc)}}
	ov := c.Fetch(ctx, cli, "acme", "app", "main")
	if ov == nil {
		t.Fatalf("expected parsed Wave 3 TOML, err=%q", c.ConfigError("acme", "app", "main"))
	}
	if ov.PRCommitStatusEnabled == nil || !*ov.PRCommitStatusEnabled || ov.PRCommitStatusContext != "mergerail/custom-gate" {
		t.Fatalf("unexpected commit status TOML fields: %+v", ov)
	}
	if !slices.Equal(ov.PreEnqueueRequiredChecks, []string{"lint", "typecheck"}) || !slices.Equal(ov.QueueRequiredChecks, []string{"unit", "integration"}) {
		t.Fatalf("unexpected two-stage check TOML fields: %+v", ov)
	}
	if ov.RequireCodeownersApproval == nil || !*ov.RequireCodeownersApproval ||
		ov.DismissStaleApprovalsOnHeadChange == nil || !*ov.DismissStaleApprovalsOnHeadChange ||
		!slices.Equal(ov.CodeownersTeamMembers["@acme/backend"], []string{"alice", "bob"}) {
		t.Fatalf("unexpected CODEOWNERS TOML fields: %+v", ov)
	}
	if ov.AutoPauseOnRedMain == nil || !*ov.AutoPauseOnRedMain || ov.AutoResumeOnGreenMain == nil || !*ov.AutoResumeOnGreenMain ||
		!slices.Equal(ov.RedMainWorkflows, []string{"ci.yml", "release-check.yml"}) {
		t.Fatalf("unexpected red-main TOML fields: %+v", ov)
	}
	if ov.PriorityAgingSecPerPoint == nil || *ov.PriorityAgingSecPerPoint != 300 || ov.MaxPreemptionsPerPR == nil || *ov.MaxPreemptionsPerPR != 3 {
		t.Fatalf("unexpected aging/preemption TOML fields: %+v", ov)
	}

	defaults := domain.DefaultGlobalPolicy()
	prov := indexProvenance(ComputePolicyProvenance(defaults, defaults, ov, nil, nil))
	for _, field := range []string{
		"pr_commit_status_enabled",
		"pr_commit_status_context",
		"pre_enqueue_required_checks",
		"queue_required_checks",
		"require_codeowners_approval",
		"dismiss_stale_approvals_on_head_change",
		"codeowners_team_members",
		"auto_pause_on_red_main",
		"auto_resume_on_green_main",
		"red_main_workflows",
		"priority_aging_sec_per_point",
		"max_preemptions_per_pr",
	} {
		if got := prov[field]; got.Source != ProvenanceRepoFile {
			t.Fatalf("expected provenance %q for %s, got %+v", ProvenanceRepoFile, field, got)
		}
	}
}

func TestSetRepoRedMainPausedVsManualPauseOrigin(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	mgr, err := NewManager(ctx, st, &stubFileClient{}, nil)
	if err != nil {
		t.Fatal(err)
	}

	// Circuit-breaker pause sets both Paused and RedMainPaused.
	if err := mgr.SetRepoRedMainPaused(ctx, "acme/app", true, "deadbeef"); err != nil {
		t.Fatal(err)
	}
	eff := mgr.EffectiveLocal("acme", "app", "main")
	if !eff.Paused || !eff.RedMainPaused {
		t.Fatalf("expected Paused=true and RedMainPaused=true, got %+v", eff)
	}

	// Manual pause overwrites origin to manual (RedMainPaused=false).
	if err := mgr.SetRepoPaused(ctx, "acme/app", true); err != nil {
		t.Fatal(err)
	}
	eff = mgr.EffectiveLocal("acme", "app", "main")
	if !eff.Paused || eff.RedMainPaused {
		t.Fatalf("expected manual SetRepoPaused to clear RedMainPaused, got paused=%v red_main=%v", eff.Paused, eff.RedMainPaused)
	}

	// Circuit-breaker resume must NOT override manual pause if only called when RedMainPaused,
	// and SetRepoRedMainPaused(false) clears both when invoked by circuit breaker.
	if err := mgr.SetRepoRedMainPaused(ctx, "acme/app", true, "deadbeef"); err != nil {
		t.Fatal(err)
	}
	if err := mgr.SetRepoRedMainPaused(ctx, "acme/app", false, ""); err != nil {
		t.Fatal(err)
	}
	eff = mgr.EffectiveLocal("acme", "app", "main")
	if eff.Paused || eff.RedMainPaused {
		t.Fatalf("expected circuit-breaker recovery to resume repo, got paused=%v red_main=%v", eff.Paused, eff.RedMainPaused)
	}
}
