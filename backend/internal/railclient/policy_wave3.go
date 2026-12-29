package railclient

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
)

func copyStringSliceMapPtr(dst **map[string][]string, src *map[string][]string) {
	if src == nil {
		return
	}
	cp := make(map[string][]string, len(*src))
	for k, v := range *src {
		cp[k] = append([]string(nil), v...)
	}
	*dst = &cp
}

func applyGlobalPolicyWave3Patch(cur *generated.GlobalPolicy, patch PolicyPatch) {
	copyPtr(&cur.PrCommitStatusEnabled, patch.PRCommitStatusEnabled)
	copyPtr(&cur.PrCommitStatusContext, patch.PRCommitStatusContext)
	copySlicePtr(&cur.PreEnqueueRequiredChecks, patch.PreEnqueueRequiredChecks)
	copySlicePtr(&cur.QueueRequiredChecks, patch.QueueRequiredChecks)
	copyPtr(&cur.RequireCodeownersApproval, patch.RequireCodeownersApproval)
	copyPtr(&cur.DismissStaleApprovalsOnHeadChange, patch.DismissStaleApprovalsOnHeadChange)
	copyStringSliceMapPtr(&cur.CodeownersTeamMembers, patch.CodeownersTeamMembers)
	copyPtr(&cur.AutoPauseOnRedMain, patch.AutoPauseOnRedMain)
	copyPtr(&cur.AutoResumeOnGreenMain, patch.AutoResumeOnGreenMain)
	copySlicePtr(&cur.RedMainWorkflows, patch.RedMainWorkflows)
	copyPtr(&cur.PriorityAgingSecPerPoint, patch.PriorityAgingSecPerPoint)
	copyPtr(&cur.MaxPreemptionsPerPr, patch.MaxPreemptionsPerPR)
}

func applyRepoOverrideWave3Patch(cur *generated.RepoOverride, patch RepoOverridePatch) {
	copyPtr(&cur.PrCommitStatusEnabled, patch.PRCommitStatusEnabled)
	copyPtr(&cur.PrCommitStatusContext, patch.PRCommitStatusContext)
	copySlicePtr(&cur.PreEnqueueRequiredChecks, patch.PreEnqueueRequiredChecks)
	copySlicePtr(&cur.QueueRequiredChecks, patch.QueueRequiredChecks)
	copyPtr(&cur.RequireCodeownersApproval, patch.RequireCodeownersApproval)
	copyPtr(&cur.DismissStaleApprovalsOnHeadChange, patch.DismissStaleApprovalsOnHeadChange)
	copyStringSliceMapPtr(&cur.CodeownersTeamMembers, patch.CodeownersTeamMembers)
	copyPtr(&cur.AutoPauseOnRedMain, patch.AutoPauseOnRedMain)
	copyPtr(&cur.AutoResumeOnGreenMain, patch.AutoResumeOnGreenMain)
	copySlicePtr(&cur.RedMainWorkflows, patch.RedMainWorkflows)
	copyPtr(&cur.PriorityAgingSecPerPoint, patch.PriorityAgingSecPerPoint)
	copyPtr(&cur.MaxPreemptionsPerPr, patch.MaxPreemptionsPerPR)
}

// CreateRepoRevertPR creates a revert branch and Forge pull request reverting a merged commit.
func (c *Client) CreateRepoRevertPR(ctx context.Context, owner, repo string, req generated.CreateRepoRevertRequest) (generated.CreateRepoRevertResponse, error) {
	var out generated.CreateRepoRevertResponse
	p := fmt.Sprintf("/api/v1/repos/%s/%s/revert", url.PathEscape(owner), url.PathEscape(repo))
	err := c.doJSON(ctx, http.MethodPost, p, req, &out)
	return out, err
}

// GetRepoEffectivePolicy resolves the 4-layer effective policy and field provenance for owner/repo.
func (c *Client) GetRepoEffectivePolicy(ctx context.Context, owner, repo, baseBranch string, includeRepoFile *bool) (generated.RepoEffectivePolicyResponse, error) {
	var out generated.RepoEffectivePolicyResponse
	q := url.Values{}
	if b := strings.TrimSpace(baseBranch); b != "" {
		q.Set("base_branch", b)
	}
	if includeRepoFile != nil {
		q.Set("include_repo_file", strconv.FormatBool(*includeRepoFile))
	}
	p := fmt.Sprintf("/api/v1/repos/%s/%s/effective-policy", url.PathEscape(owner), url.PathEscape(repo))
	if encoded := q.Encode(); encoded != "" {
		p += "?" + encoded
	}
	err := c.doJSON(ctx, http.MethodGet, p, nil, &out)
	return out, err
}
