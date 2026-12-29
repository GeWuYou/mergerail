package github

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
	_ forge.ActionJobDiagnostics         = (*Client)(nil)
	_ forge.RunnerInspector              = (*Client)(nil)
	_ forge.RefUpdater                   = (*Client)(nil)
	_ forge.PullBaseUpdater              = (*Client)(nil)
	_ forge.CheckRunAnnotationsInspector = (*Client)(nil)
)

// RerunFailedActionJobs triggers a rerun of only failed jobs in a completed GitHub Actions workflow run.
func (c *Client) RerunFailedActionJobs(ctx context.Context, owner, repo string, runID int64) error {
	p := fmt.Sprintf("/repos/%s/%s/actions/runs/%d/rerun-failed-jobs",
		url.PathEscape(owner), url.PathEscape(repo), runID)
	_, _, err := c.doRaw(ctx, http.MethodPost, p, nil, nil)
	return err
}

// GetActionJobLog fetches a bounded, ANSI-stripped, secret-redacted log tail for a GitHub Actions job.
func (c *Client) GetActionJobLog(ctx context.Context, owner, repo string, jobID int64) (string, error) {
	p := fmt.Sprintf("/repos/%s/%s/actions/jobs/%d/logs",
		url.PathEscape(owner), url.PathEscape(repo), jobID)
	authHdr, err := c.authHeader(ctx)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+p, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", authHdr)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)

	// GitHub returns a 302 redirect to a pre-signed blob URL; strip Authorization on cross-host redirects.
	logClient := *c.httpClient
	apiHost := req.URL.Host
	logClient.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("stopped after %d redirects", len(via))
		}
		if !strings.EqualFold(r.URL.Host, apiHost) {
			r.Header.Del("Authorization")
		}
		return nil
	}

	resp, err := logClient.Do(req)
	if err != nil {
		return "", classifyTransportError("github", http.MethodGet, p, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := forge.ReadBoundedLogTail(resp.Body, forge.MaxActionJobLogTotalReadBytes, forge.MaxActionJobLogReadBytes)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(raw, resp.Status)
		return "", classifyHTTPError("github", http.MethodGet, p, resp.StatusCode, resp.Header, msg)
	}
	return forge.SanitizeActionJobLogTail(string(raw)), nil
}

type apiGitHubRunner struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	OS     string `json:"os"`
	Status string `json:"status"`
	Busy   bool   `json:"busy"`
	Labels []struct {
		Name string `json:"name"`
	} `json:"labels"`
}

type apiGitHubRunnersResponse struct {
	Runners []apiGitHubRunner `json:"runners"`
}

// ListAdminRunners returns nil on GitHub (enterprise runners require enterprise scope; org/repo runners are queried directly).
func (c *Client) ListAdminRunners(_ context.Context) ([]forge.ActionRunner, error) {
	return nil, nil
}

// ListOrgRunners returns self-hosted Actions runners registered for org.
func (c *Client) ListOrgRunners(ctx context.Context, org string) ([]forge.ActionRunner, error) {
	p := fmt.Sprintf("/orgs/%s/actions/runners?per_page=100", url.PathEscape(org))
	return c.listRunners(ctx, p, "org")
}

// ListRepoRunners returns self-hosted Actions runners registered for owner/repo.
func (c *Client) ListRepoRunners(ctx context.Context, owner, repo string) ([]forge.ActionRunner, error) {
	p := fmt.Sprintf("/repos/%s/%s/actions/runners?per_page=100", url.PathEscape(owner), url.PathEscape(repo))
	return c.listRunners(ctx, p, "repo")
}

func (c *Client) listRunners(ctx context.Context, path, scope string) ([]forge.ActionRunner, error) {
	var res apiGitHubRunnersResponse
	status, msg, err := c.doRaw(ctx, http.MethodGet, path, nil, &res)
	if err != nil {
		if status == http.StatusNotFound {
			return nil, nil
		}
		if status == http.StatusForbidden {
			return nil, fmt.Errorf("%w: %s", domain.ErrPermissionDenied, msg)
		}
		return nil, err
	}
	out := make([]forge.ActionRunner, 0, len(res.Runners))
	for _, r := range res.Runners {
		labels := make([]string, 0, len(r.Labels))
		for _, l := range r.Labels {
			if name := strings.TrimSpace(l.Name); name != "" {
				labels = append(labels, name)
			}
		}
		st := strings.ToLower(strings.TrimSpace(r.Status))
		online := st == "online" || r.Busy
		out = append(out, forge.ActionRunner{
			ID:     r.ID,
			Name:   strings.TrimSpace(r.Name),
			Scope:  scope,
			Labels: labels,
			Status: st,
			Busy:   r.Busy,
			Online: online,
		})
	}
	return out, nil
}

// ListAdminJobs returns nil on GitHub (jobs are inspected per-repository).
func (c *Client) ListAdminJobs(_ context.Context, _ string, _ int) ([]forge.ActionQueuedJob, error) {
	return nil, nil
}

// ListRepoJobs lists queued or in-progress workflow jobs across recent runs of owner/repo.
func (c *Client) ListRepoJobs(ctx context.Context, owner, repo, status string, limit int) ([]forge.ActionQueuedJob, error) {
	if limit <= 0 {
		limit = 30
	}
	runs, err := c.ListActionRuns(ctx, owner, repo, min(limit, 20))
	if err != nil {
		return nil, err
	}
	normStatus := strings.ToLower(strings.TrimSpace(status))
	fullName := owner + "/" + repo
	out := make([]forge.ActionQueuedJob, 0)
	for _, r := range runs {
		if !runMatchesJobStatusFilter(r.Status, normStatus) {
			continue
		}
		jobs, jErr := c.ListActionRunJobs(ctx, owner, repo, r.ID)
		if jErr != nil {
			continue
		}
		out = appendMatchingQueuedJobs(out, fullName, r.ID, normStatus, jobs, limit)
		if len(out) >= limit {
			return out, nil
		}
	}
	return out, nil
}

func runMatchesJobStatusFilter(runStatus, normStatus string) bool {
	if runStatus == "completed" && normStatus != "completed" {
		return false
	}
	if normStatus == "" || strings.EqualFold(runStatus, normStatus) {
		return true
	}
	if normStatus == "queued" {
		return runStatus == "waiting"
	}
	return false
}

func appendMatchingQueuedJobs(out []forge.ActionQueuedJob, fullName string, runID int64, normStatus string, jobs []forge.ActionJob, limit int) []forge.ActionQueuedJob {
	for _, j := range jobs {
		if normStatus != "" && !strings.EqualFold(j.Status, normStatus) {
			continue
		}
		out = append(out, forge.ActionQueuedJob{
			ID:           j.ID,
			RepoFullName: fullName,
			RunID:        runID,
			Name:         j.Name,
			Status:       strings.ToLower(strings.TrimSpace(j.Status)),
			Labels:       append([]string(nil), j.Labels...),
			RunnerID:     j.RunnerID,
			RunnerName:   j.RunnerName,
			CreatedAt:    j.CreatedAt,
			StartedAt:    j.StartedAt,
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

// UpdateBranchRef advances branch on owner/repo directly to newSHA via GitHub's Git Refs API.
func (c *Client) UpdateBranchRef(ctx context.Context, owner, repo, branch, newSHA string, force bool) error {
	p := fmt.Sprintf("/repos/%s/%s/git/refs/heads/%s",
		url.PathEscape(owner), url.PathEscape(repo), escapeBranchPath(branch))
	status, msg, err := c.doRaw(ctx, http.MethodPatch, p, map[string]any{
		"sha":   strings.TrimSpace(newSHA),
		"force": force,
	}, nil)
	if err != nil {
		switch status {
		case http.StatusUnprocessableEntity:
			if strings.Contains(strings.ToLower(msg), "not a fast forward") {
				return fmt.Errorf("%w: %s", domain.ErrHeadDrift, msg)
			}
			return fmt.Errorf("%w: %s", domain.ErrProtectionBlocked, msg)
		case http.StatusConflict:
			return fmt.Errorf("%w: %s", domain.ErrHeadDrift, msg)
		case http.StatusForbidden:
			return fmt.Errorf("%w: %s", domain.ErrProtectionBlocked, msg)
		default:
			return err
		}
	}
	return nil
}

// UpdatePullBase retargets pull request number onto newBase.
func (c *Client) UpdatePullBase(ctx context.Context, owner, repo string, number int, newBase string) error {
	p := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number)
	_, _, err := c.doRaw(ctx, http.MethodPatch, p, map[string]any{"base": strings.TrimSpace(newBase)}, nil)
	return err
}

type apiCheckRunAnnotation struct {
	Path            string `json:"path"`
	Title           string `json:"title"`
	Message         string `json:"message"`
	AnnotationLevel string `json:"annotation_level"`
}

// ListCheckRunAnnotations fetches failure annotations from completed failed check runs on sha.
func (c *Client) ListCheckRunAnnotations(ctx context.Context, owner, repo, sha string) ([]forge.CheckRunAnnotation, error) {
	checksPath := fmt.Sprintf("/repos/%s/%s/commits/%s/check-runs?per_page=100",
		url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(sha))
	var checkRuns apiCheckRunsResponse
	if err := c.doJSON(ctx, http.MethodGet, checksPath, nil, &checkRuns); err != nil {
		return nil, err
	}
	out := make([]forge.CheckRunAnnotation, 0)
	for _, cr := range checkRuns.CheckRuns {
		if cr.ID <= 0 || normalizeCheckRunStatus(cr.Status, cr.Conclusion) != "failure" {
			continue
		}
		annPath := fmt.Sprintf("/repos/%s/%s/check-runs/%d/annotations?per_page=50",
			url.PathEscape(owner), url.PathEscape(repo), cr.ID)
		var anns []apiCheckRunAnnotation
		if err := c.doJSON(ctx, http.MethodGet, annPath, nil, &anns); err != nil {
			continue
		}
		for _, a := range anns {
			out = append(out, forge.CheckRunAnnotation{
				CheckRunID: cr.ID,
				CheckName:  cr.Name,
				Path:       a.Path,
				Title:      a.Title,
				Message:    a.Message,
				Level:      a.AnnotationLevel,
			})
		}
	}
	return out, nil
}
