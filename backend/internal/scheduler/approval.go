package scheduler

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

type branchProtectionsCacheKey struct{}

type reconcileBranchProtectionsCache struct {
	mu      sync.Mutex
	loaded  bool
	repoKey string
	bps     []forge.BranchProtection
	err     error
}

func withBranchProtectionsCache(ctx context.Context) context.Context {
	if _, ok := ctx.Value(branchProtectionsCacheKey{}).(*reconcileBranchProtectionsCache); ok {
		return ctx
	}
	return context.WithValue(ctx, branchProtectionsCacheKey{}, &reconcileBranchProtectionsCache{})
}

func listBranchProtectionsCached(ctx context.Context, fc forge.Client, owner, repo string) ([]forge.BranchProtection, error) {
	cache, ok := ctx.Value(branchProtectionsCacheKey{}).(*reconcileBranchProtectionsCache)
	if !ok || cache == nil {
		return fc.ListBranchProtections(ctx, owner, repo)
	}
	repoKey := strings.ToLower(owner + "/" + repo)
	cache.mu.Lock()
	if cache.loaded && cache.repoKey == repoKey {
		bps, err := cache.bps, cache.err
		cache.mu.Unlock()
		return bps, err
	}
	cache.mu.Unlock()

	bps, err := fc.ListBranchProtections(ctx, owner, repo)
	cache.mu.Lock()
	cache.loaded = true
	cache.repoKey = repoKey
	cache.bps = bps
	cache.err = err
	cache.mu.Unlock()
	return bps, err
}

type approvalGateOptions struct {
	ExtraApprovals    int
	RequireCodeowners bool
	DismissStale      bool
	TeamMembers       map[string][]string
}

// checkPRApprovalGateWithExtra enforces formal pull request approval requirements before
// admission/promotion when RequireApprovalsBeforeEnqueue is enabled or rules require extra approvals.
func (e *Engine) checkPRApprovalGateWithExtra(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
	extraApprovals int,
) (bool, string) {
	return e.checkPRApprovalGate(ctx, owner, repo, pr.BaseBranch, eff, pr, approvalGateOptions{
		ExtraApprovals:    extraApprovals,
		RequireCodeowners: eff.RequireCodeownersApproval,
		DismissStale:      eff.DismissStaleApprovalsOnHeadChange,
		TeamMembers:       eff.CodeownersTeamMembers,
	})
}

func (e *Engine) checkPRApprovalGate(
	ctx context.Context,
	owner, repo, defaultBranch string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
	opts approvalGateOptions,
) (bool, string) {
	needsCount := eff.RequireApprovalsBeforeEnqueue || opts.ExtraApprovals > 0
	if !needsCount && !opts.RequireCodeowners && !opts.DismissStale {
		return true, ""
	}
	inspector, ok := e.forge.(forge.PullReviewInspector)
	if !ok {
		if opts.RequireCodeowners {
			return false, "unable to verify CODEOWNERS approvals: forge does not support pull reviews"
		}
		return true, ""
	}
	required := 0
	if eff.RequireApprovalsBeforeEnqueue {
		required = e.requiredApprovalsForBranch(ctx, owner, repo, pr.BaseBranch)
	}
	required += max(opts.ExtraApprovals, 0)
	reviews, err := inspector.ListPullReviews(ctx, owner, repo, pr.Number)
	if err != nil {
		e.logger.Warn("list pull request reviews failed during approval gate",
			"repo", owner+"/"+repo, "pr", pr.Number, "error", err)
		return false, "unable to verify pull request approvals"
	}
	okReviews, reason, approvedUsers := evaluatePullReviewsDetailed(reviews, required, pr.HeadSHA, opts.DismissStale)
	if !okReviews {
		return false, reason
	}
	if opts.RequireCodeowners {
		return e.checkCodeownersApprovalGate(ctx, owner, repo, defaultBranch, pr, approvedUsers, opts.TeamMembers)
	}
	return true, ""
}

func (e *Engine) checkCodeownersApprovalGate(
	ctx context.Context,
	owner, repo, defaultBranch string,
	pr forge.PullRequest,
	approvedUsers map[string]struct{},
	teamMembers map[string][]string,
) (bool, string) {
	filesInspector, ok := e.forge.(forge.PullFilesInspector)
	if !ok {
		return false, "unable to verify CODEOWNERS approvals: forge does not support listing pull files"
	}
	changedFiles, err := filesInspector.ListPullFiles(ctx, owner, repo, pr.Number)
	if err != nil {
		e.logger.Warn("list pull files failed during CODEOWNERS approval gate",
			"repo", owner+"/"+repo, "pr", pr.Number, "error", err)
		return false, "unable to verify CODEOWNERS approvals: failed to list changed files"
	}
	if len(changedFiles) == 0 {
		return true, ""
	}
	ref := strings.TrimSpace(defaultBranch)
	if ref == "" {
		ref = pr.BaseBranch
	}
	entries, _, err := e.policy.CodeownersStrict(ctx, owner, repo, ref)
	if err != nil {
		e.logger.Warn("fetch CODEOWNERS failed during approval gate; failing closed",
			"repo", owner+"/"+repo, "pr", pr.Number, "ref", ref, "error", err)
		return false, "unable to verify CODEOWNERS approvals: failed to load CODEOWNERS"
	}
	return evaluateCodeownersApproval(entries, changedFiles, approvedUsers, teamMembers)
}

func evaluateCodeownersApproval(
	entries []domain.CodeownersEntry,
	changedFiles []string,
	approvedUsers map[string]struct{},
	teamMembers map[string][]string,
) (bool, string) {
	if len(entries) == 0 || len(changedFiles) == 0 {
		return true, ""
	}
	teamIndex := buildCodeownersTeamIndex(teamMembers)
	missingSeen := make(map[string]struct{})
	var missing []string
	for _, file := range changedFiles {
		owners := domain.ResolveCodeownersForFile(entries, file)
		if len(owners) == 0 {
			continue
		}
		if anyCodeownerApproved(owners, approvedUsers, teamIndex) {
			continue
		}
		for _, ownerSpec := range owners {
			trimmed := strings.TrimSpace(ownerSpec)
			key := strings.ToLower(trimmed)
			if trimmed == "" {
				continue
			}
			if _, dup := missingSeen[key]; !dup {
				missingSeen[key] = struct{}{}
				missing = append(missing, trimmed)
			}
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return false, fmt.Sprintf("PR requires CODEOWNERS approval from %s", strings.Join(missing, ", "))
	}
	return true, ""
}

func buildCodeownersTeamIndex(teamMembers map[string][]string) map[string]map[string]struct{} {
	idx := make(map[string]map[string]struct{}, len(teamMembers))
	for rawTeam, members := range teamMembers {
		teamKey := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rawTeam), "@"))
		if teamKey == "" {
			continue
		}
		set := idx[teamKey]
		if set == nil {
			set = make(map[string]struct{}, len(members))
			idx[teamKey] = set
		}
		for _, rawMember := range members {
			login := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rawMember), "@"))
			if login != "" {
				set[login] = struct{}{}
			}
		}
	}
	return idx
}

func anyCodeownerApproved(owners []string, approvedUsers map[string]struct{}, teamIndex map[string]map[string]struct{}) bool {
	for _, rawOwner := range owners {
		norm := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rawOwner), "@"))
		if norm == "" {
			continue
		}
		if strings.Contains(norm, "/") {
			for member := range teamIndex[norm] {
				if _, ok := approvedUsers[member]; ok {
					return true
				}
			}
			continue
		}
		if _, ok := approvedUsers[norm]; ok {
			return true
		}
	}
	return false
}

func (e *Engine) requiredApprovalsForBranch(ctx context.Context, owner, repo, baseBranch string) int {
	bps, err := listBranchProtectionsCached(ctx, e.forge, owner, repo)
	if err != nil {
		e.logger.Warn("list branch protections failed during approval gate; defaulting to 1 required approval",
			"repo", owner+"/"+repo, "branch", baseBranch, "error", err)
		return 1
	}
	required := 0
	for _, bp := range bps {
		pattern := bp.RuleName
		if pattern == "" {
			pattern = bp.BranchName
		}
		if matchBranchRule(pattern, baseBranch) && bp.RequiredApprovals > required {
			required = bp.RequiredApprovals
		}
	}
	return max(required, 1)
}

type indexedPullReview struct {
	review forge.PullReview
	state  string
	index  int
}

// evaluatePullReviews computes the latest non-dismissed formal review per reviewer and checks
// that no reviewer's latest verdict is REQUEST_CHANGES and at least required reviewers APPROVED.
func evaluatePullReviews(reviews []forge.PullReview, required int) (bool, string) {
	if required < 1 {
		required = 1
	}
	ok, reason, _ := evaluatePullReviewsDetailed(reviews, required, "", false)
	return ok, reason
}

func indexLatestFormalReviews(reviews []forge.PullReview) map[string]indexedPullReview {
	latestByReviewer := make(map[string]indexedPullReview)
	for i, r := range reviews {
		if r.Dismissed {
			continue
		}
		user := strings.TrimSpace(r.User)
		if user == "" {
			continue
		}
		verdict, formal := normalizeFormalReviewState(r.State)
		if !formal {
			continue
		}
		key := strings.ToLower(user)
		cand := indexedPullReview{review: r, state: verdict, index: i}
		if cur, exists := latestByReviewer[key]; !exists || reviewIsNewer(cand, cur) {
			latestByReviewer[key] = cand
		}
	}
	return latestByReviewer
}

func isStaleApproval(commitID, headSHA string) bool {
	c := strings.TrimSpace(commitID)
	h := strings.TrimSpace(headSHA)
	return h == "" || c == "" || !strings.EqualFold(c, h)
}

func evaluatePullReviewsDetailed(reviews []forge.PullReview, required int, headSHA string, dismissStale bool) (bool, string, map[string]struct{}) {
	latestByReviewer := indexLatestFormalReviews(reviews)
	var requesters []string
	approvedUsers := make(map[string]struct{})
	staleApprovals := 0
	for key, entry := range latestByReviewer {
		switch entry.state {
		case "REQUEST_CHANGES":
			requesters = append(requesters, strings.TrimSpace(entry.review.User))
		case "APPROVED":
			if dismissStale && isStaleApproval(entry.review.CommitID, headSHA) {
				staleApprovals++
				continue
			}
			approvedUsers[key] = struct{}{}
		}
	}
	if len(requesters) > 0 {
		sort.Strings(requesters)
		return false, fmt.Sprintf("PR has changes requested by %s", strings.Join(requesters, ", ")), approvedUsers
	}
	if required > 0 && len(approvedUsers) < required {
		if dismissStale && staleApprovals > 0 {
			return false, fmt.Sprintf("PR requires %d current-commit approval(s) before enqueue (%d received, %d stale ignored)", required, len(approvedUsers), staleApprovals), approvedUsers
		}
		return false, fmt.Sprintf("PR requires %d approval(s) before enqueue (%d received)", required, len(approvedUsers)), approvedUsers
	}
	return true, "", approvedUsers
}

func normalizeFormalReviewState(raw string) (string, bool) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "APPROVED":
		return "APPROVED", true
	case "REQUEST_CHANGES", "CHANGES_REQUESTED":
		return "REQUEST_CHANGES", true
	default:
		return "", false
	}
}

func reviewIsNewer(cand, cur indexedPullReview) bool {
	cTime, curTime := cand.review.SubmittedAt, cur.review.SubmittedAt
	if !cTime.IsZero() && !curTime.IsZero() && !cTime.Equal(curTime) {
		return cTime.After(curTime)
	}
	if !cTime.IsZero() && curTime.IsZero() {
		return true
	}
	if cTime.IsZero() && !curTime.IsZero() {
		return false
	}
	if cand.review.ID != cur.review.ID {
		return cand.review.ID > cur.review.ID
	}
	return cand.index > cur.index
}
