package gitops

import (
	"context"
	"fmt"
	"strings"
)

// CarryForwardRequest specifies parameters to merge-forward/rebase a green disjoint-lane
// candidate onto a newer base commit without losing verified lane isolation.
type CarryForwardRequest struct {
	Owner         string
	Repo          string
	BaseBranch    string
	OldBaseSHA    string
	NewBaseSHA    string
	CandidateRef  string // e.g. "refs/heads/mq-batch-..." or "refs/heads/<pr-head-branch>"
	TargetBranch  string // branch name to push updated head to
	CandidateSHA  string
	AuthorName    string
	AuthorEmail   string
	CommitMessage string
}

// DisjointLaneCarrier is an optional gitops capability used when lane_carry_green_on_disjoint_base
// is enabled to verify changed base files and carry a green candidate forward onto a disjoint base advance.
type DisjointLaneCarrier interface {
	DiffChangedFiles(ctx context.Context, owner, repo, baseBranch, oldBase, newBase string) ([]string, error)
	CarryForwardCandidate(ctx context.Context, req CarryForwardRequest) (string, error)
}

var _ DisjointLaneCarrier = (*ExecBuilder)(nil)

// DiffChangedFiles fetches baseBranch into the local repo mirror and returns every file path
// modified between oldBase and newBase via `git diff --name-only oldBase..newBase`.
func (b *ExecBuilder) DiffChangedFiles(ctx context.Context, owner, repo, baseBranch, oldBase, newBase string) ([]string, error) {
	dir, err := b.prepareRepo(ctx, owner, repo)
	if err != nil {
		return nil, err
	}
	refSpec := fmt.Sprintf("+refs/heads/%s:refs/mq/base-latest", strings.TrimSpace(baseBranch))
	if _, err := b.runGit(ctx, dir, true, "fetch", "--no-tags", "origin", refSpec); err != nil {
		return nil, fmt.Errorf("fetch base for disjoint diff: %w", err)
	}
	out, err := b.runGit(ctx, dir, false, "diff", "--name-only", strings.TrimSpace(oldBase)+".."+strings.TrimSpace(newBase))
	if err != nil {
		return nil, fmt.Errorf("git diff --name-only %s..%s: %w", oldBase, newBase, err)
	}
	if strings.TrimSpace(out) == "" {
		return nil, nil
	}
	lines := strings.Split(out, "\n")
	files := make([]string, 0, len(lines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			files = append(files, trimmed)
		}
	}
	return files, nil
}

// CarryForwardCandidate rebases or cleanly merges-forward a disjoint lane candidate onto NewBaseSHA
// and force-with-lease pushes it to TargetBranch, returning the resulting commit SHA.
func (b *ExecBuilder) CarryForwardCandidate(ctx context.Context, req CarryForwardRequest) (string, error) {
	dir, err := b.prepareRepo(ctx, req.Owner, req.Repo)
	if err != nil {
		return "", err
	}
	candRef := strings.TrimSpace(req.CandidateRef)
	if candRef == "" {
		candRef = "refs/heads/" + strings.TrimSpace(req.TargetBranch)
	}
	baseSpec := fmt.Sprintf("+refs/heads/%s:refs/mq/new-base", strings.TrimSpace(req.BaseBranch))
	candSpec := fmt.Sprintf("+%s:refs/mq/carry-cand", candRef)
	if _, err := b.runGit(ctx, dir, true, "fetch", "--no-tags", "origin", baseSpec, candSpec); err != nil {
		return "", fmt.Errorf("fetch refs for lane carry-forward: %w", err)
	}
	actualBase, err := b.runGit(ctx, dir, false, "rev-parse", "refs/mq/new-base")
	if err != nil || !strings.EqualFold(strings.TrimSpace(actualBase), strings.TrimSpace(req.NewBaseSHA)) {
		return "", fmt.Errorf("new base ref moved before carry-forward (expected %s, got %s)", req.NewBaseSHA, actualBase)
	}
	actualCand, err := b.runGit(ctx, dir, false, "rev-parse", "refs/mq/carry-cand")
	if err != nil || !strings.EqualFold(strings.TrimSpace(actualCand), strings.TrimSpace(req.CandidateSHA)) {
		return "", fmt.Errorf("candidate ref moved before carry-forward (expected %s, got %s)", req.CandidateSHA, actualCand)
	}
	b.configureBatchAuthor(ctx, dir, req.AuthorName, req.AuthorEmail)
	if _, err := b.runGit(ctx, dir, false, "checkout", "-B", "mq-carry-forward", req.CandidateSHA); err != nil {
		return "", fmt.Errorf("checkout candidate for carry-forward: %w", err)
	}

	// Attempt clean rebase onto newBase first; fall back to clean no-ff merge-forward if needed.
	rebased := false
	if strings.TrimSpace(req.OldBaseSHA) != "" {
		if _, err := b.runGit(ctx, dir, false, "rebase", "--onto", req.NewBaseSHA, req.OldBaseSHA, "HEAD"); err == nil {
			rebased = true
		} else {
			_, _ = b.runGit(ctx, dir, false, "rebase", "--abort")
			_, _ = b.runGit(ctx, dir, false, "checkout", "-B", "mq-carry-forward", req.CandidateSHA)
		}
	}
	if !rebased {
		msg := strings.TrimSpace(req.CommitMessage)
		if msg == "" {
			msg = fmt.Sprintf("Carry forward disjoint lane candidate onto %s", req.BaseBranch)
		}
		if _, err := b.runGit(ctx, dir, false, "merge", "--no-ff", "--no-edit", "--no-verify", "-m", msg, req.NewBaseSHA); err != nil {
			_, _ = b.runGit(ctx, dir, false, "merge", "--abort")
			return "", fmt.Errorf("carry-forward conflicted against %s: %w", req.NewBaseSHA, err)
		}
	}

	newHead, err := b.runGit(ctx, dir, false, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("rev-parse carried head: %w", err)
	}
	newHead = strings.TrimSpace(newHead)
	targetRef := "refs/heads/" + strings.TrimSpace(req.TargetBranch)
	lease := fmt.Sprintf("--force-with-lease=%s:%s", targetRef, strings.TrimSpace(req.CandidateSHA))
	if _, err := b.runGit(ctx, dir, true, "push", lease, "origin", "HEAD:"+targetRef); err != nil {
		return "", fmt.Errorf("push carried candidate %s: %w", req.TargetBranch, err)
	}
	return newHead, nil
}
