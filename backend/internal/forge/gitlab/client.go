// Package gitlab implements forge.Client against the GitLab REST v4 API.
package gitlab

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

const (
	maxLabelCacheEntries = 2048
	maxNoteMRCacheSize   = 2048
	maxETagCacheEntries  = 1024
)

// Client implements forge.Client and optional capabilities against GitLab REST API v4.
type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client

	labelCache *forge.BoundedCache[string, string]
	noteMR     *forge.BoundedCache[string, int]
	etagCache  *forge.BoundedCache[string, forge.ETagEntry]
}

var (
	_ forge.Client                = (*Client)(nil)
	_ forge.CapabilityProvider    = (*Client)(nil)
	_ forge.PullReviewInspector   = (*Client)(nil)
	_ forge.PullFilesInspector    = (*Client)(nil)
	_ forge.StatusComments        = (*Client)(nil)
	_ forge.CommentCommandSupport = (*Client)(nil)
)

// NewClient constructs a GitLab REST v4 client.
func NewClient(baseURL, token string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if trimmed == "" {
		trimmed = "https://gitlab.com"
	}
	if !strings.HasSuffix(trimmed, "/api/v4") {
		trimmed += "/api/v4"
	}
	return &Client{
		baseURL:    trimmed,
		token:      strings.TrimSpace(token),
		httpClient: httpClient,
		labelCache: forge.NewBoundedCache[string, string](maxLabelCacheEntries),
		noteMR:     forge.NewBoundedCache[string, int](maxNoteMRCacheSize),
		etagCache:  forge.NewBoundedCache[string, forge.ETagEntry](maxETagCacheEntries),
	}
}

// Capabilities declares GitLab provider capabilities (MR ref format and oauth2 git auth).
func (c *Client) Capabilities() forge.Capabilities {
	return forge.DefaultCapabilities(forge.TypeGitLab)
}

// GetCurrentUser returns the authenticated bot or user identity.
func (c *Client) GetCurrentUser(ctx context.Context) (forge.User, error) {
	var u apiUser
	if err := c.doJSON(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return forge.User{}, err
	}
	return forge.User{ID: u.ID, Login: u.Username, IsAdmin: u.IsAdmin}, nil
}

// ListAccessibleRepos returns non-archived projects accessible to the configured token.
func (c *Client) ListAccessibleRepos(ctx context.Context) ([]forge.Repository, error) {
	return c.listProjectsWithHeader(ctx, "PRIVATE-TOKEN", c.token)
}

// ListUserReposWithToken returns non-archived projects accessible using a user OAuth bearer token.
func (c *Client) ListUserReposWithToken(ctx context.Context, bearerToken string) ([]forge.Repository, error) {
	token := strings.TrimSpace(bearerToken)
	if token == "" {
		return nil, domain.ErrUnauthorized
	}
	return c.listProjectsWithHeader(ctx, "Authorization", "Bearer "+token)
}

func (c *Client) listProjectsWithHeader(ctx context.Context, headerName, headerVal string) ([]forge.Repository, error) {
	out := make([]forge.Repository, 0)
	const perPage = 100
	for page := 1; page <= 20; page++ {
		var batch []apiProject
		p := fmt.Sprintf("/projects?membership=true&archived=false&per_page=%d&page=%d", perPage, page)
		if _, _, err := c.doRawWithHeader(ctx, headerName, headerVal, http.MethodGet, p, nil, &batch); err != nil {
			return nil, err
		}
		for _, proj := range batch {
			if proj.Archived {
				continue
			}
			out = append(out, toRepo(proj))
		}
		if len(batch) < perPage {
			break
		}
	}
	return out, nil
}

// GetRepo returns metadata for owner/repo.
func (c *Client) GetRepo(ctx context.Context, owner, repo string) (forge.Repository, error) {
	var proj apiProject
	p := fmt.Sprintf("/projects/%s", projectID(owner, repo))
	if err := c.doJSON(ctx, http.MethodGet, p, nil, &proj); err != nil {
		return forge.Repository{}, err
	}
	return toRepo(proj), nil
}

// GetBranch fetches branch metadata including its head commit SHA.
func (c *Client) GetBranch(ctx context.Context, owner, repo, branch string) (forge.Branch, error) {
	var b apiBranch
	p := fmt.Sprintf("/projects/%s/repository/branches/%s", projectID(owner, repo), url.PathEscape(branch))
	if err := c.doJSON(ctx, http.MethodGet, p, nil, &b); err != nil {
		return forge.Branch{}, err
	}
	return forge.Branch{Name: b.Name, CommitID: b.Commit.ID}, nil
}

// DeleteBranch removes branch from owner/repo, ignoring 404 responses.
func (c *Client) DeleteBranch(ctx context.Context, owner, repo, branch string) error {
	p := fmt.Sprintf("/projects/%s/repository/branches/%s", projectID(owner, repo), url.PathEscape(branch))
	status, _, err := c.doRaw(ctx, http.MethodDelete, p, nil, nil)
	if status == http.StatusNotFound {
		return nil
	}
	return err
}

// UpdateRepoSettings applies supported project merge settings on GitLab.
func (c *Client) UpdateRepoSettings(ctx context.Context, owner, repo string, patch forge.RepoSettingsPatch) (forge.Repository, error) {
	if patch.AllowFastForwardOnlyMerge == nil || !*patch.AllowFastForwardOnlyMerge {
		return c.GetRepo(ctx, owner, repo)
	}
	var updated apiProject
	p := fmt.Sprintf("/projects/%s", projectID(owner, repo))
	if err := c.doJSON(ctx, http.MethodPut, p, map[string]any{"merge_method": "ff"}, &updated); err != nil {
		return forge.Repository{}, err
	}
	return toRepo(updated), nil
}

// ListBranchProtections returns protected branches and optional project approval rules (with ETag caching).
func (c *Client) ListBranchProtections(ctx context.Context, owner, repo string) ([]forge.BranchProtection, error) {
	var raw []apiProtectedBranch
	p := fmt.Sprintf("/projects/%s/protected_branches?per_page=100", projectID(owner, repo))
	body, _, err := c.doGETWithETag(ctx, p)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("decode gitlab protected branches %s: %w", p, err)
	}
	requiredApprovals := c.bestEffortRequiredApprovals(ctx, owner, repo)
	out := make([]forge.BranchProtection, 0, len(raw))
	for _, pb := range raw {
		out = append(out, forge.BranchProtection{
			RuleName:          pb.Name,
			BranchName:        pb.Name,
			RequiredApprovals: requiredApprovals,
		})
	}
	return out, nil
}

func (c *Client) bestEffortRequiredApprovals(ctx context.Context, owner, repo string) int {
	var rules []apiApprovalRule
	p := fmt.Sprintf("/projects/%s/approval_rules", projectID(owner, repo))
	status, _, err := c.doRaw(ctx, http.MethodGet, p, nil, &rules)
	if err != nil || status != http.StatusOK {
		return 0
	}
	total := 0
	for _, r := range rules {
		if r.ApprovalsRequired > total {
			total = r.ApprovalsRequired
		}
	}
	return total
}

// AddCollaboratorWithToken adds collaborator to owner/repo using a user OAuth bearer token.
func (c *Client) AddCollaboratorWithToken(ctx context.Context, bearerToken, owner, repo, collaborator, permission string) error {
	token := strings.TrimSpace(bearerToken)
	if token == "" {
		return domain.ErrUnauthorized
	}
	var users []apiUser
	lookup := fmt.Sprintf("/users?username=%s", url.QueryEscape(strings.TrimSpace(collaborator)))
	if _, _, err := c.doRawWithHeader(ctx, "Authorization", "Bearer "+token, http.MethodGet, lookup, nil, &users); err != nil {
		return err
	}
	if len(users) == 0 {
		return fmt.Errorf("%w: gitlab user %q not found", domain.ErrNotFound, collaborator)
	}
	p := fmt.Sprintf("/projects/%s/members", projectID(owner, repo))
	payload := map[string]any{
		"user_id":      users[0].ID,
		"access_level": mapPermissionToAccessLevel(permission),
	}
	status, msg, err := c.doRawWithHeader(ctx, "Authorization", "Bearer "+token, http.MethodPost, p, payload, nil)
	if err != nil {
		if status == http.StatusForbidden {
			return fmt.Errorf("%w: %s", domain.ErrPermissionDenied, msg)
		}
		return err
	}
	return nil
}

func mapPermissionToAccessLevel(permission string) int {
	switch strings.ToLower(strings.TrimSpace(permission)) {
	case "read":
		return 20 // Reporter
	case "write":
		return 30 // Developer
	default:
		return 40 // Maintainer
	}
}

// GetFileContent fetches and decodes filePath from owner/repo at ref with ETag caching.
func (c *Client) GetFileContent(ctx context.Context, owner, repo, filePath, ref string) ([]byte, bool, error) {
	if strings.TrimSpace(ref) == "" {
		ref = "HEAD"
	}
	var fc apiFileContent
	p := fmt.Sprintf("/projects/%s/repository/files/%s?ref=%s",
		projectID(owner, repo), url.PathEscape(filePath), url.QueryEscape(ref))
	rawBody, status, err := c.doGETWithETag(ctx, p)
	if status == http.StatusNotFound {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := json.Unmarshal(rawBody, &fc); err != nil {
		return nil, false, fmt.Errorf("decode gitlab file content %s: %w", filePath, err)
	}
	if fc.Encoding == "base64" {
		cleaned := strings.ReplaceAll(fc.Content, "\n", "")
		decoded, err := base64.StdEncoding.DecodeString(cleaned)
		if err != nil {
			return nil, false, fmt.Errorf("decode base64 content %s: %w", filePath, err)
		}
		return decoded, true, nil
	}
	return []byte(fc.Content), true, nil
}

func (c *Client) doGETWithETag(ctx context.Context, path string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, 0, err
	}
	if c.token != "" {
		req.Header.Set("PRIVATE-TOKEN", c.token)
	}
	req.Header.Set("Accept", "application/json")
	cached, hasCached := c.etagCache.Get(path)
	if hasCached && cached.ETag != "" {
		req.Header.Set("If-None-Match", cached.ETag)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, classifyTransportError("gitlab", http.MethodGet, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotModified && hasCached {
		return cached.Body, http.StatusOK, nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(raw, resp.Status)
		return nil, resp.StatusCode, classifyHTTPError("gitlab", http.MethodGet, path, resp.StatusCode, resp.Header, msg)
	}
	if etag := strings.TrimSpace(resp.Header.Get("ETag")); etag != "" {
		c.etagCache.Set(path, forge.ETagEntry{ETag: etag, Body: append([]byte(nil), raw...)})
	}
	return raw, resp.StatusCode, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, out any) error {
	_, _, err := c.doRaw(ctx, method, path, reqBody, out)
	return err
}

func (c *Client) doRaw(ctx context.Context, method, path string, reqBody any, out any) (int, string, error) {
	return c.doRawWithHeader(ctx, "PRIVATE-TOKEN", c.token, method, path, reqBody, out)
}

func (c *Client) doRawWithHeader(ctx context.Context, authHeader, authValue, method, path string, reqBody any, out any) (int, string, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return 0, "", err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return 0, "", err
	}
	if authHeader != "" && authValue != "" {
		req.Header.Set(authHeader, authValue)
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, "", classifyTransportError("gitlab", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(raw, resp.Status)
		return resp.StatusCode, msg, classifyHTTPError("gitlab", method, path, resp.StatusCode, resp.Header, msg)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, "", fmt.Errorf("decode gitlab response %s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, "", nil
}

func classifyTransportError(provider, method, path string, err error) error {
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		return fmt.Errorf("%w: %s %s %s: %w", domain.ErrUpstreamTimeout, provider, method, path, err)
	}
	if errors.Is(err, context.Canceled) {
		return fmt.Errorf("%s %s %s: %w", provider, method, path, err)
	}
	return fmt.Errorf("%w: %s %s %s: %w", domain.ErrUpstreamUnavailable, provider, method, path, err)
}

func classifyHTTPError(provider, method, path string, statusCode int, headers http.Header, msg string) error {
	if forge.IsRateLimitedResponse(provider, statusCode, headers, msg) {
		return forge.NewRateLimitError(provider, statusCode, headers, msg)
	}
	switch {
	case statusCode == http.StatusNotFound:
		return fmt.Errorf("%w: %s", domain.ErrNotFound, msg)
	case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden:
		return fmt.Errorf("%w: %s %s %s returned %d: %s", domain.ErrPermissionDenied, provider, method, path, statusCode, msg)
	case statusCode >= http.StatusInternalServerError:
		return fmt.Errorf("%w: %s %s %s returned %d: %s", domain.ErrUpstreamUnavailable, provider, method, path, statusCode, msg)
	default:
		return fmt.Errorf("%s %s %s returned %d: %s", provider, method, path, statusCode, msg)
	}
}

func extractErrorMessage(raw []byte, fallback string) string {
	var eb apiErrorBody
	if json.Unmarshal(raw, &eb) == nil {
		if s, ok := eb.Message.(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		if strings.TrimSpace(eb.Error) != "" {
			return strings.TrimSpace(eb.Error)
		}
	}
	text := strings.TrimSpace(string(raw))
	if len(text) > 240 {
		text = text[:240]
	}
	if text == "" {
		return fallback
	}
	return text
}

func projectID(owner, repo string) string {
	full := forge.JoinRepoPath(owner, repo)
	return url.PathEscape(full)
}

func cacheKey(owner, repo string, id int64) string {
	return strings.ToLower(strings.TrimSpace(owner)+"/"+strings.TrimSpace(repo)) + ":" + strconv.FormatInt(id, 10)
}

func toRepo(p apiProject) forge.Repository {
	hasActions := p.JobsEnabled || (p.BuildsAccessLevel != "" && !strings.EqualFold(p.BuildsAccessLevel, "disabled"))
	mergeStyle := "merge"
	switch strings.ToLower(strings.TrimSpace(p.MergeMethod)) {
	case "ff":
		mergeStyle = "fast-forward-only"
	case "rebase_merge":
		mergeStyle = "rebase"
	}
	return forge.Repository{
		FullName:                  p.PathWithNamespace,
		DefaultBranch:             p.DefaultBranch,
		DefaultMergeStyle:         mergeStyle,
		DefaultDeleteBranch:       p.RemoveSourceBranchOnMerge,
		AllowMergeCommits:         p.MergeMethod != "ff",
		AllowSquashMerge:          !strings.EqualFold(p.SquashOption, "never"),
		AllowFastForwardOnlyMerge: strings.EqualFold(p.MergeMethod, "ff"),
		HasActions:                hasActions,
		Archived:                  p.Archived,
		Private:                   strings.EqualFold(p.Visibility, "private"),
		Mirror:                    p.Mirror,
		Description:               p.Description,
		HTMLURL:                   p.WebURL,
	}
}
