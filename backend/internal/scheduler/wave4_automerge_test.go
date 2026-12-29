package scheduler

import (
	"context"
	"testing"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

func TestAutoMergeEnrollmentEligibilityAndGuards(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.EnrollmentMode = "auto_merge"
	eng, ff, _, st := newTestHarness(t, gp, nil)
	ff.addRepo("acme/app", "main-0")

	eff := domain.EffectivePolicy{GlobalPolicy: gp}

	// 1. PR with native AutoMergeEnabled=true is eligible without queue label.
	prAuto := forge.PullRequest{
		Number:           10,
		State:            "open",
		Title:            "feat: native auto-merge",
		BaseBranch:       "main",
		HeadSHA:          "sha-auto-1",
		AutoMergeEnabled: true,
	}
	if ok, reason := eng.isPREligible(ctx, "acme", "app", "main", eff, prAuto); !ok {
		t.Fatalf("expected AutoMergeEnabled PR eligible, got reason=%q", reason)
	}

	// 2. PR with queue label (even without AutoMergeEnabled) is eligible.
	prLabeled := forge.PullRequest{
		Number:     11,
		State:      "open",
		Title:      "feat: queue label fallback",
		BaseBranch: "main",
		HeadSHA:    "sha-lbl-1",
		Labels:     []forge.Label{{ID: 1, Name: "merge-queue"}},
	}
	if ok, reason := eng.isPREligible(ctx, "acme", "app", "main", eff, prLabeled); !ok {
		t.Fatalf("expected queue-labeled PR eligible in auto_merge mode, got reason=%q", reason)
	}

	// 3. PR with neither AutoMergeEnabled nor queue label is rejected.
	prPlain := forge.PullRequest{
		Number:     12,
		State:      "open",
		Title:      "feat: not opted in",
		BaseBranch: "main",
		HeadSHA:    "sha-plain-1",
	}
	if ok, _ := eng.isPREligible(ctx, "acme", "app", "main", eff, prPlain); ok {
		t.Fatal("expected PR without auto-merge or queue label to be rejected")
	}

	// 4. Hold label blocks even when AutoMergeEnabled=true.
	prHeld := prAuto
	prHeld.Labels = []forge.Label{{ID: 2, Name: "do-not-merge"}}
	if ok, _ := eng.isPREligible(ctx, "acme", "app", "main", eff, prHeld); ok {
		t.Fatal("expected hold label to block auto_merge PR")
	}

	// 5. Failed label on same ejected SHA blocks; pushing a new SHA clears failed label and re-enrolls.
	if err := st.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: "acme/app",
		PRNumber:     10,
		Kind:         string(domain.QueueEventEjected),
		HeadSHA:      "sha-auto-1",
		Message:      "CI failed",
	}); err != nil {
		t.Fatal(err)
	}
	prFailedSameSHA := prAuto
	prFailedSameSHA.Labels = []forge.Label{{ID: 3, Name: "merge-queue:failed"}}
	if ok, _ := eng.isPREligible(ctx, "acme", "app", "main", eff, prFailedSameSHA); ok {
		t.Fatal("expected failed label on same SHA to block auto_merge PR")
	}

	prFailedNewSHA := prFailedSameSHA
	prFailedNewSHA.HeadSHA = "sha-auto-2"
	if ok, reason := eng.isPREligible(ctx, "acme", "app", "main", eff, prFailedNewSHA); !ok {
		t.Fatalf("expected new SHA to clear failed label and allow auto_merge PR, got reason=%q", reason)
	}

	// 6. SimulatePolicy honors auto_merge mode consistently.
	ff.addPR("acme/app", prAuto)
	ff.addPR("acme/app", prPlain)
	simRes, err := eng.SimulatePolicy(ctx, "acme", "app", "main", nil)
	if err != nil {
		t.Fatalf("SimulatePolicy: %v", err)
	}
	if len(simRes.EligiblePRs) != 1 || simRes.EligiblePRs[0].PRNumber != 10 || len(simRes.RejectedPRs) != 1 || simRes.RejectedPRs[0].PRNumber != 12 {
		t.Fatalf("unexpected auto_merge simulation: eligible=%+v rejected=%+v", simRes.EligiblePRs, simRes.RejectedPRs)
	}
}
