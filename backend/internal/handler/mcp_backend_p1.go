package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func (b *mcpBackend) HoldPR(ctx context.Context, owner, repo string, pr int) (generated.ActionResult, error) {
	resp, err := b.srv.HoldQueueItem(ctx, generated.HoldQueueItemRequestObject{Owner: owner, Repo: repo, Pr: pr})
	if err != nil {
		return generated.ActionResult{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.HoldQueueItem200JSONResponse:
		return generated.ActionResult(typed), nil
	case generated.HoldQueueItem404JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusNotFound, Code: typed.Code, Message: typed.Message}
	case generated.HoldQueueItem409JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusConflict, Code: typed.Code, Message: typed.Message}
	default:
		return generated.ActionResult{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) UnholdPR(ctx context.Context, owner, repo string, pr int) (generated.ActionResult, error) {
	resp, err := b.srv.UnholdQueueItem(ctx, generated.UnholdQueueItemRequestObject{Owner: owner, Repo: repo, Pr: pr})
	if err != nil {
		return generated.ActionResult{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.UnholdQueueItem200JSONResponse:
		return generated.ActionResult(typed), nil
	case generated.UnholdQueueItem404JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusNotFound, Code: typed.Code, Message: typed.Message}
	case generated.UnholdQueueItem409JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusConflict, Code: typed.Code, Message: typed.Message}
	default:
		return generated.ActionResult{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) DequeuePR(ctx context.Context, owner, repo string, pr int, reason string) (generated.ActionResult, error) {
	var body *generated.DequeueRequest
	if r := strings.TrimSpace(reason); r != "" {
		body = &generated.DequeueRequest{Reason: &r}
	}
	resp, err := b.srv.DequeueQueueItem(ctx, generated.DequeueQueueItemRequestObject{Owner: owner, Repo: repo, Pr: pr, Body: body})
	if err != nil {
		return generated.ActionResult{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.DequeueQueueItem200JSONResponse:
		return generated.ActionResult(typed), nil
	case generated.DequeueQueueItem404JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusNotFound, Code: typed.Code, Message: typed.Message}
	case generated.DequeueQueueItem409JSONResponse:
		return generated.ActionResult{}, &railclient.APIError{StatusCode: http.StatusConflict, Code: typed.Code, Message: typed.Message}
	default:
		return generated.ActionResult{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) ListRepoStacks(ctx context.Context, owner, repo string) (generated.PRStackListResponse, error) {
	resp, err := b.srv.ListRepoStacks(ctx, generated.ListRepoStacksRequestObject{Owner: owner, Repo: repo})
	if err != nil {
		return generated.PRStackListResponse{}, formatMCPBackendErr(err)
	}
	typed, ok := resp.(generated.ListRepoStacks200JSONResponse)
	if !ok {
		return generated.PRStackListResponse{}, fmt.Errorf("unexpected response type %T", resp)
	}
	return generated.PRStackListResponse(typed), nil
}

func (b *mcpBackend) WaitBatch(
	ctx context.Context,
	owner, repo string,
	opts railclient.WaitBatchOptions,
) (railclient.WaitBatchResult, error) {
	if _, err := b.srv.authorize(ctx, auth.CapQueuesRead); err != nil {
		return railclient.WaitBatchResult{}, formatMCPBackendErr(err)
	}
	return railclient.WaitBatchWithSignals(ctx, inProcessWaitReader{b: b}, owner, repo, opts, b.subscribeQueueWakeups)
}
