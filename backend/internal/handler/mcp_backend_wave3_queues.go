package handler

import (
	"context"
	"fmt"
	"net/http"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func (b *mcpBackend) ListRepoOpenPulls(ctx context.Context, owner, repo string) (generated.RepoOpenPullsResponse, error) {
	resp, err := b.srv.ListRepoOpenPulls(ctx, generated.ListRepoOpenPullsRequestObject{Owner: owner, Repo: repo})
	if err != nil {
		return generated.RepoOpenPullsResponse{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.ListRepoOpenPulls200JSONResponse:
		return generated.RepoOpenPullsResponse(typed), nil
	case generated.ListRepoOpenPulls404JSONResponse:
		return generated.RepoOpenPullsResponse{}, &railclient.APIError{StatusCode: http.StatusNotFound, Code: typed.Code, Message: typed.Message}
	default:
		return generated.RepoOpenPullsResponse{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) EnqueuePR(ctx context.Context, owner, repo string, pr int) (generated.ActionResult, error) {
	resp, err := b.srv.EnqueuePullRequest(ctx, generated.EnqueuePullRequestRequestObject{Owner: owner, Repo: repo, Pr: pr})
	if err != nil {
		return generated.ActionResult{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.EnqueuePullRequest200JSONResponse:
		return generated.ActionResult(typed), nil
	case generated.EnqueuePullRequest404JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusNotFound, Code: typed.Code, Message: typed.Message}
	case generated.EnqueuePullRequest409JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusConflict, Code: typed.Code, Message: typed.Message}
	default:
		return generated.ActionResult{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) SetPRPriority(ctx context.Context, owner, repo string, pr int, req generated.SetPriorityRequest) (generated.ActionResult, error) {
	body := req
	resp, err := b.srv.SetPullRequestPriority(ctx, generated.SetPullRequestPriorityRequestObject{Owner: owner, Repo: repo, Pr: pr, Body: &body})
	if err != nil {
		return generated.ActionResult{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.SetPullRequestPriority200JSONResponse:
		return generated.ActionResult(typed), nil
	case generated.SetPullRequestPriority400JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusBadRequest, Code: typed.Code, Message: typed.Message}
	case generated.SetPullRequestPriority404JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusNotFound, Code: typed.Code, Message: typed.Message}
	default:
		return generated.ActionResult{}, fmt.Errorf("unexpected response type %T", resp)
	}
}
