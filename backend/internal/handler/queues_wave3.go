package handler

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/diagnostics"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
)

// ListRepoOpenPulls lists currently open pull requests for a repository with queue enrollment status.
func (s *Server) ListRepoOpenPulls(
	ctx context.Context,
	request generated.ListRepoOpenPullsRequestObject,
) (generated.ListRepoOpenPullsResponseObject, error) {
	fullName := forge.JoinRepoPath(request.Owner, request.Repo)
	if _, err := s.authorizeRepo(ctx, auth.CapQueuesRead, fullName); err != nil {
		return nil, err
	}
	ctx = requestContext(ctx)
	pulls, err := s.engine.ListOpenPulls(ctx, request.Owner, request.Repo)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return generated.ListRepoOpenPulls404JSONResponse(buildErrorResponse(ctx, "not_found", "repository not found")), nil
		}
		return nil, err
	}
	queuedSet := make(map[int]struct{})
	if openItems, qErr := s.store.ListOpenQueueItemsByRepo(ctx, fullName); qErr == nil {
		for _, it := range openItems {
			queuedSet[it.PRNumber] = struct{}{}
		}
	}
	out := make([]generated.RepoOpenPull, 0, len(pulls))
	for _, pr := range pulls {
		if pr.Merged || (pr.State != "" && !strings.EqualFold(pr.State, "open")) {
			continue
		}
		_, alreadyQueued := queuedSet[pr.Number]
		out = append(out, generated.RepoOpenPull{
			PrNumber:      pr.Number,
			Title:         pr.Title,
			Author:        strPtrOrNil(pr.Author),
			HeadBranch:    pr.HeadBranch,
			BaseBranch:    pr.BaseBranch,
			HeadSha:       pr.HeadSHA,
			HTMLURL:       strPtrOrNil(s.rewritePublicURL(pr.HTMLURL)),
			Draft:         pr.Draft,
			AlreadyQueued: alreadyQueued,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PrNumber > out[j].PrNumber })
	return generated.ListRepoOpenPulls200JSONResponse{
		RepoFullName: fullName,
		Pulls:        out,
	}, nil
}

// EnqueuePullRequest manually enrolls an open pull request into the repository merge queue.
func (s *Server) EnqueuePullRequest(
	ctx context.Context,
	request generated.EnqueuePullRequestRequestObject,
) (generated.EnqueuePullRequestResponseObject, error) {
	fullName := forge.JoinRepoPath(request.Owner, request.Repo)
	if _, err := s.authorizeRepo(ctx, auth.CapQueuesOperate, fullName); err != nil {
		return nil, err
	}
	ctx = requestContext(ctx)
	if existing, err := s.store.GetOpenQueueItem(ctx, fullName, request.Pr); err == nil && existing != nil {
		reqID := diagnostics.RequestID(ctx)
		httpresponse.RecordRejection(ctx, "already_queued", domain.ErrAlreadyQueued)
		return generated.EnqueuePullRequest409JSONResponse{
			Code:      "already_queued",
			Message:   "pull request is already in the merge queue",
			RequestID: strPtrOrNil(reqID),
		}, nil
	}
	if err := s.engine.ManualEnqueue(ctx, request.Owner, request.Repo, request.Pr); err != nil {
		reqID := diagnostics.RequestID(ctx)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			httpresponse.RecordRejection(ctx, "not_found", err)
			return generated.EnqueuePullRequest404JSONResponse{
				Code:      "not_found",
				Message:   "pull request or repository not found",
				RequestID: strPtrOrNil(reqID),
			}, nil
		case errors.Is(err, domain.ErrPRNotOpen):
			httpresponse.RecordRejection(ctx, "pr_not_open", err)
			return generated.EnqueuePullRequest409JSONResponse{
				Code:      "pr_not_open",
				Message:   "pull request is not open",
				RequestID: strPtrOrNil(reqID),
			}, nil
		default:
			return nil, err
		}
	}
	return generated.EnqueuePullRequest200JSONResponse{
		Ok:      true,
		Message: fmt.Sprintf("Enqueued PR #%d into %s", request.Pr, fullName),
	}, nil
}

// SetPullRequestPriority updates a queued pull request's scheduling priority weight or tier.
func (s *Server) SetPullRequestPriority(
	ctx context.Context,
	request generated.SetPullRequestPriorityRequestObject,
) (generated.SetPullRequestPriorityResponseObject, error) {
	fullName := forge.JoinRepoPath(request.Owner, request.Repo)
	if _, err := s.authorizeRepo(ctx, auth.CapQueuesOperate, fullName); err != nil {
		return nil, err
	}
	ctx = requestContext(ctx)
	var weight *int
	tier := ""
	if request.Body != nil {
		weight = request.Body.Weight
		if request.Body.Tier != nil {
			tier = string(*request.Body.Tier)
		}
	}
	if err := s.engine.ManualSetPriorityWeight(ctx, request.Owner, request.Repo, request.Pr, weight, tier); err != nil {
		reqID := diagnostics.RequestID(ctx)
		switch {
		case errors.Is(err, domain.ErrInvalidPolicy):
			httpresponse.RecordRejection(ctx, "invalid_request", err)
			return generated.SetPullRequestPriority400JSONResponse{
				Code:      "invalid_request",
				Message:   err.Error(),
				RequestID: strPtrOrNil(reqID),
			}, nil
		case errors.Is(err, domain.ErrNotFound):
			httpresponse.RecordRejection(ctx, "not_found", err)
			return generated.SetPullRequestPriority404JSONResponse{
				Code:      "not_found",
				Message:   "queued pull request not found",
				RequestID: strPtrOrNil(reqID),
			}, nil
		default:
			return nil, err
		}
	}
	return generated.SetPullRequestPriority200JSONResponse{
		Ok:      true,
		Message: fmt.Sprintf("Updated scheduling priority for PR #%d in %s", request.Pr, fullName),
	}, nil
}
