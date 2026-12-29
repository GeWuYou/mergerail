// Package github implements forge.Client against the GitHub REST v3 API.
package github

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
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

const (
	defaultAPIBaseURL    = "https://api.github.com"
	githubAPIVersion     = "2022-11-28"
	maxLabelCacheEntries = 2048
	maxETagCacheEntries  = 1024
)

// Client implements forge.Client and optional capabilities against GitHub REST API v3.
type Client struct {
	baseURL    string
	token      string
	appAuth    *AppTokenProvider
	httpClient *http.Client

	labelCache     *forge.BoundedCache[string, string]
	mergeBaseCache *forge.BoundedCache[string, string]
	etagCache      *forge.BoundedCache[string, forge.ETagEntry]
}

var (
	_ forge.Client                = (*Client)(nil)
	_ forge.CapabilityProvider    = (*Client)(nil)
	_ forge.PullReviewInspector   = (*Client)(nil)
	_ forge.PullFilesInspector    = (*Client)(nil)
	_ forge.StatusComments        = (*Client)(nil)
	_ forge.CommentCommandSupport = (*Client)(nil)
)

// NewClient constructs a GitHub REST v3 client targeting https://api.github.com or a custom Enterprise URL.
func NewClient(baseURL, token string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{
		baseURL:        normalizeBaseURL(baseURL),
		token:          strings.TrimSpace(token),
		httpClient:     httpClient,
		labelCache:     forge.NewBoundedCache[string, string](maxLabelCacheEntries),
		mergeBaseCache: forge.NewBoundedCache[string, string](maxMergeBaseCacheEntries),
		etagCache:      forge.NewBoundedCache[string, forge.ETagEntry](maxETagCacheEntries),
	}
}

// WithAppAuth configures RS256 GitHub App installation token authentication alongside PAT fallback.
func (c *Client) WithAppAuth(cfg AppAuthConfig) (*Client, error) {
	prov, err := NewAppTokenProvider(c.baseURL, cfg, c.httpClient)
	if err != nil {
		return nil, err
	}
	c.appAuth = prov
	return c, nil
}

// CurrentToken returns the active bearer token (GitHub App installation token when configured, else PAT).
func (c *Client) CurrentToken(ctx context.Context) (string, error) {
	if c.appAuth != nil {
		return c.appAuth.Token(ctx)
	}
	return c.token, nil
}

func (c *Client) authHeader(ctx context.Context) (string, error) {
	tok, err := c.CurrentToken(ctx)
	if err != nil {
		return "", err
	}
	return "Bearer " + tok, nil
}

func normalizeBaseURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" || strings.EqualFold(trimmed, "https://github.com") || strings.EqualFold(trimmed, "http://github.com") {
		return defaultAPIBaseURL
	}
	return trimmed
}

// Capabilities declares GitHub provider capabilities for GitOps and scheduler neutrality.
func (c *Client) Capabilities() forge.Capabilities {
	return forge.DefaultCapabilities(forge.TypeGitHub)
}

// GetCurrentUser returns the authenticated bot or user identity.
// When GitHub App authentication is active, queries GET /app using an App JWT
// because installation tokens are not permitted on GET /user.
func (c *Client) GetCurrentUser(ctx context.Context) (forge.User, error) {
	if c.appAuth != nil {
		return c.getAppCurrentUser(ctx)
	}
	var u apiUser
	if err := c.doJSON(ctx, http.MethodGet, "/user", nil, &u); err != nil {
		return forge.User{}, err
	}
	return forge.User{ID: u.ID, Login: u.Login, IsAdmin: u.SiteAdmin}, nil
}

func (c *Client) getAppCurrentUser(ctx context.Context) (forge.User, error) {
	jwtStr, err := c.appAuth.SignAppJWT(c.appAuth.now())
	if err != nil {
		return forge.User{}, err
	}
	var app struct {
		ID   int64  `json:"id"`
		Slug string `json:"slug"`
		Name string `json:"name"`
	}
	if _, _, err := c.doRawWithAuth(ctx, "Bearer "+jwtStr, http.MethodGet, "/app", nil, &app); err != nil {
		return forge.User{}, err
	}
	login := strings.TrimSpace(app.Slug)
	if login == "" {
		login = strings.TrimSpace(app.Name)
	}
	if login == "" {
		login = fmt.Sprintf("app-%d", app.ID)
	}
	if !strings.HasSuffix(strings.ToLower(login), "[bot]") {
		login += "[bot]"
	}
	return forge.User{ID: app.ID, Login: login, IsAdmin: false}, nil
}

// ListAccessibleRepos returns non-archived repositories accessible to the configured token
// or GitHub App installation.
func (c *Client) ListAccessibleRepos(ctx context.Context) ([]forge.Repository, error) {
	authHdr, err := c.authHeader(ctx)
	if err != nil {
		return nil, err
	}
	if c.appAuth != nil {
		return c.listInstallationReposWithAuth(ctx, authHdr)
	}
	return c.listReposWithAuth(ctx, authHdr)
}

func (c *Client) listInstallationReposWithAuth(ctx context.Context, authHeader string) ([]forge.Repository, error) {
	out := make([]forge.Repository, 0)
	const perPage = 100
	for page := 1; page <= 20; page++ {
		var resp struct {
			TotalCount   int       `json:"total_count"`
			Repositories []apiRepo `json:"repositories"`
		}
		p := fmt.Sprintf("/installation/repositories?per_page=%d&page=%d", perPage, page)
		if _, _, err := c.doRawWithAuth(ctx, authHeader, http.MethodGet, p, nil, &resp); err != nil {
			return nil, err
		}
		for _, r := range resp.Repositories {
			if r.Archived {
				continue
			}
			out = append(out, toRepo(r))
		}
		if len(resp.Repositories) < perPage {
			break
		}
	}
	return out, nil
}

// ListUserReposWithToken returns non-archived repositories accessible using a user OAuth bearer token.
func (c *Client) ListUserReposWithToken(ctx context.Context, bearerToken string) ([]forge.Repository, error) {
	token := strings.TrimSpace(bearerToken)
	if token == "" {
		return nil, domain.ErrUnauthorized
	}
	return c.listReposWithAuth(ctx, "Bearer "+token)
}

func (c *Client) listReposWithAuth(ctx context.Context, authHeader string) ([]forge.Repository, error) {
	out := make([]forge.Repository, 0)
	const perPage = 100
	for page := 1; page <= 20; page++ {
		var batch []apiRepo
		p := fmt.Sprintf("/user/repos?per_page=%d&page=%d", perPage, page)
		if _, _, err := c.doRawWithAuth(ctx, authHeader, http.MethodGet, p, nil, &batch); err != nil {
			return nil, err
		}
		for _, r := range batch {
			if r.Archived {
				continue
			}
			out = append(out, toRepo(r))
		}
		if len(batch) < perPage {
			break
		}
	}
	return out, nil
}

// GetRepo returns metadata for owner/repo.
func (c *Client) GetRepo(ctx context.Context, owner, repo string) (forge.Repository, error) {
	var r apiRepo
	p := fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(repo))
	if err := c.doJSON(ctx, http.MethodGet, p, nil, &r); err != nil {
		return forge.Repository{}, err
	}
	return toRepo(r), nil
}

// GetBranch fetches branch metadata including its head commit SHA.
func (c *Client) GetBranch(ctx context.Context, owner, repo, branch string) (forge.Branch, error) {
	var b apiBranch
	p := fmt.Sprintf("/repos/%s/%s/branches/%s", url.PathEscape(owner), url.PathEscape(repo), escapeBranchPath(branch))
	if err := c.doJSON(ctx, http.MethodGet, p, nil, &b); err != nil {
		return forge.Branch{}, err
	}
	return forge.Branch{Name: b.Name, CommitID: b.Commit.SHA}, nil
}

// DeleteBranch removes branch from owner/repo, ignoring 404 or missing-ref 422 responses.
func (c *Client) DeleteBranch(ctx context.Context, owner, repo, branch string) error {
	p := fmt.Sprintf("/repos/%s/%s/git/refs/heads/%s",
		url.PathEscape(owner), url.PathEscape(repo), escapeBranchPath(branch))
	status, msg, err := c.doRaw(ctx, http.MethodDelete, p, nil, nil)
	if status == http.StatusNotFound {
		return nil
	}
	if status == http.StatusUnprocessableEntity && strings.Contains(strings.ToLower(msg), "reference does not exist") {
		return nil
	}
	return err
}

// UpdateRepoSettings applies supported repository settings or reads back current metadata on GitHub.
func (c *Client) UpdateRepoSettings(ctx context.Context, owner, repo string, _ forge.RepoSettingsPatch) (forge.Repository, error) {
	return c.GetRepo(ctx, owner, repo)
}

func collectStatusCheckContexts(contexts []string, checks []struct {
	Context string `json:"context"`
}) []string {
	seen := make(map[string]struct{}, len(contexts)+len(checks))
	out := make([]string, 0, len(contexts)+len(checks))
	for _, ctxName := range contexts {
		s := strings.TrimSpace(ctxName)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	for _, ch := range checks {
		s := strings.TrimSpace(ch.Context)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

// AddCollaboratorWithToken adds collaborator to owner/repo using a user OAuth bearer token.
func (c *Client) AddCollaboratorWithToken(ctx context.Context, bearerToken, owner, repo, collaborator, permission string) error {
	token := strings.TrimSpace(bearerToken)
	if token == "" {
		return domain.ErrUnauthorized
	}
	if strings.TrimSpace(permission) == "" {
		permission = "admin"
	}
	p := fmt.Sprintf("/repos/%s/%s/collaborators/%s",
		url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(collaborator))
	status, msg, err := c.doRawWithAuth(ctx, "Bearer "+token, http.MethodPut, p, map[string]any{"permission": permission}, nil)
	if err != nil {
		if status == http.StatusForbidden {
			return fmt.Errorf("%w: %s", domain.ErrPermissionDenied, msg)
		}
		return err
	}
	return nil
}

// GetFileContent fetches and decodes filePath from owner/repo at ref with ETag caching.
func (c *Client) GetFileContent(ctx context.Context, owner, repo, filePath, ref string) ([]byte, bool, error) {
	var fc apiFileContent
	p := fmt.Sprintf("/repos/%s/%s/contents/%s", url.PathEscape(owner), url.PathEscape(repo), escapeBranchPath(filePath))
	if ref != "" {
		p += "?ref=" + url.QueryEscape(ref)
	}
	rawBody, status, err := c.doGETWithETag(ctx, p)
	if status == http.StatusNotFound {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := json.Unmarshal(rawBody, &fc); err != nil {
		return nil, false, fmt.Errorf("decode github file content %s: %w", filePath, err)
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

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, out any) error {
	_, _, err := c.doRaw(ctx, method, path, reqBody, out)
	return err
}

func (c *Client) doRaw(ctx context.Context, method, path string, reqBody any, out any) (int, string, error) {
	authHdr, err := c.authHeader(ctx)
	if err != nil {
		return 0, "", err
	}
	return c.doRawWithAuth(ctx, authHdr, method, path, reqBody, out)
}

func (c *Client) doRawWithAuth(ctx context.Context, authHeader, method, path string, reqBody any, out any) (int, string, error) {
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
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, "", classifyTransportError("github", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resp.StatusCode, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(raw, resp.Status)
		return resp.StatusCode, msg, classifyHTTPError("github", method, path, resp.StatusCode, resp.Header, msg)
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, "", fmt.Errorf("decode github response %s %s: %w", method, path, err)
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
		msg := strings.TrimSpace(eb.Message)
		var details []string
		for _, d := range eb.Errors {
			if dm := strings.TrimSpace(d.Message); dm != "" && !strings.EqualFold(dm, msg) {
				details = append(details, dm)
			}
		}
		if msg != "" && len(details) > 0 {
			return msg + ": " + strings.Join(details, "; ")
		}
		if msg != "" {
			return msg
		}
		if len(details) > 0 {
			return strings.Join(details, "; ")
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

func toRepo(r apiRepo) forge.Repository {
	defaultMerge := "merge"
	switch {
	case r.AllowMergeCommit:
		defaultMerge = "merge"
	case r.AllowSquashMerge:
		defaultMerge = "squash"
	case r.AllowRebaseMerge:
		defaultMerge = "rebase"
	}
	return forge.Repository{
		FullName:                  r.FullName,
		DefaultBranch:             r.DefaultBranch,
		DefaultMergeStyle:         defaultMerge,
		DefaultDeleteBranch:       r.DeleteBranchOnAuto,
		AllowMergeCommits:         r.AllowMergeCommit,
		AllowSquashMerge:          r.AllowSquashMerge,
		AllowFastForwardOnlyMerge: false,
		AllowManualMerge:          false,
		AutodetectManualMerge:     false,
		HasActions:                true,
		Archived:                  r.Archived,
		Private:                   r.Private,
		Description:               r.Description,
		HTMLURL:                   r.HTMLURL,
	}
}

func escapeBranchPath(branch string) string {
	parts := strings.Split(branch, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}
