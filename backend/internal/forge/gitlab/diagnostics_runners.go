package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

var (
	_ forge.ActionJobDiagnostics = (*Client)(nil)
	_ forge.RunnerInspector      = (*Client)(nil)
	_ forge.PullBaseUpdater      = (*Client)(nil)
)

// RerunFailedActionJobs retries only failed jobs in a GitLab pipeline, falling back to pipeline retry.
func (c *Client) RerunFailedActionJobs(ctx context.Context, owner, repo string, runID int64) error {
	jobs, err := c.ListActionRunJobs(ctx, owner, repo, runID)
	if err != nil {
		return c.RerunActionRun(ctx, owner, repo, runID)
	}
	retried := 0
	for _, j := range jobs {
		if j.ID <= 0 {
			continue
		}
		if strings.EqualFold(j.Conclusion, "failure") || strings.EqualFold(j.Conclusion, "cancelled") {
			p := fmt.Sprintf("/projects/%s/jobs/%d/retry", projectID(owner, repo), j.ID)
			if _, _, rErr := c.doRaw(ctx, http.MethodPost, p, nil, nil); rErr != nil {
				return rErr
			}
			retried++
		}
	}
	if retried == 0 {
		return c.RerunActionRun(ctx, owner, repo, runID)
	}
	return nil
}

// GetActionJobLog fetches a bounded, ANSI-stripped, secret-redacted job trace tail for a GitLab CI job.
func (c *Client) GetActionJobLog(ctx context.Context, owner, repo string, jobID int64) (string, error) {
	p := fmt.Sprintf("/projects/%s/jobs/%d/trace", projectID(owner, repo), jobID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+p, nil)
	if err != nil {
		return "", err
	}
	if c.token != "" {
		req.Header.Set("PRIVATE-TOKEN", c.token)
	}
	req.Header.Set("Accept", "text/plain, */*")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", classifyTransportError("gitlab", http.MethodGet, p, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := forge.ReadBoundedLogTail(resp.Body, forge.MaxActionJobLogTotalReadBytes, forge.MaxActionJobLogReadBytes)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(raw, resp.Status)
		return "", classifyHTTPError("gitlab", http.MethodGet, p, resp.StatusCode, resp.Header, msg)
	}
	return forge.SanitizeActionJobLogTail(string(raw)), nil
}

type apiGitLabRunner struct {
	ID          int64    `json:"id"`
	Description string   `json:"description"`
	Name        string   `json:"name"`
	Status      string   `json:"status"`
	Online      bool     `json:"online"`
	Active      bool     `json:"active"`
	Paused      bool     `json:"paused"`
	TagList     []string `json:"tag_list"`
	Version     string   `json:"version"`
	ContactedAt string   `json:"contacted_at"`
}

// ListAdminRunners returns all instance-level runners visible to GitLab admins.
func (c *Client) ListAdminRunners(ctx context.Context) ([]forge.ActionRunner, error) {
	return c.listRunners(ctx, "/runners/all?per_page=100", "admin")
}

// ListOrgRunners returns runners registered to a GitLab group (including nested subgroups).
func (c *Client) ListOrgRunners(ctx context.Context, org string) ([]forge.ActionRunner, error) {
	p := fmt.Sprintf("/groups/%s/runners?per_page=100", url.PathEscape(strings.Trim(strings.TrimSpace(org), "/")))
	return c.listRunners(ctx, p, "org")
}

// ListRepoRunners returns runners registered to a GitLab project.
func (c *Client) ListRepoRunners(ctx context.Context, owner, repo string) ([]forge.ActionRunner, error) {
	p := fmt.Sprintf("/projects/%s/runners?per_page=100", projectID(owner, repo))
	return c.listRunners(ctx, p, "repo")
}

func (c *Client) listRunners(ctx context.Context, path, scope string) ([]forge.ActionRunner, error) {
	var raw []apiGitLabRunner
	status, msg, err := c.doRaw(ctx, http.MethodGet, path, nil, &raw)
	if err != nil {
		if status == http.StatusNotFound {
			return nil, nil
		}
		if status == http.StatusForbidden {
			return nil, fmt.Errorf("%w: %s", domain.ErrPermissionDenied, msg)
		}
		return nil, err
	}
	out := make([]forge.ActionRunner, 0, len(raw))
	for _, r := range raw {
		st := strings.ToLower(strings.TrimSpace(r.Status))
		online := r.Online || st == "online" || st == "active"
		if st == "" {
			if online {
				st = "online"
			} else {
				st = "offline"
			}
		}
		out = append(out, forge.ActionRunner{
			ID:         r.ID,
			Name:       firstNonEmpty(r.Description, r.Name),
			Scope:      scope,
			Labels:     append([]string(nil), r.TagList...),
			Status:     st,
			Online:     online && !r.Paused,
			Version:    strings.TrimSpace(r.Version),
			LastOnline: parseOptionalRFC3339(r.ContactedAt),
		})
	}
	return out, nil
}

// ListAdminJobs returns nil on GitLab (jobs are inspected per-project).
func (c *Client) ListAdminJobs(_ context.Context, _ string, _ int) ([]forge.ActionQueuedJob, error) {
	return nil, nil
}

// ListRepoJobs lists pending or running CI jobs for a GitLab project.
func (c *Client) ListRepoJobs(ctx context.Context, owner, repo, status string, limit int) ([]forge.ActionQueuedJob, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 100 {
		limit = 100
	}
	q := url.Values{}
	q.Set("per_page", fmt.Sprintf("%d", limit))
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "queued", "waiting":
		q.Add("scope[]", "pending")
		q.Add("scope[]", "created")
	case "in_progress", "running":
		q.Add("scope[]", "running")
	default:
		q.Add("scope[]", "pending")
		q.Add("scope[]", "running")
	}
	p := fmt.Sprintf("/projects/%s/jobs?%s", projectID(owner, repo), q.Encode())
	var raw []apiPipelineJob
	if err := c.doJSON(ctx, http.MethodGet, p, nil, &raw); err != nil {
		return nil, err
	}
	fullName := forge.JoinRepoPath(owner, repo)
	out := make([]forge.ActionQueuedJob, 0, len(raw))
	for _, j := range raw {
		normSt, _ := normalizeGitLabPipelineState(j.Status)
		var runnerID int64
		var runnerName string
		if j.Runner != nil {
			runnerID = j.Runner.ID
			runnerName = firstNonEmpty(j.Runner.Description, j.Runner.Name)
		}
		out = append(out, forge.ActionQueuedJob{
			ID:           j.ID,
			RepoFullName: fullName,
			Name:         j.Name,
			Status:       normSt,
			Labels:       append([]string(nil), j.TagList...),
			RunnerID:     runnerID,
			RunnerName:   runnerName,
			CreatedAt:    parseOptionalRFC3339(j.CreatedAt),
			StartedAt:    parseOptionalRFC3339(j.StartedAt),
		})
	}
	return out, nil
}

// UpdatePullBase retargets a GitLab merge request onto newBase.
func (c *Client) UpdatePullBase(ctx context.Context, owner, repo string, number int, newBase string) error {
	p := fmt.Sprintf("/projects/%s/merge_requests/%d", projectID(owner, repo), number)
	_, _, err := c.doRaw(ctx, http.MethodPut, p, map[string]any{"target_branch": strings.TrimSpace(newBase)}, nil)
	return err
}
