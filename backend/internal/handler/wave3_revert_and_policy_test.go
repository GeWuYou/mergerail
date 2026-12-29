package handler_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/gitops"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

type wave3RevertForge struct {
	wave3CForge
	createdPRs []forge.PullRequest
}

func (f *wave3RevertForge) CreatePull(_ context.Context, owner, repo, title, body, head, base string, _ []int64) (forge.PullRequest, error) {
	pr := forge.PullRequest{
		Number:     77 + len(f.createdPRs),
		Title:      title,
		Body:       body,
		HeadBranch: head,
		BaseBranch: base,
		HTMLURL:    fmt.Sprintf("http://gitea:3000/%s/%s/pulls/%d", owner, repo, 77+len(f.createdPRs)),
	}
	f.createdPRs = append(f.createdPRs, pr)
	return pr, nil
}

type stubRevertBuilder struct {
	gitops.Builder
	err error
}

func (b *stubRevertBuilder) BuildRevertBranch(_ context.Context, req gitops.RevertCommitRequest) (gitops.RevertCommitResult, error) {
	if b.err != nil {
		return gitops.RevertCommitResult{}, b.err
	}
	branch := fmt.Sprintf("revert/%s", req.CommitSHA[:7])
	if req.PRNumber > 0 {
		branch = fmt.Sprintf("revert/pr-%d-%s", req.PRNumber, req.CommitSHA[:7])
	}
	return gitops.RevertCommitResult{
		RevertBranch: branch,
		RevertSHA:    "feedface1234",
	}, nil
}

func newWave3HandlerEnv(t *testing.T, revertErr error) (*handler.Server, *sqlite.Store, context.Context, context.Context) {
	t.Helper()
	ctx := context.Background()
	st := sqlite.OpenTest(t)

	fc := &wave3RevertForge{}
	pm, err := policy.NewManager(ctx, st, fc, nil)
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := scheduler.NewEngine(st, fc, pm, nil, logger).
		WithGitBuilder(&stubRevertBuilder{err: revertErr})
	srv := handler.NewServer("v2.0.0-test", "http://gitea:3000", "admin-secret", st, pm, eng, nil)

	adminUser, err := st.EnsureBreakGlassUser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	adminCtx := auth.WithActor(ctx, &auth.Actor{
		UserID:       adminUser.ID,
		Username:     adminUser.Username,
		Role:         auth.RoleAdmin,
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	})
	scopedCtx := auth.WithActor(ctx, &auth.Actor{
		UserID:       adminUser.ID,
		Username:     "scoped-op",
		Role:         auth.RoleOperator,
		Capabilities: auth.CapabilitiesForRole(auth.RoleOperator),
		AllowedRepos: []string{"acme/*"},
	})
	return srv, st, adminCtx, scopedCtx
}

func TestHandlerWave3PolicyDTOsRoundTrip(t *testing.T) {
	srv, _, adminCtx, _ := newWave3HandlerEnv(t, nil)

	gpResp, err := srv.GetGlobalPolicy(adminCtx, generated.GetGlobalPolicyRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	gp := generated.GlobalPolicy(gpResp.(generated.GetGlobalPolicy200JSONResponse))
	tTrue := true
	ctxName := "mergerail/custom"
	preChecks := []string{"ci/lint"}
	qChecks := []string{"ci/integration"}
	teams := map[string][]string{"@acme/core": {"alice", "bob"}}
	workflows := []string{"ci.yml"}
	aging := 120
	maxPre := 2
	gp.PrCommitStatusEnabled = &tTrue
	gp.PrCommitStatusContext = &ctxName
	gp.PreEnqueueRequiredChecks = &preChecks
	gp.QueueRequiredChecks = &qChecks
	gp.RequireCodeownersApproval = &tTrue
	gp.DismissStaleApprovalsOnHeadChange = &tTrue
	gp.CodeownersTeamMembers = &teams
	gp.AutoPauseOnRedMain = &tTrue
	gp.AutoResumeOnGreenMain = &tTrue
	gp.RedMainWorkflows = &workflows
	gp.PriorityAgingSecPerPoint = &aging
	gp.MaxPreemptionsPerPr = &maxPre

	updResp, err := srv.UpdateGlobalPolicy(adminCtx, generated.UpdateGlobalPolicyRequestObject{Body: &gp})
	if err != nil {
		t.Fatal(err)
	}
	savedGP := updResp.(generated.UpdateGlobalPolicy200JSONResponse)
	if savedGP.PrCommitStatusEnabled == nil || !*savedGP.PrCommitStatusEnabled ||
		savedGP.PrCommitStatusContext == nil || *savedGP.PrCommitStatusContext != ctxName ||
		savedGP.PriorityAgingSecPerPoint == nil || *savedGP.PriorityAgingSecPerPoint != 120 ||
		savedGP.MaxPreemptionsPerPr == nil || *savedGP.MaxPreemptionsPerPr != 2 ||
		savedGP.RequireCodeownersApproval == nil || !*savedGP.RequireCodeownersApproval ||
		savedGP.AutoPauseOnRedMain == nil || !*savedGP.AutoPauseOnRedMain {
		t.Fatalf("Wave 3 GlobalPolicy DTO round-trip mismatch: %+v", savedGP)
	}

	ovResp, err := srv.UpsertRepoOverride(adminCtx, generated.UpsertRepoOverrideRequestObject{
		Owner: "acme", Repo: "app",
		Body: &generated.RepoOverride{
			RepoFullName:                      "acme/app",
			PrCommitStatusEnabled:             &tTrue,
			PrCommitStatusContext:             &ctxName,
			PreEnqueueRequiredChecks:          &preChecks,
			QueueRequiredChecks:               &qChecks,
			RequireCodeownersApproval:         &tTrue,
			DismissStaleApprovalsOnHeadChange: &tTrue,
			CodeownersTeamMembers:             &teams,
			AutoPauseOnRedMain:                &tTrue,
			AutoResumeOnGreenMain:             &tTrue,
			RedMainWorkflows:                  &workflows,
			PriorityAgingSecPerPoint:          &aging,
			MaxPreemptionsPerPr:               &maxPre,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	savedOV := ovResp.(generated.UpsertRepoOverride200JSONResponse)
	if savedOV.PrCommitStatusEnabled == nil || !*savedOV.PrCommitStatusEnabled || savedOV.MaxPreemptionsPerPr == nil || *savedOV.MaxPreemptionsPerPr != 2 {
		t.Fatalf("Wave 3 RepoOverride DTO round-trip mismatch: %+v", savedOV)
	}
}

func TestHandlerWave3RevertPRAndMCPBackend(t *testing.T) {
	srv, st, adminCtx, scopedCtx := newWave3HandlerEnv(t, nil)

	if _, err := srv.CreateRepoRevertPR(scopedCtx, generated.CreateRepoRevertPRRequestObject{
		Owner: "other", Repo: "svc",
		Body: &generated.CreateRepoRevertRequest{CommitSha: "deadbeef1234"},
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for out-of-scope revert, got %v", err)
	}

	badResp, err := srv.CreateRepoRevertPR(scopedCtx, generated.CreateRepoRevertPRRequestObject{
		Owner: "acme", Repo: "app",
		Body: &generated.CreateRepoRevertRequest{CommitSha: "not-hex"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := badResp.(generated.CreateRepoRevertPR400JSONResponse); !ok {
		t.Fatalf("expected 400 for invalid commit_sha, got %T", badResp)
	}

	prNum := 19
	reason := "regression on main"
	okResp, err := srv.CreateRepoRevertPR(scopedCtx, generated.CreateRepoRevertPRRequestObject{
		Owner: "acme", Repo: "app",
		Body: &generated.CreateRepoRevertRequest{CommitSha: "deadbeef1234", PrNumber: &prNum, Reason: &reason},
	})
	if err != nil {
		t.Fatal(err)
	}
	created, ok := okResp.(generated.CreateRepoRevertPR201JSONResponse)
	if !ok || created.RevertBranch != "revert/pr-19-deadbee" || created.PrNumber != 77 {
		t.Fatalf("unexpected CreateRepoRevertPR 201 response: %T %+v", okResp, okResp)
	}

	logs, _, err := st.ListSecurityAudits(adminCtx, domain.SecurityAuditFilter{Action: string(domain.AuditActionRepoRevertCreated), Limit: 10})
	if err != nil || len(logs) != 1 || logs[0].SummaryKey != "audit_summary.repo_revert_created" {
		t.Fatalf("expected repo.revert_created security audit log, got %+v err=%v", logs, err)
	}

	mcpBackend := handler.NewMCPBackend(srv)
	mcpRes, err := mcpBackend.CreateRepoRevertPR(scopedCtx, "acme", "app", generated.CreateRepoRevertRequest{CommitSha: "abcdef123456"})
	if err != nil || !strings.HasPrefix(mcpRes.RevertBranch, "revert/abcdef1") {
		t.Fatalf("mcpBackend.CreateRepoRevertPR failed: res=%+v err=%v", mcpRes, err)
	}
}

func TestHandlerCreateRepoRevertPRConflictMaps409(t *testing.T) {
	srv, _, adminCtx, _ := newWave3HandlerEnv(t, fmt.Errorf("%w: revert conflict on main.go", domain.ErrMergeConflict))
	resp, err := srv.CreateRepoRevertPR(adminCtx, generated.CreateRepoRevertPRRequestObject{
		Owner: "acme", Repo: "app",
		Body: &generated.CreateRepoRevertRequest{CommitSha: "deadbeef1234"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := resp.(generated.CreateRepoRevertPR409JSONResponse); !ok {
		t.Fatalf("expected 409 conflict on merge conflict, got %T", resp)
	}
}
