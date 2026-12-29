package resolver

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
)

// RebaseResolverConfig configures RebaseFirstResolver.
type RebaseResolverConfig struct {
	Enabled         bool
	WorkDir         string
	BaseURL         string
	RemoteURLFunc   func(repoFullName string) string
	Token           string
	TokenProvider   func(context.Context) (string, error)
	PRRefFormat     string
	GitAuthUsername string
	AuthorName      string
	AuthorEmail     string
	Timeout         time.Duration
	GitBin          string
}

// RebaseFirstResolver attempts a clean `git rebase` onto req.BaseSHA in an isolated temp worktree
// before falling back or ejecting on merge conflict.
type RebaseFirstResolver struct {
	RebaseResolverConfig
}

// NewRebaseFirstResolver constructs a RebaseFirstResolver from cfg.
func NewRebaseFirstResolver(cfg RebaseResolverConfig) *RebaseFirstResolver {
	return &RebaseFirstResolver{RebaseResolverConfig: cfg}
}

// Name returns the stable identifier for the rebase-first conflict resolver.
func (*RebaseFirstResolver) Name() string {
	return "rebase-first"
}

// CanResolve validates that rebase-first resolution is enabled and inputs are safe (non-fork PR).
func (r *RebaseFirstResolver) CanResolve(_ context.Context, req Request) (bool, string) {
	if r == nil || !r.Enabled {
		return false, "rebase-first conflict resolver is disabled"
	}
	if r.RemoteURLFunc == nil && strings.TrimSpace(r.BaseURL) == "" {
		return false, "forge base URL is not configured"
	}
	owner, repo, ok := splitRepoName(req.RepoFullName)
	if !ok || owner == "" || repo == "" {
		return false, "invalid repository full name"
	}
	if headRepo := strings.TrimSpace(req.HeadRepoFullName); headRepo != "" && !strings.EqualFold(headRepo, strings.TrimSpace(req.RepoFullName)) {
		return false, fmt.Sprintf("fork pull requests (%s -> %s) are not eligible for automated rebase", headRepo, req.RepoFullName)
	}
	if req.PRNumber <= 0 || strings.TrimSpace(req.BaseBranch) == "" || strings.TrimSpace(req.HeadBranch) == "" {
		return false, "pull request number, base branch, and head branch are required"
	}
	if strings.TrimSpace(req.BaseSHA) == "" || strings.TrimSpace(req.HeadSHA) == "" {
		return false, "base and head SHAs are required"
	}
	return true, ""
}

func (r *RebaseFirstResolver) prepareRebaseWorktree(
	runCtx context.Context,
	g gitExecConfig,
	tmpDir string,
	req Request,
) (Result, bool, error) {
	if _, err := g.runGit(runCtx, tmpDir, false, "init", "--quiet"); err != nil {
		return Result{Resolved: false, Summary: err.Error()}, false, err
	}
	if _, err := g.runGit(runCtx, tmpDir, false, "remote", "add", "origin", g.resolveRemoteURL(req.RepoFullName)); err != nil {
		return Result{Resolved: false, Summary: err.Error()}, false, err
	}
	_, _ = g.runGit(runCtx, tmpDir, false, "config", "user.name", defaultStr(r.AuthorName, defaultAuthorName))
	_, _ = g.runGit(runCtx, tmpDir, false, "config", "user.email", defaultStr(r.AuthorEmail, defaultAuthorEmail))

	baseSpec := fmt.Sprintf("+refs/heads/%s:refs/mq/base", req.BaseBranch)
	headSpec := fmt.Sprintf("+refs/heads/%s:refs/mq/head", req.HeadBranch)
	if _, err := g.runGit(runCtx, tmpDir, true, "fetch", "--no-tags", "origin", baseSpec, headSpec); err != nil {
		prSpec := fmt.Sprintf("+%s:refs/mq/head", fmt.Sprintf(defaultStr(r.PRRefFormat, defaultPRRefFormat), req.PRNumber))
		if _, fbErr := g.runGit(runCtx, tmpDir, true, "fetch", "--no-tags", "origin", baseSpec, prSpec); fbErr != nil {
			return Result{Resolved: false, Summary: fbErr.Error()}, false, fbErr
		}
	}
	actualBase, err := g.runGit(runCtx, tmpDir, false, "rev-parse", "refs/mq/base")
	if err != nil {
		return Result{Resolved: false, Summary: err.Error()}, false, err
	}
	if !strings.EqualFold(actualBase, strings.TrimSpace(req.BaseSHA)) {
		return Result{Resolved: false, SkippedBy: "base_moved", Summary: "base branch moved before rebase"}, false, nil
	}
	actualHead, err := g.runGit(runCtx, tmpDir, false, "rev-parse", "refs/mq/head")
	if err != nil {
		return Result{Resolved: false, Summary: err.Error()}, false, err
	}
	if !strings.EqualFold(actualHead, strings.TrimSpace(req.HeadSHA)) {
		return Result{Resolved: false, SkippedBy: "head_moved", Summary: "head branch moved before rebase"}, false, nil
	}
	if _, err := g.runGit(runCtx, tmpDir, false, "checkout", "-B", "mq-rebase", req.HeadSHA); err != nil {
		return Result{Resolved: false, Summary: err.Error()}, false, err
	}
	return Result{}, true, nil
}

// Resolve attempts a clean git rebase of req.HeadSHA onto req.BaseSHA and pushes with --force-with-lease.
func (r *RebaseFirstResolver) Resolve(ctx context.Context, req Request) (Result, error) {
	if ok, reason := r.CanResolve(ctx, req); !ok {
		return Result{Resolved: false, SkippedBy: "disabled_or_invalid", Summary: reason}, nil
	}
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = defaultResolveTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	base := strings.TrimSpace(r.WorkDir)
	if base != "" {
		if err := os.MkdirAll(base, 0o750); err != nil {
			return Result{Resolved: false, Summary: err.Error()}, err
		}
	}
	tmpDir, err := os.MkdirTemp(base, "mq-rebase-*")
	if err != nil {
		return Result{Resolved: false, Summary: err.Error()}, err
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	g := gitExecConfig{
		GitBin:          r.GitBin,
		Token:           r.Token,
		TokenProvider:   r.TokenProvider,
		GitAuthUsername: r.GitAuthUsername,
		BaseURL:         r.BaseURL,
		RemoteURLFunc:   r.RemoteURLFunc,
	}
	if res, ready, err := r.prepareRebaseWorktree(runCtx, g, tmpDir, req); !ready {
		return res, err
	}

	if _, rebaseErr := g.runGit(runCtx, tmpDir, false, "rebase", req.BaseSHA); rebaseErr != nil {
		_, _ = g.runGit(runCtx, tmpDir, false, "rebase", "--abort")
		return Result{
			Resolved:  false,
			SkippedBy: "rebase_conflict",
			Summary:   fmt.Sprintf("clean git rebase onto %s conflicted", req.BaseBranch),
		}, nil
	}
	if _, checkErr := g.runGit(runCtx, tmpDir, false, "diff", "--check", req.BaseSHA+"..HEAD"); checkErr != nil {
		return Result{Resolved: false, SkippedBy: "conflict_markers_remaining", Summary: checkErr.Error()}, nil
	}
	newHead, err := g.runGit(runCtx, tmpDir, false, "rev-parse", "HEAD")
	if err != nil {
		return Result{Resolved: false, Summary: err.Error()}, err
	}
	if strings.EqualFold(newHead, strings.TrimSpace(req.HeadSHA)) {
		return Result{Resolved: false, SkippedBy: "no_change", Summary: "rebase produced no new commit"}, nil
	}
	lease := fmt.Sprintf("--force-with-lease=refs/heads/%s:%s", req.HeadBranch, req.HeadSHA)
	if _, err := g.runGit(runCtx, tmpDir, true, "push", lease, "origin", "HEAD:refs/heads/"+req.HeadBranch); err != nil {
		return Result{Resolved: false, Summary: err.Error()}, err
	}
	return Result{
		Resolved: true,
		NewHead:  newHead,
		Summary:  fmt.Sprintf("Cleanly rebased PR #%d onto %s (%s)", req.PRNumber, req.BaseBranch, shortHex(req.BaseSHA)),
	}, nil
}

// ChainResolver executes multiple ConflictResolvers in order, returning the first successful resolution.
type ChainResolver struct {
	Resolvers []ConflictResolver
}

// Name returns a composite name describing the chained resolvers.
func (c *ChainResolver) Name() string {
	names := make([]string, 0, len(c.Resolvers))
	for _, r := range c.Resolvers {
		if r != nil {
			names = append(names, r.Name())
		}
	}
	if len(names) == 0 {
		return "chain(empty)"
	}
	return "chain(" + strings.Join(names, "->") + ")"
}

// CanResolve reports true if any resolver in the chain can attempt req.
func (c *ChainResolver) CanResolve(ctx context.Context, req Request) (bool, string) {
	var reasons []string
	for _, r := range c.Resolvers {
		if r == nil {
			continue
		}
		if ok, _ := r.CanResolve(ctx, req); ok {
			return true, ""
		} else if _, reason := r.CanResolve(ctx, req); reason != "" {
			reasons = append(reasons, r.Name()+": "+reason)
		}
	}
	if len(reasons) == 0 {
		return false, "no conflict resolvers configured"
	}
	return false, strings.Join(reasons, "; ")
}

// Resolve tries each eligible resolver in sequence until one succeeds.
func (c *ChainResolver) Resolve(ctx context.Context, req Request) (Result, error) {
	var lastRes Result
	var lastErr error
	for _, r := range c.Resolvers {
		if r == nil {
			continue
		}
		if ok, _ := r.CanResolve(ctx, req); !ok {
			continue
		}
		res, err := r.Resolve(ctx, req)
		if err == nil && res.Resolved {
			return res, nil
		}
		lastRes = res
		lastErr = err
	}
	return lastRes, lastErr
}

func shortHex(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}
