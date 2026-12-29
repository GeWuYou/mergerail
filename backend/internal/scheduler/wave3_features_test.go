package scheduler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/config"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/gitops"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

type recordedCommitStatus struct {
	Owner       string
	Repo        string
	SHA         string
	State       string
	ContextName string
	Description string
	TargetURL   string
	Seq         int
}

type wave3FakeForge struct {
	*fakeForge
	seqMu          sync.Mutex
	seq            int
	reportedStatus []recordedCommitStatus
	mergeSeqs      []int
	reviews        map[string][]forge.PullReview
	files          map[string][]string
	repoFiles      map[string][]byte
	reviewErr      error
	filesErr       error
	fileContentErr error
}

func newWave3FakeForge(base *fakeForge) *wave3FakeForge {
	return &wave3FakeForge{
		fakeForge: base,
		reviews:   make(map[string][]forge.PullReview),
		files:     make(map[string][]string),
		repoFiles: make(map[string][]byte),
	}
}

func (f *wave3FakeForge) ReportCommitStatus(_ context.Context, owner, repo, sha, state, contextName, description, targetURL string) error {
	f.seqMu.Lock()
	f.seq++
	rec := recordedCommitStatus{
		Owner:       owner,
		Repo:        repo,
		SHA:         sha,
		State:       state,
		ContextName: contextName,
		Description: description,
		TargetURL:   targetURL,
		Seq:         f.seq,
	}
	f.reportedStatus = append(f.reportedStatus, rec)
	f.seqMu.Unlock()
	return nil
}

func (f *wave3FakeForge) MergePull(ctx context.Context, owner, repo string, number int, opts forge.MergeOptions) (string, error) {
	f.seqMu.Lock()
	f.seq++
	f.mergeSeqs = append(f.mergeSeqs, f.seq)
	f.seqMu.Unlock()
	return f.fakeForge.MergePull(ctx, owner, repo, number, opts)
}

func (f *wave3FakeForge) ListPullReviews(_ context.Context, owner, repo string, number int) ([]forge.PullReview, error) {
	if f.reviewErr != nil {
		return nil, f.reviewErr
	}
	return f.reviews[fmt.Sprintf("%s/%s#%d", owner, repo, number)], nil
}

func (f *wave3FakeForge) ListPullFiles(_ context.Context, owner, repo string, number int) ([]string, error) {
	if f.filesErr != nil {
		return nil, f.filesErr
	}
	return f.files[fmt.Sprintf("%s/%s#%d", owner, repo, number)], nil
}

func (f *wave3FakeForge) GetFileContent(_ context.Context, _, _, path, _ string) ([]byte, bool, error) {
	if f.fileContentErr != nil {
		return nil, false, f.fileContentErr
	}
	raw, ok := f.repoFiles[path]
	return raw, ok, nil
}

type fakeRevertGitBuilder struct {
	gitops.Builder
	reqs []gitops.RevertCommitRequest
	res  gitops.RevertCommitResult
	err  error
}

func (b *fakeRevertGitBuilder) BuildRevertBranch(_ context.Context, req gitops.RevertCommitRequest) (gitops.RevertCommitResult, error) {
	b.reqs = append(b.reqs, req)
	if b.err != nil {
		return gitops.RevertCommitResult{}, b.err
	}
	return b.res, nil
}

func TestWave3_Deliverable1_ForgeCommitStatusLifecycleAndOrder(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.CancelSupersededMainCI = false
	gp.PRCommitStatusEnabled = true
	gp.PRCommitStatusContext = "mergerail/queue"

	eng, baseFF, _, _ := newTestHarness(t, gp, nil)
	wf := newWave3FakeForge(baseFF)
	eng.forge = wf
	eng.WithPublicURL("https://mq.example.com/")

	wf.addRepo("acme/app", "main-0")
	q := []forge.Label{{ID: 1, Name: "merge-queue"}}
	wf.addPR("acme/app", forge.PullRequest{
		Number: 1, Title: "Good PR", HeadSHA: "sha-good", MergeBase: "main-0", Mergeable: true, Labels: q,
	})
	wf.setStatus("acme/app", "sha-good", "CI / test", "pending")

	// First reconcile: PR #1 transitions to WAITING_CI -> publishes pending with deep link!
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile 1: %v", err)
	}
	if len(wf.reportedStatus) == 0 {
		t.Fatal("expected pending commit status on enqueue/testing")
	}
	lastPending := wf.reportedStatus[len(wf.reportedStatus)-1]
	wantURL := "https://mq.example.com/queues?inspect_repo=acme%2Fapp&pr=1"
	if lastPending.State != "pending" || lastPending.ContextName != "mergerail/queue" || lastPending.TargetURL != wantURL {
		t.Fatalf("unexpected pending status: %+v", lastPending)
	}

	// Mark CI green -> publishes success IMMEDIATELY BEFORE MergePull!
	wf.setStatus("acme/app", "sha-good", "CI / test", "success")
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile 2: %v", err)
	}
	if !wf.pulls["acme/app#1"].Merged {
		t.Fatal("expected PR #1 merged")
	}
	if len(wf.mergeSeqs) != 1 {
		t.Fatalf("expected 1 merge call, got %d", len(wf.mergeSeqs))
	}
	successSeq := -1
	for _, st := range wf.reportedStatus {
		if st.SHA == "sha-good" && st.State == "success" {
			successSeq = st.Seq
		}
	}
	if successSeq <= 0 || successSeq >= wf.mergeSeqs[0] {
		t.Fatalf("expected commit status 'success' (seq=%d) strictly before MergePull (seq=%d); statuses=%+v",
			successSeq, wf.mergeSeqs[0], wf.reportedStatus)
	}

	// PR #2 fails CI -> publishes failure status on ejection!
	baseHead := wf.branches["acme/app:main"]
	wf.addPR("acme/app", forge.PullRequest{
		Number: 2, Title: "Bad PR", HeadSHA: "sha-bad", MergeBase: baseHead, Mergeable: true, Labels: q,
	})
	wf.setStatus("acme/app", "sha-bad", "CI / test", "failure")
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile 3: %v", err)
	}
	foundFailure := false
	for _, st := range wf.reportedStatus {
		if st.SHA == "sha-bad" && st.State == "failure" && strings.Contains(st.TargetURL, "pr=2") {
			foundFailure = true
		}
	}
	if !foundFailure {
		t.Fatalf("expected failure commit status for ejected PR #2, got %+v", wf.reportedStatus)
	}
}

func TestWave3_Deliverable1_ForgeCommitStatusDisabledByDefault(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.CancelSupersededMainCI = false

	eng, baseFF, _, _ := newTestHarness(t, gp, nil)
	wf := newWave3FakeForge(baseFF)
	eng.forge = wf

	wf.addRepo("acme/app", "main-0")
	wf.addPR("acme/app", forge.PullRequest{
		Number: 1, HeadSHA: "sha-1", MergeBase: "main-0", Mergeable: true, Labels: []forge.Label{{ID: 1, Name: "merge-queue"}},
	})
	wf.setStatus("acme/app", "sha-1", "CI", "success")

	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	if len(wf.reportedStatus) != 0 {
		t.Fatalf("expected 0 commit status calls when disabled by default, got %+v", wf.reportedStatus)
	}
}

func TestWave3_Deliverable2_TwoStageCIProfiles(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.CancelSupersededMainCI = false
	gp.PreEnqueueRequiredChecks = []string{"ci/lint"}
	gp.QueueRequiredChecks = []string{"ci/integration"}
	gp.Rules = []domain.PolicyRule{{
		Name:    "db-migration-extra-check",
		Match:   domain.PolicyRuleMatch{Paths: []string{"db/**"}},
		Actions: domain.PolicyRuleActions{QueueRequiredChecks: []string{"ci/migration-test"}},
	}}

	eng, baseFF, _, st := newTestHarness(t, gp, nil)
	wf := newWave3FakeForge(baseFF)
	eng.forge = wf

	wf.addRepo("acme/app", "main-0")
	q := []forge.Label{{ID: 1, Name: "merge-queue"}}

	// PR #1: fast pre-enqueue check ci/lint FAILS -> must be blocked from entering queue!
	wf.addPR("acme/app", forge.PullRequest{
		Number: 1, Title: "Lint broken", HeadSHA: "sha-1", MergeBase: "main-0", Mergeable: true, Labels: q,
	})
	wf.statuses["acme/app:sha-1"] = forge.CombinedStatus{
		State:    "failure",
		Statuses: []forge.CommitStatus{{Context: "ci/lint", Status: "failure"}},
	}

	// PR #2: fast pre-enqueue check ci/lint PASSES, heavy queue checks NOT run yet -> enters queue & waits for queue checks!
	wf.addPR("acme/app", forge.PullRequest{
		Number: 2, Title: "Fast green, heavy pending", HeadSHA: "sha-2", MergeBase: "main-0", Mergeable: true, Labels: q,
	})
	wf.files["acme/app#2"] = []string{"db/001.sql"}
	wf.statuses["acme/app:sha-2"] = forge.CombinedStatus{
		State:    "success",
		Statuses: []forge.CommitStatus{{Context: "ci/lint", Status: "success"}},
	}

	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile 1: %v", err)
	}
	if it1, _ := st.GetOpenQueueItem(ctx, "acme/app", 1); it1 != nil {
		t.Fatalf("expected PR #1 blocked by failing pre_enqueue_required_checks, got %+v", it1)
	}
	it2, _ := st.GetOpenQueueItem(ctx, "acme/app", 2)
	if it2 == nil || it2.State != domain.StateWaitingCI {
		t.Fatalf("expected PR #2 enrolled and waiting for heavy queue_required_checks, got %+v", it2)
	}
	if wf.pulls["acme/app#2"].Merged {
		t.Fatal("PR #2 must NOT merge before queue_required_checks + matched rule checks pass")
	}

	// Only ci/integration passes, rule check ci/migration-test still missing -> still WAITING_CI!
	wf.statuses["acme/app:sha-2"] = forge.CombinedStatus{
		State: "success",
		Statuses: []forge.CommitStatus{
			{Context: "ci/lint", Status: "success"},
			{Context: "ci/integration", Status: "success"},
		},
	}
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile 2: %v", err)
	}
	if wf.pulls["acme/app#2"].Merged {
		t.Fatal("PR #2 must NOT merge while matched rule queue_required_check ci/migration-test is missing")
	}

	// Once both ci/integration AND ci/migration-test pass -> merges!
	wf.statuses["acme/app:sha-2"] = forge.CombinedStatus{
		State: "success",
		Statuses: []forge.CommitStatus{
			{Context: "ci/lint", Status: "success"},
			{Context: "ci/integration", Status: "success"},
			{Context: "ci/migration-test", Status: "success"},
		},
	}
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatalf("reconcile 3: %v", err)
	}
	if !wf.pulls["acme/app#2"].Merged {
		t.Fatal("expected PR #2 merged once all queue_required_checks + rule checks passed")
	}
}

func TestWave3_Deliverable3_CodeownersAndNonStaleHeadSHAApprovals(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.CancelSupersededMainCI = false
	gp.RequireApprovalsBeforeEnqueue = true
	gp.RequireCodeownersApproval = true
	gp.DismissStaleApprovalsOnHeadChange = true
	gp.CodeownersTeamMembers = map[string][]string{
		"@acme/security": {"sec-alice", "sec-bob"},
	}

	st := sqlite.OpenTest(t)
	wf := newWave3FakeForge(newFakeForge())
	pm, err := policy.NewManager(ctx, st, wf, &config.BootstrapPolicy{Global: gp})
	if err != nil {
		t.Fatalf("new policy manager: %v", err)
	}
	eng := NewEngine(st, wf, pm, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eng.cancelPollDelays = []time.Duration{0}

	wf.addRepo("acme/app", "main-0")
	wf.repoFiles["CODEOWNERS"] = []byte(`
/security/** @acme/security
/docs/** @doc-owner
`)
	q := []forge.Label{{ID: 1, Name: "merge-queue"}}
	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

	// PR #1 touches /security/auth.go.
	wf.addPR("acme/app", forge.PullRequest{
		Number: 1, Title: "Auth change", HeadSHA: "head-v2", MergeBase: "main-0", Mergeable: true, Labels: q,
	})
	wf.files["acme/app#1"] = []string{"security/auth.go"}
	wf.setStatus("acme/app", "head-v2", "CI", "success")

	// Case A: sec-alice approved OLD head-v1 -> ignored because dismiss_stale_approvals_on_head_change=true!
	wf.reviews["acme/app#1"] = []forge.PullReview{
		{ID: 1, User: "sec-alice", State: "APPROVED", CommitID: "head-v1", SubmittedAt: t0},
	}
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	if it, _ := st.GetOpenQueueItem(ctx, "acme/app", 1); it != nil || wf.pulls["acme/app#1"].Merged {
		t.Fatalf("stale approval on head-v1 must NOT allow enqueue/merge: item=%+v", it)
	}

	// Case B: non-owner random-dev approves CURRENT head-v2 -> fails CODEOWNERS requirement!
	wf.reviews["acme/app#1"] = append(wf.reviews["acme/app#1"], forge.PullReview{
		ID: 2, User: "random-dev", State: "APPROVED", CommitID: "head-v2", SubmittedAt: t0.Add(time.Minute),
	})
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	if it, _ := st.GetOpenQueueItem(ctx, "acme/app", 1); it != nil || wf.pulls["acme/app#1"].Merged {
		t.Fatalf("non-codeowner approval must NOT satisfy require_codeowners_approval: item=%+v", it)
	}

	// Case C: ListPullFiles fails -> fails CLOSED!
	wf.filesErr = errors.New("forge 503")
	wf.reviews["acme/app#1"] = append(wf.reviews["acme/app#1"], forge.PullReview{
		ID: 3, User: "sec-bob", State: "APPROVED", CommitID: "head-v2", SubmittedAt: t0.Add(2 * time.Minute),
	})
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	if it, _ := st.GetOpenQueueItem(ctx, "acme/app", 1); it != nil || wf.pulls["acme/app#1"].Merged {
		t.Fatalf("transient ListPullFiles error must fail closed: item=%+v", it)
	}

	// Case D: CODEOWNERS fetch error on fresh cache -> fails CLOSED!
	wf.filesErr = nil
	wf.fileContentErr = errors.New("codeowners 503")
	_ = pm.DeleteRepoOverride(ctx, "acme/app")
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	if it, _ := st.GetOpenQueueItem(ctx, "acme/app", 1); it != nil || wf.pulls["acme/app#1"].Merged {
		t.Fatalf("CODEOWNERS fetch error must fail closed: item=%+v", it)
	}

	// Case E: CODEOWNERS recovers -> sec-bob (member of @acme/security) approved current head-v2 -> merges!
	wf.fileContentErr = nil
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	if !wf.pulls["acme/app#1"].Merged {
		t.Fatal("expected PR #1 merged once @acme/security team member approved current head-v2")
	}
}

func TestWave3_Deliverable4_RedMainCircuitBreakerAndRevertPR(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.AutoPauseOnRedMain = true
	gp.AutoResumeOnGreenMain = true
	gp.RedMainWorkflows = []string{"ci.yml"}

	eng, baseFF, pm, st := newTestHarness(t, gp, nil)
	wf := newWave3FakeForge(baseFF)
	eng.forge = wf
	eng.WithForgeURLs("https://gitea.example", "https://gitea.example")

	wf.addRepo("acme/app", "main-bad")
	wf.runs["acme/app"] = []forge.ActionRun{
		{ID: 100, RunNumber: 10, Path: ".gitea/workflows/ci.yml", Event: "push", HeadBranch: "main", HeadSHA: "main-bad", Status: "completed", Conclusion: "failure"},
		{ID: 101, RunNumber: 11, Path: ".gitea/workflows/docs.yml", Event: "push", HeadBranch: "main", HeadSHA: "main-bad", Status: "completed", Conclusion: "success"},
	}

	// 1. Failing push run on main -> auto-pauses with RedMainPaused=true and emits main_ci_failed!
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	eff := pm.EffectiveLocal("acme", "app", "main")
	if !eff.Paused || !eff.RedMainPaused {
		t.Fatalf("expected repo auto-paused by red-main breaker, got paused=%v red_main=%v", eff.Paused, eff.RedMainPaused)
	}
	evts, _, err := st.ListEvents(ctx, store.EventFilter{RepoFullName: "acme/app", Kind: string(domain.QueueEventMainCIFailed), Limit: 10})
	if err != nil || len(evts) != 1 || evts[0].MessageKey != "event_msg.main_ci_failed" {
		t.Fatalf("expected 1 main_ci_failed event, got %+v err=%v", evts, err)
	}

	// 2. Newer push run on main succeeds -> auto-resumes and emits main_ci_recovered!
	wf.runs["acme/app"] = append(wf.runs["acme/app"], forge.ActionRun{
		ID: 102, RunNumber: 12, Path: ".gitea/workflows/ci.yml", Event: "push", HeadBranch: "main", HeadSHA: "main-good", Status: "completed", Conclusion: "success",
	})
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	eff = pm.EffectiveLocal("acme", "app", "main")
	if eff.Paused || eff.RedMainPaused {
		t.Fatalf("expected repo auto-resumed on green main, got paused=%v red_main=%v", eff.Paused, eff.RedMainPaused)
	}
	recEvts, _, err := st.ListEvents(ctx, store.EventFilter{RepoFullName: "acme/app", Kind: string(domain.QueueEventMainCIRecovered), Limit: 10})
	if err != nil || len(recEvts) != 1 || recEvts[0].MessageKey != "event_msg.main_ci_recovered" {
		t.Fatalf("expected 1 main_ci_recovered event, got %+v err=%v", recEvts, err)
	}

	// 3. Operator manually pauses repo -> green main MUST NEVER auto-resume it!
	if err := pm.SetRepoPaused(ctx, "acme/app", true); err != nil {
		t.Fatal(err)
	}
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	eff = pm.EffectiveLocal("acme", "app", "main")
	if !eff.Paused || eff.RedMainPaused {
		t.Fatalf("manual operator pause must NEVER be auto-resumed by green main: paused=%v red_main=%v", eff.Paused, eff.RedMainPaused)
	}
}

func TestWave3_Deliverable4_RevertPRWorkflow(t *testing.T) {
	ctx := context.Background()
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	eng, baseFF, _, st := newTestHarness(t, gp, nil)
	wf := newWave3FakeForge(baseFF)
	eng.forge = wf
	eng.WithForgeURLs("https://gitea.example", "https://gitea.example")
	wf.addRepo("acme/app", "main-bad")

	revBuilder := &fakeRevertGitBuilder{
		res: gitops.RevertCommitResult{
			RevertBranch: "revert/pr-42-deadbee",
			RevertSHA:    "cafebabe9999",
		},
	}
	eng.WithGitBuilder(revBuilder)
	res, err := eng.CreateRevertPR(ctx, "acme", "app", "deadbeef1234", 42, "broke production checkout")
	if err != nil {
		t.Fatalf("CreateRevertPR: %v", err)
	}
	if len(revBuilder.reqs) != 1 || revBuilder.reqs[0].CommitSHA != "deadbeef1234" || revBuilder.reqs[0].PRNumber != 42 {
		t.Fatalf("unexpected revert gitops request: %+v", revBuilder.reqs)
	}
	if res.RevertBranch != "revert/pr-42-deadbee" || res.RevertCommitSHA != "cafebabe9999" || res.PRNumber <= 0 || !strings.Contains(res.Title, "#42") {
		t.Fatalf("unexpected RevertPRResult: %+v", res)
	}
	revEvts, _, err := st.ListEvents(ctx, store.EventFilter{RepoFullName: "acme/app", Kind: string(domain.QueueEventRevertPRCreated), Limit: 10})
	if err != nil || len(revEvts) != 1 || revEvts[0].MessageKey != "event_msg.revert_pr_created" {
		t.Fatalf("expected 1 revert_pr_created event, got %+v err=%v", revEvts, err)
	}
}

func TestWave3_Deliverable5_PriorityAging(t *testing.T) {
	t0 := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	gp := domain.DefaultGlobalPolicy()
	gp.PriorityAgingSecPerPoint = 60 // -1 priority weight per minute waited
	eff := domain.EffectivePolicy{GlobalPolicy: gp}

	lowOld := domain.QueueItem{RepoFullName: "acme/app", PRNumber: 1, BaseBranch: "main", State: domain.StateQueued, PriorityWeight: 80, EnqueuedAt: t0}
	highFresh := domain.QueueItem{RepoFullName: "acme/app", PRNumber: 2, BaseBranch: "main", State: domain.StateQueued, PriorityWeight: 10, EnqueuedAt: t0.Add(75 * time.Minute)}
	urgentFresh := domain.QueueItem{RepoFullName: "acme/app", PRNumber: 3, BaseBranch: "main", State: domain.StateQueued, PriorityWeight: domain.PriorityUrgent, EnqueuedAt: t0.Add(75 * time.Minute)}
	manualPromote := domain.QueueItem{RepoFullName: "acme/app", PRNumber: 4, BaseBranch: "main", State: domain.StateQueued, PriorityWeight: -10, EnqueuedAt: t0.Add(75 * time.Minute)}

	now := t0.Add(80 * time.Minute) // lowOld waited 80m -> 80-80 = 0 clamped to 1!
	if got := EffectivePriorityWeight(lowOld, eff, now); got != 1 {
		t.Fatalf("expected aged low-priority item clamped to 1, got %d", got)
	}
	// Aged lowOld (eff=1) beats highFresh (eff=10 - 5 = 5)!
	strategy := SerialPoolStrategy{}
	dec := strategy.SelectNextAt(eff, []domain.QueueItem{highFresh, lowOld}, now)
	if dec.Promote == nil || dec.Promote.PRNumber != 1 {
		t.Fatalf("expected aged low-priority PR #1 to overtake fresh high-priority PR #2, got %+v", dec.Promote)
	}
	// Urgent (0) and manual promote (-10) ALWAYS stay ahead of aged normal PRs (floor=1)!
	decUrgent := strategy.SelectNextAt(eff, []domain.QueueItem{lowOld, urgentFresh}, now)
	if decUrgent.Promote == nil || decUrgent.Promote.PRNumber != 3 {
		t.Fatalf("expected urgent PR #3 to stay ahead of aged normal PR #1, got %+v", decUrgent.Promote)
	}
	decPromote := strategy.SelectNextAt(eff, []domain.QueueItem{urgentFresh, manualPromote, lowOld}, now)
	if decPromote.Promote == nil || decPromote.Promote.PRNumber != 4 {
		t.Fatalf("expected manual promote PR #4 (-10) ahead of urgent and aged PRs, got %+v", decPromote.Promote)
	}
}

func TestWave3_Deliverable5_PreemptionCapProtectsFromStarvation(t *testing.T) {
	ctx := context.Background()
	gpPre := domain.DefaultGlobalPolicy()
	gpPre.DryRun = false
	gpPre.BatchEnabled = true
	gpPre.BatchMaxSize = 3
	gpPre.BatchMinWaitSec = 0
	gpPre.PreemptOnUrgent = true
	gpPre.MaxPreemptionsPerPR = 1
	gpPre.CancelSupersededMainCI = false

	eng, ff, _, st := newTestHarness(t, gpPre, nil)
	eng.WithGitBuilder(&fakeGitBuilder{
		fn: func(_ context.Context, req gitops.BuildBatchRequest) (gitops.BuildBatchResult, error) {
			sha := fmt.Sprintf("batch-sha-%s", req.BatchBranch)
			ff.mu.Lock()
			ff.branches[req.Owner+"/"+req.Repo+":"+req.BatchBranch] = sha
			ff.mu.Unlock()
			var included []gitops.BuiltMember
			for _, it := range req.Items {
				included = append(included, gitops.BuiltMember{
					PRNumber:  it.PRNumber,
					HeadSHA:   it.HeadSHA,
					CommitSHA: fmt.Sprintf("mc-%d-%s", it.PRNumber, req.BatchBranch),
				})
			}
			return gitops.BuildBatchResult{BatchHeadSHA: sha, Included: included}, nil
		},
	})
	ff.addRepo("acme/app", "main-0")
	q := []forge.Label{{ID: 1, Name: "merge-queue"}}
	urgent := []forge.Label{{ID: 1, Name: "merge-queue"}, {ID: 2, Name: "priority/urgent"}}

	ff.addPR("acme/app", forge.PullRequest{Number: 1, HeadSHA: "h1", MergeBase: "main-0", Mergeable: true, Labels: q})
	ff.addPR("acme/app", forge.PullRequest{Number: 2, HeadSHA: "h2", MergeBase: "main-0", Mergeable: true, Labels: q})
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}

	// First urgent PR #3 arrives -> preempts [#1, #2], incrementing PreemptionCount to 1!
	ff.addPR("acme/app", forge.PullRequest{Number: 3, HeadSHA: "h3", MergeBase: "main-0", Mergeable: true, Labels: urgent})
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	it1, _ := st.GetOpenQueueItem(ctx, "acme/app", 1)
	if it1 == nil || it1.PreemptionCount != 1 {
		t.Fatalf("expected PR #1 PreemptionCount=1 after first preemption, got %+v", it1)
	}

	// Finish urgent #3 -> [#1, #2] start running in a new batch!
	nowPre := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	eng.now = func() time.Time { return nowPre }
	batches, _ := st.ListActiveBatchesByRepo(ctx, "acme/app")
	if len(batches) != 1 || !slices.Equal(batches[0].MemberPRs, []int{3}) {
		t.Fatalf("expected active urgent batch [#3], got %+v", batches)
	}
	ff.setStatus("acme/app", batches[0].BatchHeadSHA, "CI", "success")
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	// Advance past single-PR Gitea auto-detect grace window so manual-merge fallback completes #3 and promotes [#1, #2].
	nowPre = nowPre.Add(singlePRAutodetectGrace + 2*time.Second)
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	batches, _ = st.ListActiveBatchesByRepo(ctx, "acme/app")
	if len(batches) != 1 || !slices.Equal(batches[0].MemberPRs, []int{1, 2}) {
		t.Fatalf("expected [#1, #2] resumed in batch, got %+v", batches)
	}
	protectedBatchID := batches[0].ID

	// Second urgent PR #4 arrives -> MUST NOT preempt [#1, #2] because PreemptionCount == MaxPreemptionsPerPR (1)!
	ff.addPR("acme/app", forge.PullRequest{Number: 4, HeadSHA: "h4", MergeBase: "main-0", Mergeable: true, Labels: urgent})
	if err := eng.ReconcileRepo(ctx, "acme", "app"); err != nil {
		t.Fatal(err)
	}
	afterBatches, _ := st.ListActiveBatchesByRepo(ctx, "acme/app")
	if len(afterBatches) != 1 || afterBatches[0].ID != protectedBatchID {
		t.Fatalf("expected batch %s protected by max_preemptions_per_pr=1, got %+v", protectedBatchID, afterBatches)
	}
}
