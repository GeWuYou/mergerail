package handler_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/router"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/gin-gonic/gin"
)

type p1TestForge struct {
	forge.Client
	pulls map[int]forge.PullRequest
}

func (f *p1TestForge) GetCurrentUser(context.Context) (forge.User, error) {
	return forge.User{ID: 1, Login: "merge-queue-bot"}, nil
}
func (f *p1TestForge) GetPull(_ context.Context, _, _ string, number int) (forge.PullRequest, error) {
	if pr, ok := f.pulls[number]; ok {
		return pr, nil
	}
	return forge.PullRequest{}, domain.ErrNotFound
}
func (f *p1TestForge) ListLabels(context.Context, string, string) ([]forge.Label, error) {
	return []forge.Label{{ID: 1, Name: "merge-queue"}, {ID: 2, Name: "merge-queue:paused"}}, nil
}
func (f *p1TestForge) AddIssueLabels(context.Context, string, string, int, []int64) error {
	return nil
}
func (f *p1TestForge) RemoveIssueLabel(context.Context, string, string, int, int64) error {
	return nil
}
func (f *p1TestForge) GetFileContent(context.Context, string, string, string, string) ([]byte, bool, error) {
	return nil, false, nil
}

func setupP1EndpointRouter(t *testing.T) http.Handler {
	t.Helper()
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	st := sqlite.OpenTest(t)

	now := time.Now().UTC()
	future := now.Add(2 * time.Hour)
	gp := domain.DefaultGlobalPolicy()
	gp.DryRun = false
	gp.QuarantinedChecks = []domain.QuarantinedCheck{
		{Name: "unit-tests", Reason: "flaky db test", ExpiresAt: &future},
	}
	_ = st.SeedGlobalPolicy(ctx, gp)

	ff := &p1TestForge{
		pulls: map[int]forge.PullRequest{
			25: {Number: 25, State: "open", BaseBranch: "main", HeadBranch: "feat/25", HeadSHA: "sha25"},
		},
	}
	pm, err := policy.NewManager(ctx, st, ff, nil)
	if err != nil {
		t.Fatal(err)
	}
	eng := scheduler.NewEngine(st, ff, pm, nil, nil)
	srv := handler.NewServer("v1.0.0-test", "http://gitea:3000", "tok", st, pm, eng, nil)

	if _, err := st.UpsertPRStack(ctx, domain.PRStack{
		RepoFullName:   "acme/app",
		RootBaseBranch: "main",
		TipPRNumber:    12,
		MemberPRs:      []int{10, 11, 12},
		State:          "ACTIVE",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertQueueItem(ctx, domain.QueueItem{
		RepoFullName: "acme/app", PRNumber: 25, BaseBranch: "main", HeadBranch: "feat/25", HeadSHA: "sha25",
		State: domain.StateQueued, EnqueuedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	_ = st.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName:  "acme/app",
		PRNumber:      25,
		Kind:          string(domain.QueueEventCIFlakyRetried),
		HeadSHA:       "sha25",
		Message:       "Auto-retried 1 failed job(s): unit-tests",
		MessageParams: map[string]string{"jobs": "unit-tests"},
		CreatedAt:     now,
	})
	_ = st.RecordCIRunTelemetry(ctx, []domain.CIRunTelemetry{
		{RepoFullName: "acme/app", JobName: "unit-tests", HeadSHA: "s1", RunID: 1, Outcome: "passed", ObservedAt: now},
		{RepoFullName: "acme/app", JobName: "unit-tests", HeadSHA: "s2", RunID: 2, Outcome: "passed", ObservedAt: now},
		{RepoFullName: "acme/app", JobName: "unit-tests", HeadSHA: "s3", RunID: 3, Outcome: "passed", ObservedAt: now},
		{RepoFullName: "acme/app", JobName: "unit-tests", TestName: "TestFlakyAuth", HeadSHA: "s4", RunID: 4, Outcome: "retried", ObservedAt: now},
	})
	return router.New(srv, nil, httpresponse.NewWriter(slog.Default()), router.Options{})
}

func TestP1StacksHoldUnholdDequeueAndFlakyRateEndpoints(t *testing.T) {
	r := setupP1EndpointRouter(t)

	// 1. GET /api/v1/repos/acme/app/stacks
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/repos/acme/app/stacks", nil)
	req.Header.Set("Authorization", "Bearer tok")
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET stacks expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	var stacksResp generated.PRStackListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &stacksResp); err != nil || len(stacksResp.Stacks) != 1 || stacksResp.Stacks[0].TipPrNumber != 12 {
		t.Fatalf("unexpected stacks response: %+v err=%v", stacksResp, err)
	}

	// 2. POST hold, unhold, and dequeue
	for _, tc := range []struct {
		path string
		body string
	}{
		{"/api/v1/queues/acme/app/items/25/dequeue", `{"reason":"testing"}`},
		{"/api/v1/queues/acme/app/items/25/hold", ""},
		{"/api/v1/queues/acme/app/items/25/unhold", ""},
	} {
		w := httptest.NewRecorder()
		hreq := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		hreq.Header.Set("Authorization", "Bearer tok")
		if tc.body != "" {
			hreq.Header.Set("Content-Type", "application/json")
		}
		r.ServeHTTP(w, hreq)
		if w.Code != http.StatusOK {
			t.Fatalf("POST %s expected 200, got %d body=%s", tc.path, w.Code, w.Body.String())
		}
	}

	// 3. GET /api/v1/analytics/flaky-jobs returns real denominator flake_rate_pct=25%, flaky_tests, quarantined=true
	fw := httptest.NewRecorder()
	freq := httptest.NewRequest(http.MethodGet, "/api/v1/analytics/flaky-jobs?window=7d", nil)
	freq.Header.Set("Authorization", "Bearer tok")
	r.ServeHTTP(fw, freq)
	if fw.Code != http.StatusOK {
		t.Fatalf("GET flaky-jobs expected 200, got %d body=%s", fw.Code, fw.Body.String())
	}
	var flakyResp generated.FlakyJobsResponse
	if err := json.Unmarshal(fw.Body.Bytes(), &flakyResp); err != nil || len(flakyResp.Jobs) != 1 {
		t.Fatalf("unexpected flaky-jobs response: %+v err=%v", flakyResp, err)
	}
	job := flakyResp.Jobs[0]
	if job.TotalRuns == nil || *job.TotalRuns != 4 || job.FlakeRatePct == nil || *job.FlakeRatePct != 25 {
		t.Fatalf("expected total_runs=4 and flake_rate_pct=25, got total=%v rate=%v", job.TotalRuns, job.FlakeRatePct)
	}
	if job.FlakyTests == nil || len(*job.FlakyTests) != 1 || (*job.FlakyTests)[0] != "TestFlakyAuth" {
		t.Fatalf("expected flaky_tests=[TestFlakyAuth], got %v", job.FlakyTests)
	}
	if job.Quarantined == nil || !*job.Quarantined {
		t.Fatalf("expected quarantined=true, got %v", job.Quarantined)
	}
}
