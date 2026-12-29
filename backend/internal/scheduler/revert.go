package scheduler

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/gitops"
)

var validCommitSHARe = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

// RevertPRResult captures the created revert branch and Forge pull request metadata.
type RevertPRResult struct {
	RepoFullName    string
	BaseBranch      string
	RevertedSHA     string
	RevertBranch    string
	RevertCommitSHA string
	PRNumber        int
	PRURL           string
	Title           string
}

// CreateRevertPR creates a revert branch against the repository's default branch via gitops,
// pushes it, and opens a Forge pull request targeting defaultBranch.
func (e *Engine) CreateRevertPR(
	ctx context.Context,
	owner, repo, commitSHA string,
	prNumber int,
	reason string,
) (RevertPRResult, error) {
	sha := strings.TrimSpace(commitSHA)
	if !validCommitSHARe.MatchString(sha) {
		return RevertPRResult{}, fmt.Errorf("%w: commit_sha must be a 7-64 character hexadecimal SHA", domain.ErrInvalidPolicy)
	}
	if prNumber < 0 {
		return RevertPRResult{}, fmt.Errorf("%w: pr_number must be non-negative", domain.ErrInvalidPolicy)
	}
	revertBuilder, ok := e.gitBuilder.(gitops.RevertBuilder)
	if !ok || e.gitBuilder == nil {
		return RevertPRResult{}, fmt.Errorf("%w: git revert workspace builder is unavailable", domain.ErrServiceUnavailable)
	}
	fullName := owner + "/" + repo
	mu := e.repoMutex(fullName)
	mu.Lock()
	defer mu.Unlock()

	repoInfo, err := e.forge.GetRepo(ctx, owner, repo)
	if err != nil {
		return RevertPRResult{}, fmt.Errorf("get repo %s: %w", fullName, err)
	}
	defaultBranch := strings.TrimSpace(repoInfo.DefaultBranch)
	if defaultBranch == "" {
		defaultBranch = "main"
	}

	botLogin := "merge-queue-bot"
	if u, ready := e.BotUser(); ready && strings.TrimSpace(u.Login) != "" {
		botLogin = strings.TrimSpace(u.Login)
	}

	buildRes, err := revertBuilder.BuildRevertBranch(ctx, gitops.RevertCommitRequest{
		Owner:       owner,
		Repo:        repo,
		BaseBranch:  defaultBranch,
		CommitSHA:   sha,
		PRNumber:    prNumber,
		Reason:      strings.TrimSpace(reason),
		AuthorName:  botLogin,
		AuthorEmail: botLogin + "@noreply.localhost",
	})
	if err != nil {
		return RevertPRResult{}, err
	}

	short := shortSHA(sha)
	title := fmt.Sprintf("Revert %s", short)
	if prNumber > 0 {
		title = fmt.Sprintf("Revert PR #%d (%s)", prNumber, short)
	}
	var body strings.Builder
	fmt.Fprintf(&body, "Reverts commit `%s` on `%s`.", sha, defaultBranch)
	if prNumber > 0 {
		fmt.Fprintf(&body, "\n\n- **Original PR**: #%d", prNumber)
	}
	if r := strings.TrimSpace(reason); r != "" {
		fmt.Fprintf(&body, "\n- **Reason**: %s", r)
	}
	if actor := strings.TrimSpace(auth.ActorUsername(ctx)); actor != "" {
		fmt.Fprintf(&body, "\n- **Requested by**: `%s`", actor)
	}
	body.WriteString("\n\nOpened automatically by MergeRail revert workflow.")

	pr, err := e.forge.CreatePull(ctx, owner, repo, title, body.String(), buildRes.RevertBranch, defaultBranch, nil)
	if err != nil {
		return RevertPRResult{}, fmt.Errorf("create revert pull request: %w", err)
	}

	_ = e.store.AppendEvent(ctx, domain.AuditEvent{
		RepoFullName: fullName,
		PRNumber:     pr.Number,
		Kind:         string(domain.QueueEventRevertPRCreated),
		HeadSHA:      buildRes.RevertSHA,
		Actor:        auth.ActorUsername(ctx),
		Message:      fmt.Sprintf("Opened revert PR #%d for commit %s", pr.Number, short),
		MessageKey:   "event_msg.revert_pr_created",
		MessageParams: map[string]string{
			"sha": short,
			"pr":  strconv.Itoa(pr.Number),
		},
	})

	return RevertPRResult{
		RepoFullName:    fullName,
		BaseBranch:      defaultBranch,
		RevertedSHA:     sha,
		RevertBranch:    buildRes.RevertBranch,
		RevertCommitSHA: buildRes.RevertSHA,
		PRNumber:        pr.Number,
		PRURL:           e.publicForgeURL(pr.HTMLURL),
		Title:           pr.Title,
	}, nil
}
