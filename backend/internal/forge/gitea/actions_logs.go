package gitea

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

const (
	maxActionJobLogTotalReadBytes = forge.MaxActionJobLogTotalReadBytes
	maxActionJobLogReadBytes      = forge.MaxActionJobLogReadBytes
	maxActionJobLogLines          = 40
	maxActionJobLogBytes          = 3072
)

var _ forge.ActionJobDiagnostics = (*Client)(nil)

// RerunFailedActionJobs triggers a rerun of only failed jobs in a completed Gitea Actions workflow run.
func (c *Client) RerunFailedActionJobs(ctx context.Context, owner, repo string, runID int64) error {
	p := fmt.Sprintf("/repos/%s/%s/actions/runs/%d/rerun-failed-jobs", url.PathEscape(owner), url.PathEscape(repo), runID)
	_, _, err := c.doRaw(ctx, http.MethodPost, p, nil, nil)
	return err
}

// GetActionJobLog fetches a bounded, ANSI-stripped, secret-redacted log tail for a Gitea Actions job.
func (c *Client) GetActionJobLog(ctx context.Context, owner, repo string, jobID int64) (string, error) {
	p := fmt.Sprintf("/repos/%s/%s/actions/jobs/%d/logs", url.PathEscape(owner), url.PathEscape(repo), jobID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+p, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "token "+c.token)
	req.Header.Set("Accept", "text/plain, */*")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("gitea GET %s: %w", p, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := readBoundedLogTail(resp.Body, maxActionJobLogTotalReadBytes, maxActionJobLogReadBytes)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(raw, resp.Status)
		if resp.StatusCode == http.StatusNotFound {
			return "", fmt.Errorf("%w: %s", domain.ErrNotFound, msg)
		}
		return "", fmt.Errorf("gitea GET %s returned %d: %s", p, resp.StatusCode, msg)
	}
	return sanitizeActionJobLogTail(string(raw)), nil
}

func readBoundedLogTail(r io.Reader, maxTotal, maxTail int) ([]byte, error) {
	return forge.ReadBoundedLogTail(r, maxTotal, maxTail)
}

func sanitizeActionJobLogTail(raw string) string {
	return forge.SanitizeActionJobLogTail(raw)
}
