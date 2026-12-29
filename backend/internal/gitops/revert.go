package gitops

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
)

// RevertCommitRequest describes a request to build and push an automated revert branch.
type RevertCommitRequest struct {
	Owner       string
	Repo        string
	BaseBranch  string
	CommitSHA   string
	PRNumber    int
	Reason      string
	AuthorName  string
	AuthorEmail string
}

// RevertCommitResult captures the pushed revert branch metadata.
type RevertCommitResult struct {
	RevertBranch string
	RevertSHA    string
	WasMerge     bool
}

// RevertBuilder creates and pushes a revert branch targeting a previously merged commit.
type RevertBuilder interface {
	BuildRevertBranch(ctx context.Context, req RevertCommitRequest) (RevertCommitResult, error)
}

var _ RevertBuilder = (*ExecBuilder)(nil)

var validCommitSHARegex = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

// BuildRevertBranch creates and pushes a clean revert branch for req.CommitSHA on top of req.BaseBranch.
func (b *ExecBuilder) BuildRevertBranch(ctx context.Context, req RevertCommitRequest) (RevertCommitResult, error) {
	owner, repo, baseBranch, commitSHA, err := validateRevertRequest(req)
	if err != nil {
		return RevertCommitResult{}, err
	}

	repoDir, err := b.prepareRepo(ctx, owner, repo)
	if err != nil {
		return RevertCommitResult{}, err
	}

	baseRefSpec := fmt.Sprintf("+refs/heads/%s:refs/mq/revert-base", baseBranch)
	if _, err := b.runGit(ctx, repoDir, true, "fetch", "--no-tags", "--prune", "origin", baseRefSpec); err != nil {
		return RevertCommitResult{}, fmt.Errorf("git fetch revert base %s: %w", baseBranch, err)
	}

	fullSHA, err := b.resolveRevertCommit(ctx, repoDir, commitSHA)
	if err != nil {
		return RevertCommitResult{}, err
	}

	wasMerge, err := b.isMergeCommit(ctx, repoDir, fullSHA)
	if err != nil {
		return RevertCommitResult{}, err
	}

	revertBranch := formatRevertBranchName(req.PRNumber, fullSHA)
	if _, err := b.runGit(ctx, repoDir, false, "checkout", "-B", revertBranch, "refs/mq/revert-base"); err != nil {
		return RevertCommitResult{}, fmt.Errorf("git checkout revert branch %s: %w", revertBranch, err)
	}
	b.configureBatchAuthor(ctx, repoDir, req.AuthorName, req.AuthorEmail)

	if err := b.applyRevertCommit(ctx, repoDir, fullSHA, wasMerge); err != nil {
		return RevertCommitResult{}, err
	}

	revertSHA, err := b.runGit(ctx, repoDir, false, "rev-parse", "HEAD")
	if err != nil {
		return RevertCommitResult{}, fmt.Errorf("rev-parse revert HEAD: %w", err)
	}
	revertSHA = strings.TrimSpace(revertSHA)

	if _, err := b.runGit(ctx, repoDir, true, "push", "--force", "origin", fmt.Sprintf("HEAD:refs/heads/%s", revertBranch)); err != nil {
		return RevertCommitResult{}, fmt.Errorf("git push revert branch %s: %w", revertBranch, err)
	}

	return RevertCommitResult{
		RevertBranch: revertBranch,
		RevertSHA:    revertSHA,
		WasMerge:     wasMerge,
	}, nil
}

func validateRevertRequest(req RevertCommitRequest) (owner, repo, baseBranch, commitSHA string, err error) {
	owner = strings.TrimSpace(req.Owner)
	repo = strings.TrimSpace(req.Repo)
	baseBranch = strings.TrimSpace(req.BaseBranch)
	commitSHA = strings.TrimSpace(req.CommitSHA)
	if owner == "" || repo == "" || baseBranch == "" {
		return "", "", "", "", errors.New("gitops: owner, repo, and base_branch are required")
	}
	if strings.HasPrefix(baseBranch, "-") || strings.ContainsAny(baseBranch, " \t\r\n\x00") {
		return "", "", "", "", fmt.Errorf("gitops: invalid base branch %q", req.BaseBranch)
	}
	if !validCommitSHARegex.MatchString(commitSHA) {
		return "", "", "", "", fmt.Errorf("gitops: invalid commit sha %q", req.CommitSHA)
	}
	return owner, repo, baseBranch, commitSHA, nil
}

func (b *ExecBuilder) resolveRevertCommit(ctx context.Context, repoDir, commitSHA string) (string, error) {
	spec := commitSHA + "^{commit}"
	fullSHA, err := b.runGit(ctx, repoDir, false, "rev-parse", "--verify", spec)
	if err == nil {
		return strings.TrimSpace(fullSHA), nil
	}
	if _, fetchErr := b.runGit(ctx, repoDir, true, "fetch", "--no-tags", "origin", commitSHA); fetchErr != nil {
		return "", fmt.Errorf("git fetch commit %s: %w", commitSHA, fetchErr)
	}
	fullSHA, err = b.runGit(ctx, repoDir, false, "rev-parse", "--verify", spec)
	if err != nil {
		return "", fmt.Errorf("git verify commit %s: %w", commitSHA, err)
	}
	return strings.TrimSpace(fullSHA), nil
}

func (b *ExecBuilder) isMergeCommit(ctx context.Context, repoDir, fullSHA string) (bool, error) {
	out, err := b.runGit(ctx, repoDir, false, "rev-list", "--parents", "-n", "1", fullSHA)
	if err != nil {
		return false, fmt.Errorf("git rev-list parents for %s: %w", fullSHA, err)
	}
	return len(strings.Fields(out)) > 2, nil
}

func (b *ExecBuilder) applyRevertCommit(ctx context.Context, repoDir, fullSHA string, wasMerge bool) error {
	args := []string{"revert", "--no-edit"}
	if wasMerge {
		args = append(args, "-m", "1")
	}
	args = append(args, fullSHA)
	if out, err := b.runGit(ctx, repoDir, false, args...); err != nil {
		_, _ = b.runGit(ctx, repoDir, false, "revert", "--abort")
		_, _ = b.runGit(ctx, repoDir, false, "reset", "--hard", "HEAD")
		_, _ = b.runGit(ctx, repoDir, false, "clean", "-fd")
		return fmt.Errorf("%w: %s", domain.ErrMergeConflict, summarizeGitConflict(out, err))
	}
	return nil
}

func formatRevertBranchName(prNumber int, fullSHA string) string {
	shortSHA := fullSHA
	if len(shortSHA) > 7 {
		shortSHA = shortSHA[:7]
	}
	if prNumber > 0 {
		return fmt.Sprintf("revert/pr-%d-%s", prNumber, shortSHA)
	}
	return fmt.Sprintf("revert/%s", shortSHA)
}
