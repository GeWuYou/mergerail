package handler

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/realtime"
)

// CreateRepoRevertPR creates a revert branch and Forge pull request reverting a merged commit on defaultBranch.
func (s *Server) CreateRepoRevertPR(ctx context.Context, request generated.CreateRepoRevertPRRequestObject) (generated.CreateRepoRevertPRResponseObject, error) {
	extendWriteDeadline(ctx, slowAdminWriteDeadline)
	fullName := request.Owner + "/" + request.Repo
	actor, err := s.authorizeRepo(ctx, auth.CapQueuesOperate, fullName)
	if err != nil {
		return nil, err
	}
	ctx = requestContext(ctx)
	if request.Body == nil || strings.TrimSpace(request.Body.CommitSha) == "" {
		return generated.CreateRepoRevertPR400JSONResponse(buildErrorResponse(ctx, "invalid_request", "commit_sha is required")), nil
	}
	prNumber := 0
	if request.Body.PrNumber != nil {
		prNumber = *request.Body.PrNumber
	}
	reason := ""
	if request.Body.Reason != nil {
		reason = strings.TrimSpace(*request.Body.Reason)
	}
	res, err := s.engine.CreateRevertPR(ctx, request.Owner, request.Repo, request.Body.CommitSha, prNumber, reason)
	if err != nil {
		switch {
		case isErr(err, domain.ErrInvalidPolicy):
			httpresponse.RecordRejection(ctx, "invalid_request", err)
			return generated.CreateRepoRevertPR400JSONResponse(buildErrorResponse(ctx, "invalid_request", err.Error())), nil
		case isErr(err, domain.ErrMergeConflict):
			httpresponse.RecordRejection(ctx, "revert_conflict", err)
			return generated.CreateRepoRevertPR409JSONResponse(buildErrorResponse(ctx, "revert_conflict", err.Error())), nil
		default:
			return nil, err
		}
	}
	short := res.RevertedSHA
	if len(short) > 7 {
		short = short[:7]
	}
	s.recordSecurityAudit(ctx, actor, domain.SecurityAuditLog{
		Category:      domain.AuditCategoryRepo,
		Action:        domain.AuditActionRepoRevertCreated,
		TargetType:    "repo",
		TargetID:      fullName,
		Summary:       fmt.Sprintf("Created revert PR #%d for %s commit %s", res.PRNumber, fullName, short),
		SummaryKey:    "audit_summary.repo_revert_created",
		SummaryParams: map[string]string{"repo": fullName, "sha": short, "pr": strconv.Itoa(res.PRNumber)},
		MetadataJSON: auth.MarshalAuditMetadata(map[string]any{
			"repo":          fullName,
			"reverted_sha":  res.RevertedSHA,
			"revert_branch": res.RevertBranch,
			"pr_number":     res.PRNumber,
		}),
	})
	if s.realtime != nil {
		s.realtime.Publish(realtime.TopicEvents, realtime.TopicQueues)
	}
	return generated.CreateRepoRevertPR201JSONResponse{
		RepoFullName:    res.RepoFullName,
		BaseBranch:      res.BaseBranch,
		RevertedSha:     res.RevertedSHA,
		RevertBranch:    res.RevertBranch,
		RevertCommitSha: res.RevertCommitSHA,
		PrNumber:        res.PRNumber,
		PrURL:           res.PRURL,
		Title:           res.Title,
	}, nil
}
