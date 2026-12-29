package github

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/GeWuYou/mergerail/internal/forge"
)

func (c *Client) doGETWithETag(ctx context.Context, path string) ([]byte, int, error) {
	authHdr, err := c.authHeader(ctx)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", authHdr)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)

	cached, hasCached := c.etagCache.Get(path)
	if hasCached && cached.ETag != "" {
		req.Header.Set("If-None-Match", cached.ETag)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, classifyTransportError("github", http.MethodGet, path, err)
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
		return nil, resp.StatusCode, classifyHTTPError("github", http.MethodGet, path, resp.StatusCode, resp.Header, msg)
	}
	if etag := strings.TrimSpace(resp.Header.Get("ETag")); etag != "" {
		c.etagCache.Set(path, forge.ETagEntry{ETag: etag, Body: append([]byte(nil), raw...)})
	}
	return raw, resp.StatusCode, nil
}

// ListBranchProtections returns protection rules and active repository rulesets for protected branches on owner/repo.
func (c *Client) ListBranchProtections(ctx context.Context, owner, repo string) ([]forge.BranchProtection, error) {
	var branches []apiBranch
	p := fmt.Sprintf("/repos/%s/%s/branches?protected=true&per_page=100", escapeSegment(owner), escapeSegment(repo))
	if err := c.doJSON(ctx, http.MethodGet, p, nil, &branches); err != nil {
		return nil, err
	}
	branchNames := make([]string, 0, len(branches)+1)
	seen := make(map[string]struct{}, len(branches)+1)
	for _, b := range branches {
		name := strings.TrimSpace(b.Name)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; !dup {
			seen[name] = struct{}{}
			branchNames = append(branchNames, name)
		}
	}
	if len(branchNames) == 0 {
		if repoInfo, err := c.GetRepo(ctx, owner, repo); err == nil && strings.TrimSpace(repoInfo.DefaultBranch) != "" {
			branchNames = append(branchNames, strings.TrimSpace(repoInfo.DefaultBranch))
		}
	}
	out := make([]forge.BranchProtection, 0, len(branchNames))
	for _, branchName := range branchNames {
		legacy, hasLegacy, err := c.getBranchProtection(ctx, owner, repo, branchName)
		if err != nil {
			return nil, err
		}
		ruleset, hasRuleset, rsErr := c.getBranchRuleset(ctx, owner, repo, branchName)
		if rsErr != nil {
			hasRuleset = false
		}
		switch {
		case hasLegacy && hasRuleset:
			out = append(out, mergeBranchProtections(legacy, ruleset))
		case hasLegacy:
			out = append(out, legacy)
		case hasRuleset:
			out = append(out, ruleset)
		}
	}
	return out, nil
}

func (c *Client) getBranchProtection(ctx context.Context, owner, repo, branch string) (forge.BranchProtection, bool, error) {
	var raw apiBranchProtection
	p := fmt.Sprintf("/repos/%s/%s/branches/%s/protection",
		escapeSegment(owner), escapeSegment(repo), escapeBranchPath(branch))
	rawBody, status, err := c.doGETWithETag(ctx, p)
	if status == http.StatusNotFound {
		return forge.BranchProtection{}, false, nil
	}
	if err != nil {
		return forge.BranchProtection{}, false, err
	}
	if err := json.Unmarshal(rawBody, &raw); err != nil {
		return forge.BranchProtection{}, false, fmt.Errorf("decode github branch protection %s: %w", p, err)
	}
	bp := forge.BranchProtection{
		RuleName:   branch,
		BranchName: branch,
	}
	if raw.RequiredStatusChecks != nil {
		bp.EnableStatusCheck = true
		bp.BlockOnOutdatedBranch = raw.RequiredStatusChecks.Strict
		bp.StatusCheckContexts = collectStatusCheckContexts(raw.RequiredStatusChecks.Contexts, raw.RequiredStatusChecks.Checks)
	}
	if raw.EnforceAdmins != nil {
		bp.BlockAdminMergeOverride = raw.EnforceAdmins.Enabled
	}
	if raw.RequiredPullRequestReviews != nil {
		bp.RequiredApprovals = raw.RequiredPullRequestReviews.RequiredApprovingReviewCount
	}
	return bp, true, nil
}

func escapeSegment(s string) string {
	return escapeBranchPath(s)
}
