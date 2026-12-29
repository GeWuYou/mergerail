package scheduler

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

func manualRetryBypassKey(fullName string, prNumber int) string {
	return strings.ToLower(strings.TrimSpace(fullName)) + "#" + strconv.Itoa(prNumber)
}

func (e *Engine) markManualRetryBypass(fullName string, prNumber int, headSHA string) {
	sha := strings.TrimSpace(headSHA)
	if sha == "" {
		return
	}
	e.manualRetryBypassMu.Lock()
	if e.manualRetryBypass == nil {
		e.manualRetryBypass = make(map[string]string)
	}
	e.manualRetryBypass[manualRetryBypassKey(fullName, prNumber)] = sha
	e.manualRetryBypassMu.Unlock()
}

func (e *Engine) hasManualRetryBypass(fullName string, prNumber int, headSHA string) bool {
	sha := strings.TrimSpace(headSHA)
	if sha == "" {
		return false
	}
	e.manualRetryBypassMu.Lock()
	defer e.manualRetryBypassMu.Unlock()
	if e.manualRetryBypass == nil {
		return false
	}
	recorded, ok := e.manualRetryBypass[manualRetryBypassKey(fullName, prNumber)]
	return ok && strings.EqualFold(recorded, sha)
}

func (e *Engine) clearManualRetryBypass(fullName string, prNumber int) {
	e.manualRetryBypassMu.Lock()
	if e.manualRetryBypass != nil {
		delete(e.manualRetryBypass, manualRetryBypassKey(fullName, prNumber))
	}
	e.manualRetryBypassMu.Unlock()
}

type repoActionRunsCache struct {
	loaded bool
	runs   []forge.ActionRun
	err    error
}

func (c *repoActionRunsCache) get(ctx context.Context, fc forge.Client, owner, repo string) ([]forge.ActionRun, error) {
	if !c.loaded {
		c.loaded = true
		c.runs, c.err = listActionRunsCached(ctx, fc, owner, repo, 30)
	}
	return c.runs, c.err
}

// isHeadCIDefinitivelyFailed checks whether pr.HeadSHA has a definitively failed CI verdict
// (completed failed/timed_out/cancelled latest Actions run or failed/error latest commit status)
// with no active/pending CI currently running. When required checks are configured via
// branch_protection or explicit mode, only required checks/workflows are evaluated so failures
// in non-required/advisory checks never suppress enrollment. Transient forge errors fail open.
func (e *Engine) isHeadCIDefinitivelyFailed(
	ctx context.Context,
	owner, repo string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
	runsCache *repoActionRunsCache,
) (bool, string) {
	headSHA := strings.TrimSpace(pr.HeadSHA)
	if headSHA == "" {
		return false, ""
	}
	var requiredContexts []string
	if len(eff.PreEnqueueRequiredChecks) > 0 {
		requiredContexts = append([]string(nil), eff.PreEnqueueRequiredChecks...)
	} else {
		var reqErr error
		requiredContexts, reqErr = resolveRequiredCheckContexts(ctx, e.forge, owner, repo, pr.BaseBranch, eff)
		if reqErr != nil {
			e.logger.Debug("pre-enqueue required checks lookup failed; failing open", "repo", owner+"/"+repo, "pr", pr.Number, "error", reqErr)
			return false, ""
		}
	}
	if len(requiredContexts) > 0 {
		return e.isRequiredHeadCIDefinitivelyFailed(ctx, owner, repo, pr, headSHA, requiredContexts, runsCache)
	}

	runs, runsErr := runsCache.get(ctx, e.forge, owner, repo)
	if runsErr == nil {
		if active, failed, reason := evaluateHeadActionRuns(runs, headSHA); active {
			return false, ""
		} else if failed {
			return true, reason
		}
	} else {
		e.logger.Debug("pre-enqueue actions run lookup failed; continuing with commit status", "repo", owner+"/"+repo, "pr", pr.Number, "error", runsErr)
	}

	combined, statusErr := e.forge.GetCombinedStatus(ctx, owner, repo, headSHA)
	if statusErr != nil {
		e.logger.Debug("pre-enqueue commit status lookup failed; failing open", "repo", owner+"/"+repo, "pr", pr.Number, "error", statusErr)
		return false, ""
	}
	return evaluateHeadCommitStatus(combined)
}

func (e *Engine) isRequiredHeadCIDefinitivelyFailed(
	ctx context.Context,
	owner, repo string,
	pr forge.PullRequest,
	headSHA string,
	requiredContexts []string,
	runsCache *repoActionRunsCache,
) (bool, string) {
	combined, statusErr := e.forge.GetCombinedStatus(ctx, owner, repo, headSHA)
	runs, runsErr := runsCache.get(ctx, e.forge, owner, repo)
	if statusErr != nil && runsErr != nil {
		e.logger.Debug("pre-enqueue required CI lookup failed; failing open", "repo", owner+"/"+repo, "pr", pr.Number, "status_err", statusErr, "runs_err", runsErr)
		return false, ""
	}

	var matchedStatuses []forge.CommitStatus
	var failedStatusReason string
	if statusErr == nil {
		var pending bool
		matchedStatuses, pending, failedStatusReason = evaluateRequiredHeadStatuses(combined.Statuses, requiredContexts)
		if pending {
			return false, ""
		}
	}
	if runsErr == nil {
		reqRuns := filterRequiredActionRuns(latestPRRunsByWorkflow(runs, headSHA), requiredContexts, matchedStatuses)
		active, failed, reason := evaluateFilteredHeadRuns(reqRuns)
		if active {
			return false, ""
		}
		if failedStatusReason != "" {
			return true, failedStatusReason
		}
		if failed {
			return true, reason
		}
		return false, ""
	}
	if failedStatusReason != "" {
		return true, failedStatusReason
	}
	return false, ""
}

func evaluateRequiredHeadStatuses(statuses []forge.CommitStatus, requiredContexts []string) ([]forge.CommitStatus, bool, string) {
	statusByCtx, _ := indexLatestCommitStatuses(statuses)
	matched := make([]forge.CommitStatus, 0, len(requiredContexts))
	failedReason := ""
	for _, reqCtx := range requiredContexts {
		st, ok := findStatus(statusByCtx, reqCtx)
		if !ok {
			continue
		}
		matched = append(matched, st)
		if isPendingCommitStatus(st.Status) {
			return matched, true, ""
		}
		if failedReason == "" && isFailureStatus(st.Status) {
			failedReason = fmt.Sprintf("PR head CI is currently failing (%s=%s)", reqCtx, st.Status)
		}
	}
	return matched, false, failedReason
}

func evaluateFilteredHeadRuns(reqRuns []forge.ActionRun) (active bool, failed bool, reason string) {
	for _, r := range reqRuns {
		if isActiveRunStatus(r.Status) {
			return true, false, ""
		}
	}
	for _, r := range reqRuns {
		if strings.EqualFold(r.Status, "completed") && isFailedConclusion(r.Conclusion) {
			return false, true, fmt.Sprintf("PR head CI is currently failing (Actions run #%d concluded with %s)", r.RunNumber, r.Conclusion)
		}
	}
	return false, false, ""
}

func evaluateHeadActionRuns(runs []forge.ActionRun, headSHA string) (active bool, failed bool, reason string) {
	prRuns := latestPRRunsByWorkflow(runs, headSHA)
	for _, r := range prRuns {
		if isActiveRunStatus(r.Status) {
			return true, false, ""
		}
	}
	for _, r := range prRuns {
		if strings.EqualFold(r.Status, "completed") && isFailedConclusion(r.Conclusion) {
			return false, true, fmt.Sprintf("PR head CI is currently failing (Actions run #%d concluded with %s)", r.RunNumber, r.Conclusion)
		}
	}
	return false, false, ""
}

func evaluateHeadCommitStatus(combined forge.CombinedStatus) (bool, string) {
	statusByCtx, _ := indexLatestCommitStatuses(combined.Statuses)
	if len(statusByCtx) == 0 {
		if isFailureStatus(combined.State) {
			return true, fmt.Sprintf("PR head CI is currently failing (combined status %s)", combined.State)
		}
		return false, ""
	}
	for _, st := range statusByCtx {
		if isPendingCommitStatus(st.Status) {
			return false, ""
		}
	}
	for ctxName, st := range statusByCtx {
		if isFailureStatus(st.Status) {
			return true, fmt.Sprintf("PR head CI is currently failing (%s=%s)", ctxName, st.Status)
		}
	}
	return false, ""
}

func isActiveRunStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "queued", "in_progress", "waiting":
		return true
	default:
		return false
	}
}

func isPendingCommitStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "pending", "queued", "in_progress", "running", "waiting":
		return true
	default:
		return false
	}
}

func (e *Engine) shouldBlockPreEnqueueCI(
	ctx context.Context,
	owner, repo, fullName string,
	eff domain.EffectivePolicy,
	pr forge.PullRequest,
	rulePreChecks []string,
	runsCache *repoActionRunsCache,
	ineligibleReason map[int]string,
) bool {
	preChecks := mergeUniqueCI(eff.PreEnqueueRequiredChecks, rulePreChecks)
	if len(preChecks) > 0 {
		if e.hasManualRetryBypass(fullName, pr.Number, pr.HeadSHA) {
			return false
		}
		ok, reason := e.evaluatePreEnqueueRequiredChecks(ctx, owner, repo, pr, preChecks, runsCache)
		if !ok {
			ineligibleReason[pr.Number] = reason
			return true
		}
		return false
	}
	return e.shouldSkipAutoReadyFailedHead(ctx, owner, repo, fullName, eff, pr, runsCache, ineligibleReason)
}

func (e *Engine) evaluatePreEnqueueRequiredChecks(
	ctx context.Context,
	owner, repo string,
	pr forge.PullRequest,
	preChecks []string,
	runsCache *repoActionRunsCache,
) (bool, string) {
	headSHA := strings.TrimSpace(pr.HeadSHA)
	if headSHA == "" {
		return false, "PR head commit SHA is missing for pre-enqueue check evaluation"
	}
	combined, statusErr := e.forge.GetCombinedStatus(ctx, owner, repo, headSHA)
	runs, runsErr := runsCache.get(ctx, e.forge, owner, repo)
	if statusErr != nil && runsErr != nil {
		e.logger.Warn("pre-enqueue required checks lookup failed; blocking enqueue",
			"repo", owner+"/"+repo, "pr", pr.Number, "status_err", statusErr, "runs_err", runsErr)
		return false, "unable to verify pre-enqueue required checks"
	}
	statusByCtx := map[string]forge.CommitStatus{}
	if statusErr == nil {
		statusByCtx, _ = indexLatestCommitStatuses(combined.Statuses)
	}
	var prRuns []forge.ActionRun
	if runsErr == nil {
		prRuns = latestPRRunsByWorkflow(runs, headSHA)
	}
	var matchedStatuses []forge.CommitStatus
	var missing []string
	var pending []string
	for _, reqCtx := range preChecks {
		st, matched, state, failReason := evaluateSinglePreEnqueueCheck(reqCtx, statusByCtx, prRuns)
		if matched {
			matchedStatuses = append(matchedStatuses, st)
		}
		switch state {
		case preCheckFailed:
			return false, failReason
		case preCheckPending:
			pending = append(pending, reqCtx)
		case preCheckMissing:
			missing = append(missing, reqCtx)
		}
	}
	if runsErr == nil {
		if reason := preEnqueueFilteredRunBlockReason(prRuns, preChecks, matchedStatuses); reason != "" {
			return false, reason
		}
	}
	if len(pending) > 0 {
		return false, fmt.Sprintf("waiting for pre-enqueue required check(s): %s", strings.Join(pending, ", "))
	}
	if len(missing) > 0 {
		return false, fmt.Sprintf("missing pre-enqueue required check(s): %s", strings.Join(missing, ", "))
	}
	return true, ""
}

type preCheckOutcome int

const (
	preCheckPassed preCheckOutcome = iota
	preCheckPending
	preCheckMissing
	preCheckFailed
)

func evaluateSinglePreEnqueueCheck(
	reqCtx string,
	statusByCtx map[string]forge.CommitStatus,
	prRuns []forge.ActionRun,
) (forge.CommitStatus, bool, preCheckOutcome, string) {
	if st, ok := findStatus(statusByCtx, reqCtx); ok {
		if isFailureStatus(st.Status) {
			return st, true, preCheckFailed, fmt.Sprintf("pre-enqueue required check %q failed (%s)", reqCtx, st.Status)
		}
		if isPendingCommitStatus(st.Status) || !strings.EqualFold(st.Status, "success") {
			return st, true, preCheckPending, ""
		}
		return st, true, preCheckPassed, ""
	}
	matchedRuns := filterRequiredActionRuns(prRuns, []string{reqCtx}, nil)
	if len(matchedRuns) == 0 {
		return forge.CommitStatus{}, false, preCheckMissing, ""
	}
	active, failed, reason := evaluateFilteredHeadRuns(matchedRuns)
	if failed {
		return forge.CommitStatus{}, false, preCheckFailed, fmt.Sprintf("pre-enqueue required check %q failed: %s", reqCtx, reason)
	}
	if active || !allRunsCompletedSuccess(matchedRuns) {
		return forge.CommitStatus{}, false, preCheckPending, ""
	}
	return forge.CommitStatus{}, false, preCheckPassed, ""
}

func allRunsCompletedSuccess(runs []forge.ActionRun) bool {
	for _, r := range runs {
		if !strings.EqualFold(r.Status, "completed") || !strings.EqualFold(r.Conclusion, "success") {
			return false
		}
	}
	return true
}

func preEnqueueFilteredRunBlockReason(prRuns []forge.ActionRun, preChecks []string, matchedStatuses []forge.CommitStatus) string {
	reqRuns := filterRequiredActionRuns(prRuns, preChecks, matchedStatuses)
	active, failed, reason := evaluateFilteredHeadRuns(reqRuns)
	if failed {
		return fmt.Sprintf("pre-enqueue required check failed: %s", reason)
	}
	if active {
		return fmt.Sprintf("waiting for pre-enqueue required checks: %s", strings.Join(preChecks, ", "))
	}
	return ""
}

// isolateBatchCandidatesByAuthorClass prevents mixing configured bot_authors PRs into
// the same batch as non-bot (human) PRs. The lead PR determines whether the batch is
// human-only or bot-only.
func isolateBatchCandidatesByAuthorClass(eff domain.EffectivePolicy, candidates []domain.QueueItem) []domain.QueueItem {
	if len(eff.BotAuthors) == 0 || len(candidates) <= 1 {
		return candidates
	}
	leadIsBot := eff.IsBotAuthor(candidates[0].Author)
	filtered := make([]domain.QueueItem, 0, len(candidates))
	for _, cand := range candidates {
		if eff.IsBotAuthor(cand.Author) == leadIsBot {
			filtered = append(filtered, cand)
		}
	}
	return filtered
}
