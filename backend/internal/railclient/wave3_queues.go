package railclient

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/GeWuYou/mergerail/internal/api/generated"
)

// ListRepoOpenPulls lists open pull requests from the forge for manual queue enrollment.
func (c *Client) ListRepoOpenPulls(ctx context.Context, owner, repo string) (generated.RepoOpenPullsResponse, error) {
	var out generated.RepoOpenPullsResponse
	p := fmt.Sprintf("/api/v1/repos/%s/%s/open-pulls", url.PathEscape(owner), url.PathEscape(repo))
	err := c.doJSON(ctx, http.MethodGet, p, nil, &out)
	return out, err
}

// EnqueuePR manually enrolls an open pull request into a repository's merge queue.
func (c *Client) EnqueuePR(ctx context.Context, owner, repo string, pr int) (generated.ActionResult, error) {
	var out generated.ActionResult
	p := fmt.Sprintf("/api/v1/repos/%s/%s/pulls/%d/enqueue", url.PathEscape(owner), url.PathEscape(repo), pr)
	err := c.doJSON(ctx, http.MethodPost, p, nil, &out)
	return out, err
}

// SetPRPriority adjusts the scheduling priority weight or tier of a queued pull request.
func (c *Client) SetPRPriority(ctx context.Context, owner, repo string, pr int, req generated.SetPriorityRequest) (generated.ActionResult, error) {
	var out generated.ActionResult
	p := fmt.Sprintf("/api/v1/repos/%s/%s/pulls/%d/priority", url.PathEscape(owner), url.PathEscape(repo), pr)
	err := c.doJSON(ctx, http.MethodPatch, p, req, &out)
	return out, err
}
