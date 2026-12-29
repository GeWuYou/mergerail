package handler_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

type wave3RichForge struct {
	stubForge
	openPulls      []forge.PullRequest
	pullsByNum     map[int]forge.PullRequest
	actionRuns     []forge.ActionRun
	jobsByRunID    map[int64][]forge.ActionJob
	combinedStatus forge.CombinedStatus
	addedLabels    map[int][]int64
}

func (f *wave3RichForge) ListOpenPulls(_ context.Context, _, _ string) ([]forge.PullRequest, error) {
	return f.openPulls, nil
}

func (f *wave3RichForge) GetPull(_ context.Context, _, _ string, n int) (forge.PullRequest, error) {
	if pr, ok := f.pullsByNum[n]; ok {
		return pr, nil
	}
	return forge.PullRequest{}, domain.ErrNotFound
}

func (f *wave3RichForge) ListActionRuns(_ context.Context, _, _ string, _ int) ([]forge.ActionRun, error) {
	return f.actionRuns, nil
}

func (f *wave3RichForge) ListActionRunJobs(_ context.Context, _, _ string, runID int64) ([]forge.ActionJob, error) {
	return f.jobsByRunID[runID], nil
}

func (f *wave3RichForge) GetCombinedStatus(_ context.Context, _, _, _ string) (forge.CombinedStatus, error) {
	return f.combinedStatus, nil
}

func (f *wave3RichForge) ListBranchProtections(_ context.Context, _, _ string) ([]forge.BranchProtection, error) {
	return nil, nil
}

func (f *wave3RichForge) AddIssueLabels(_ context.Context, _, _ string, index int, labelIDs []int64) error {
	if f.addedLabels == nil {
		f.addedLabels = map[int][]int64{}
	}
	f.addedLabels[index] = append(f.addedLabels[index], labelIDs...)
	return nil
}

func newWave3RichForge(now time.Time) *wave3RichForge {
	return &wave3RichForge{
		openPulls: []forge.PullRequest{
			{Number: 101, State: "open", Title: "Already queued PR", Author: "alice", HeadBranch: "feat/a", BaseBranch: "main", HeadSHA: "sha101", HTMLURL: "http://gitea:3000/acme/web/pulls/101"},
			{Number: 102, State: "open", Title: "Ready to enqueue PR", Author: "bob", HeadBranch: "feat/b", BaseBranch: "main", HeadSHA: "sha102", HTMLURL: "http://gitea:3000/acme/web/pulls/102"},
		},
		pullsByNum: map[int]forge.PullRequest{
			101: {Number: 101, State: "open", Title: "Already queued PR", Author: "alice", HeadBranch: "feat/a", BaseBranch: "main", HeadSHA: "sha101"},
			102: {Number: 102, State: "open", Title: "Ready to enqueue PR", Author: "bob", HeadBranch: "feat/b", BaseBranch: "main", HeadSHA: "sha102"},
			103: {Number: 103, State: "closed", Title: "Closed PR", Merged: true},
		},
		actionRuns: []forge.ActionRun{
			{ID: 700, Path: ".gitea/workflows/ci.yml", Event: "pull_request", Status: "in_progress", HeadSHA: "sha101", HTMLURL: "http://gitea:3000/acme/web/actions/runs/700"},
		},
		jobsByRunID: map[int64][]forge.ActionJob{
			700: {
				{ID: 1, Name: "unit-tests", Status: "completed", Conclusion: "success", HTMLURL: "http://gitea:3000/acme/web/actions/runs/700/jobs/1", RunnerName: "runner-01", StartedAt: now.Add(-2 * time.Minute), CompletedAt: now.Add(-1 * time.Minute)},
				{ID: 2, Name: "e2e-flaky", Status: "completed", Conclusion: "failure", HTMLURL: "http://gitea:3000/acme/web/actions/runs/700/jobs/2", RunnerName: "runner-02", StartedAt: now.Add(-3 * time.Minute), CompletedAt: now.Add(-30 * time.Second)},
				{ID: 3, Name: "lint", Status: "in_progress", HTMLURL: "http://gitea:3000/acme/web/actions/runs/700/jobs/3", RunnerName: "runner-03", StartedAt: now.Add(-20 * time.Second)},
			},
		},
		combinedStatus: forge.CombinedStatus{
			State: "pending",
			Statuses: []forge.CommitStatus{
				{Context: "security/scan", Status: "success", TargetURL: "http://gitea:3000/acme/web/statuses/sec"},
				{Context: "unit-tests", Status: "success", TargetURL: "http://gitea:3000/acme/web/actions/runs/700/jobs/1"},
			},
		},
	}
}

func TestWave3CheckRunsMatrixEnqueuePriorityAndRedMainURL(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	now := time.Now().UTC()
	future := now.Add(24 * time.Hour)
	fc := newWave3RichForge(now)

	pm, err := policy.NewManager(ctx, st, fc, nil)
	if err != nil {
		t.Fatalf("policy manager: %v", err)
	}
	gp := pm.Global()
	gp.DryRun = false
	gp.QuarantinedChecks = []domain.QuarantinedCheck{
		{Name: "e2e-*", Reason: "flaky test", ExpiresAt: &future},
	}
	if _, err := pm.UpdateGlobal(ctx, gp); err != nil {
		t.Fatalf("UpdateGlobal: %v", err)
	}
	if err := pm.SetRepoRedMainPaused(ctx, "acme/web", true, "deadbeef1234"); err != nil {
		t.Fatalf("SetRepoRedMainPaused: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := scheduler.NewEngine(st, fc, pm, nil, logger)
	srv := handler.NewServer("test", "http://gitea:3000", "admin-secret", st, pm, eng, nil)

	itemID, err := businessid.New()
	if err != nil {
		t.Fatalf("businessid.New: %v", err)
	}
	eval, err := scheduler.EvaluateChecks(ctx, fc, "acme", "web", "main", "sha101", now.Add(-5*time.Minute), pm.EffectiveLocal("acme", "web", "main"), now)
	if err != nil {
		t.Fatalf("EvaluateChecks: %v", err)
	}
	if len(eval.CheckRuns) != 4 {
		t.Fatalf("expected 4 deduplicated check runs from EvaluateChecks, got %+v", eval.CheckRuns)
	}

	item := domain.QueueItem{
		ID:             itemID,
		RepoFullName:   "acme/web",
		PRNumber:       101,
		BaseBranch:     "main",
		HeadBranch:     "feat/a",
		HeadSHA:        "sha101",
		BaseSHA:        "base1",
		Title:          "Already queued PR",
		Author:         "alice",
		State:          domain.StateWaitingCI,
		PriorityWeight: 50,
		EnqueuedAt:     now.Add(-5 * time.Minute),
		StateEnteredAt: now.Add(-4 * time.Minute),
		UpdatedAt:      now,
		CIObservation: domain.CIObservation{
			HeadSHA:    "sha101",
			BaseSHA:    "base1",
			Reason:     "checks_running",
			Summary:    "2/3 checks completed",
			ObservedAt: now,
			CheckRuns:  eval.CheckRuns,
			FailedJobs: []domain.FailedJobSummary{
				{ID: 2, Name: "e2e-flaky", Conclusion: "failure", URL: "http://gitea:3000/acme/web/actions/runs/700/jobs/2"},
			},
		},
	}
	if _, err := st.UpsertQueueItem(ctx, item); err != nil {
		t.Fatalf("UpsertQueueItem: %v", err)
	}

	adminCtx := auth.WithActor(ctx, &auth.Actor{
		Username:     "admin",
		Role:         auth.RoleAdmin,
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	})

	assertWave3CheckRunsAndRedMain(adminCtx, t, srv)
	assertWave3OpenPullsEnqueueAndPriority(ctx, adminCtx, t, st, srv)
}

func assertWave3CheckRunsAndRedMain(adminCtx context.Context, t *testing.T, srv *handler.Server) {
	t.Helper()
	diagResp, err := srv.GetQueueItemDiagnostics(adminCtx, generated.GetQueueItemDiagnosticsRequestObject{
		Owner: "acme", Repo: "web", Pr: 101,
	})
	if err != nil {
		t.Fatalf("GetQueueItemDiagnostics: %v", err)
	}
	diag := diagResp.(generated.GetQueueItemDiagnostics200JSONResponse)
	if diag.CheckRuns == nil || len(*diag.CheckRuns) != 4 {
		t.Fatalf("expected 4 deduplicated check_runs, got %+v", diag.CheckRuns)
	}
	runs := *diag.CheckRuns
	if runs[0].Name != "e2e-flaky" || runs[0].Quarantined == nil || !*runs[0].Quarantined {
		t.Fatalf("expected failed quarantined check first, got %+v", runs[0])
	}
	if runs[1].Name != "lint" || runs[1].Status != "in_progress" {
		t.Fatalf("expected running check second, got %+v", runs[1])
	}

	qResp, err := srv.GetRepoQueue(adminCtx, generated.GetRepoQueueRequestObject{Owner: "acme", Repo: "web"})
	if err != nil {
		t.Fatalf("GetRepoQueue: %v", err)
	}
	qv := qResp.(generated.GetRepoQueue200JSONResponse)
	if qv.RedMainFailedSha == nil || *qv.RedMainFailedSha != "deadbeef1234" {
		t.Fatalf("expected red_main_failed_sha=deadbeef1234, got %+v", qv.RedMainFailedSha)
	}
	if qv.RedMainFailedURL == nil || *qv.RedMainFailedURL != "http://gitea:3000/acme/web/commit/deadbeef1234" {
		t.Fatalf("unexpected red_main_failed_url: %+v", qv.RedMainFailedURL)
	}
}

func assertWave3OpenPullsEnqueueAndPriority(ctx, adminCtx context.Context, t *testing.T, st *sqlite.Store, srv *handler.Server) {
	t.Helper()
	openResp, err := srv.ListRepoOpenPulls(adminCtx, generated.ListRepoOpenPullsRequestObject{Owner: "acme", Repo: "web"})
	if err != nil {
		t.Fatalf("ListRepoOpenPulls: %v", err)
	}
	openPulls := openResp.(generated.ListRepoOpenPulls200JSONResponse)
	if len(openPulls.Pulls) != 2 || openPulls.Pulls[0].PrNumber != 102 || openPulls.Pulls[0].AlreadyQueued || !openPulls.Pulls[1].AlreadyQueued {
		t.Fatalf("unexpected open pulls response: %+v", openPulls.Pulls)
	}

	enqConflict, err := srv.EnqueuePullRequest(adminCtx, generated.EnqueuePullRequestRequestObject{Owner: "acme", Repo: "web", Pr: 101})
	if err != nil {
		t.Fatalf("EnqueuePullRequest 101: %v", err)
	}
	if _, ok := enqConflict.(generated.EnqueuePullRequest409JSONResponse); !ok {
		t.Fatalf("expected 409 for already queued PR, got %T", enqConflict)
	}
	enqOK, err := srv.EnqueuePullRequest(adminCtx, generated.EnqueuePullRequestRequestObject{Owner: "acme", Repo: "web", Pr: 102})
	if err != nil {
		t.Fatalf("EnqueuePullRequest 102: %v", err)
	}
	if _, ok := enqOK.(generated.EnqueuePullRequest200JSONResponse); !ok {
		t.Fatalf("expected 200 for PR 102, got %T", enqOK)
	}
	enqClosed, err := srv.EnqueuePullRequest(adminCtx, generated.EnqueuePullRequestRequestObject{Owner: "acme", Repo: "web", Pr: 103})
	if err != nil {
		t.Fatalf("EnqueuePullRequest 103: %v", err)
	}
	if _, ok := enqClosed.(generated.EnqueuePullRequest409JSONResponse); !ok {
		t.Fatalf("expected 409 for closed PR 103, got %T", enqClosed)
	}

	weight := 5
	prioOK, err := srv.SetPullRequestPriority(adminCtx, generated.SetPullRequestPriorityRequestObject{
		Owner: "acme", Repo: "web", Pr: 101,
		Body: &generated.SetPriorityRequest{Weight: &weight},
	})
	if err != nil {
		t.Fatalf("SetPullRequestPriority: %v", err)
	}
	if _, ok := prioOK.(generated.SetPullRequestPriority200JSONResponse); !ok {
		t.Fatalf("expected 200, got %T", prioOK)
	}
	updated, err := st.GetOpenQueueItem(ctx, "acme/web", 101)
	if err != nil || updated == nil || updated.PriorityWeight != 5 || updated.PriorityLabel != "priority/high" {
		t.Fatalf("expected updated weight=5 priority/high, got %+v err=%v", updated, err)
	}
	badWeight := 1500
	prioBad, err := srv.SetPullRequestPriority(adminCtx, generated.SetPullRequestPriorityRequestObject{
		Owner: "acme", Repo: "web", Pr: 101,
		Body: &generated.SetPriorityRequest{Weight: &badWeight},
	})
	if err != nil {
		t.Fatalf("SetPullRequestPriority bad weight: %v", err)
	}
	if _, ok := prioBad.(generated.SetPullRequestPriority400JSONResponse); !ok {
		t.Fatalf("expected 400 for out-of-range weight, got %T", prioBad)
	}
}
