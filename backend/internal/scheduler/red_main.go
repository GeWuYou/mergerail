package scheduler

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

// checkRedMainCircuitBreaker inspects the latest completed push workflow runs on defaultBranch.
//   - When auto_pause_on_red_main is true and any latest completed default-branch push run failed,
//     it auto-pauses the repo with red_main_paused origin and records a main_ci_failed audit event.
//   - When auto_resume_on_green_main is true, the repo was paused by the circuit breaker
//     (eff.RedMainPaused == true, NEVER a manual operator pause), and all monitored default-branch
//     push runs now conclude success, it auto-resumes the repo and emits a main_ci_recovered event.
func (e *Engine) checkRedMainCircuitBreaker(
	ctx context.Context,
	owner, repo, defaultBranch string,
	eff domain.EffectivePolicy,
) domain.EffectivePolicy {
	if !eff.Enabled || eff.DryRun {
		return eff
	}
	if !eff.AutoPauseOnRedMain && !eff.AutoResumeOnGreenMain {
		return eff
	}
	branch := strings.TrimSpace(defaultBranch)
	if branch == "" {
		branch = "main"
	}
	var runs []forge.ActionRun
	var err error
	if lister, ok := e.forge.(forge.BranchActionRunLister); ok {
		runs, err = lister.ListBranchActionRuns(ctx, owner, repo, branch, "push", 30)
	} else {
		runs, err = listActionRunsCached(ctx, e.forge, owner, repo, 30)
	}
	if err != nil {
		e.logger.Debug("red-main check skipped: list action runs failed",
			"repo", owner+"/"+repo, "branch", branch, "error", err)
		return eff
	}
	latest := latestCompletedDefaultPushRuns(runs, branch, eff.RedMainWorkflows)
	if len(latest) == 0 {
		return eff
	}
	fullName := owner + "/" + repo
	if failRun, hasFailure := findFailingRedMainRun(latest); hasFailure {
		if eff.AutoPauseOnRedMain && !eff.Paused {
			if err := e.policy.SetRepoRedMainPaused(ctx, fullName, true, failRun.HeadSHA); err != nil {
				e.logger.Warn("red-main circuit breaker failed to auto-pause repo",
					"repo", fullName, "branch", branch, "error", err)
				return eff
			}
			eff.Paused = true
			eff.RedMainPaused = true
			runStr := strconv.FormatInt(failRun.RunNumber, 10)
			msg := fmt.Sprintf("Auto-paused queue: %s push CI run #%d (%s) concluded with %s", branch, failRun.RunNumber, failRun.Path, failRun.Conclusion)
			_ = e.store.AppendEvent(ctx, domain.AuditEvent{
				RepoFullName: fullName,
				Kind:         string(domain.QueueEventMainCIFailed),
				HeadSHA:      failRun.HeadSHA,
				Message:      msg,
				MessageKey:   "event_msg.main_ci_failed",
				MessageParams: map[string]string{
					"branch": branch,
					"run":    runStr,
					"path":   failRun.Path,
				},
			})
			e.notify(
				domain.NotifyEventQueuePaused,
				fmt.Sprintf("Red-main circuit breaker auto-paused %s (%s run #%d failed)", fullName, branch, failRun.RunNumber),
				map[string]any{
					"repo":       fullName,
					"trigger":    "red_main",
					"branch":     branch,
					"run_number": failRun.RunNumber,
					"workflow":   failRun.Path,
					"head_sha":   failRun.HeadSHA,
					"html_url":   e.publicForgeURL(failRun.HTMLURL),
				},
			)
		}
		return eff
	}

	if allGreen, latestGreen := allRedMainRunsSucceeded(latest); allGreen && eff.AutoResumeOnGreenMain && eff.Paused && eff.RedMainPaused {
		if err := e.policy.SetRepoRedMainPaused(ctx, fullName, false, ""); err != nil {
			e.logger.Warn("red-main circuit breaker failed to auto-resume repo",
				"repo", fullName, "branch", branch, "error", err)
			return eff
		}
		eff.Paused = false
		eff.RedMainPaused = false
		runStr := strconv.FormatInt(latestGreen.RunNumber, 10)
		msg := fmt.Sprintf("Auto-resumed queue: %s push CI run #%d (%s) succeeded", branch, latestGreen.RunNumber, latestGreen.Path)
		_ = e.store.AppendEvent(ctx, domain.AuditEvent{
			RepoFullName: fullName,
			Kind:         string(domain.QueueEventMainCIRecovered),
			HeadSHA:      latestGreen.HeadSHA,
			Message:      msg,
			MessageKey:   "event_msg.main_ci_recovered",
			MessageParams: map[string]string{
				"branch": branch,
				"run":    runStr,
				"path":   latestGreen.Path,
			},
		})
	}
	return eff
}

func latestCompletedDefaultPushRuns(runs []forge.ActionRun, defaultBranch string, workflows []string) []forge.ActionRun {
	byWorkflow := make(map[string]forge.ActionRun)
	for _, r := range runs {
		if !strings.EqualFold(strings.TrimSpace(r.Event), "push") {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(r.Status), "completed") {
			continue
		}
		if strings.TrimSpace(r.HeadBranch) == "" || !strings.EqualFold(strings.TrimSpace(r.HeadBranch), defaultBranch) {
			continue
		}
		if len(workflows) > 0 && !matchesWorkflowPath(r.Path, workflows) {
			continue
		}
		key := workflowKey(r)
		cur, exists := byWorkflow[key]
		if !exists || r.RunNumber > cur.RunNumber || (r.RunNumber == cur.RunNumber && r.ID > cur.ID) {
			byWorkflow[key] = r
		}
	}
	out := make([]forge.ActionRun, 0, len(byWorkflow))
	for _, r := range byWorkflow {
		out = append(out, r)
	}
	return out
}

func findFailingRedMainRun(latest []forge.ActionRun) (forge.ActionRun, bool) {
	var best forge.ActionRun
	found := false
	for _, r := range latest {
		c := strings.ToLower(strings.TrimSpace(r.Conclusion))
		if c != "failure" && c != "timed_out" {
			continue
		}
		if !found || r.RunNumber > best.RunNumber || (r.RunNumber == best.RunNumber && r.ID > best.ID) {
			best = r
			found = true
		}
	}
	return best, found
}

func allRedMainRunsSucceeded(latest []forge.ActionRun) (bool, forge.ActionRun) {
	if len(latest) == 0 {
		return false, forge.ActionRun{}
	}
	var newest forge.ActionRun
	for i, r := range latest {
		if !strings.EqualFold(strings.TrimSpace(r.Conclusion), "success") {
			return false, forge.ActionRun{}
		}
		if i == 0 || r.RunNumber > newest.RunNumber || (r.RunNumber == newest.RunNumber && r.ID > newest.ID) {
			newest = r
		}
	}
	return true, newest
}
