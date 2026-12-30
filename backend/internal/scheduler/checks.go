package scheduler

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

// CheckOutcome represents the evaluated CI verdict for an active head SHA.
type CheckOutcome string

// CheckOutcome values classify the evaluated CI status of a candidate commit.
const (
	ChecksPending CheckOutcome = "pending"
	ChecksPassed  CheckOutcome = "passed"
	ChecksFailed  CheckOutcome = "failed"
	ChecksMissing CheckOutcome = "missing"
)

// CheckEvaluation summarizes the dual-source CI check result.
type CheckEvaluation struct {
	Outcome            CheckOutcome
	Summary            string
	SummaryKey         string
	SummaryParams      map[string]string
	URL                string
	RunID              int64
	WaitingForRunner   bool
	QueueWaitSec       int
	ExecStartedAt      time.Time
	FailedJobs         []domain.FailedJobSummary
	CheckRuns          []domain.CheckRunSummary
	EarlyFailFast      bool
	AwaitingAppearance bool
	EvidenceIncomplete bool
}

// EvaluateChecks verifies CI readiness using Branch Protection contexts, Commit Statuses,
// and Gitea Actions workflow runs, enforcing anti-false-green timeouts.
func EvaluateChecks(
	ctx context.Context,
	client forge.Client,
	owner, repo string,
	baseBranch, headSHA string,
	headObservedAt time.Time,
	eff domain.EffectivePolicy,
	now time.Time,
) (CheckEvaluation, error) {
	requiredContexts, err := resolveRequiredCheckContexts(ctx, client, owner, repo, baseBranch, eff)
	if err != nil {
		return CheckEvaluation{}, err
	}

	combined, err := client.GetCombinedStatus(ctx, owner, repo, headSHA)
	if err != nil {
		return CheckEvaluation{}, fmt.Errorf("get combined status: %w", err)
	}
	runs, actionsErr := listActionRunsCached(ctx, client, owner, repo, 30)
	if actionsErr != nil {
		// Actions may be disabled on some repos; commit statuses still apply.
		runs = nil
	}

	statusByCtx, _ := indexLatestCommitStatuses(combined.Statuses)
	// Filter Actions runs for this exact headSHA on pull_request events, keeping ONLY
	// the latest run per workflow path so a fresh re-run supersedes earlier cancelled/failed attempts.
	prRuns := latestPRRunsByWorkflow(runs, headSHA)

	// If explicit/branch-protection required contexts exist, verify every one of them strictly
	// without failing or blocking on optional/non-required workflows.
	var eval CheckEvaluation
	if len(requiredContexts) > 0 {
		eval = evaluateRequiredContextChecks(requiredContexts, statusByCtx, prRuns, headObservedAt, eff, now)
	} else if failEval, failed := findFailedActionRun(prRuns, eff, now); failed {
		eval = failEval
	} else {
		eval = evaluateFallbackChecks(statusByCtx, prRuns, headSHA, headObservedAt, actionsErr, eff, now)
	}
	eval.CheckRuns = buildCheckRunsSnapshot(ctx, client, owner, repo, combined.Statuses, prRuns, eff, now)
	return eval, nil
}

func resolveRequiredCheckContexts(
	ctx context.Context,
	client forge.Client,
	owner, repo, baseBranch string,
	eff domain.EffectivePolicy,
) ([]string, error) {
	configured := eff.ExplicitRequiredChecks
	if len(eff.QueueRequiredChecks) > 0 {
		configured = eff.QueueRequiredChecks
	}
	switch eff.RequiredChecksMode {
	case "branch_protection":
		bps, err := client.ListBranchProtections(ctx, owner, repo)
		if err != nil {
			return nil, fmt.Errorf("list branch protections: %w", err)
		}
		var required []string
		for _, bp := range bps {
			if !bp.EnableStatusCheck {
				continue
			}
			pattern := bp.RuleName
			if pattern == "" {
				pattern = bp.BranchName
			}
			if matchBranchRule(pattern, baseBranch) {
				required = append(required, bp.StatusCheckContexts...)
			}
		}
		if len(configured) > 0 {
			required = appendUniqueStringsCI(required, configured)
		}
		return required, nil
	case "explicit":
		return append([]string(nil), configured...), nil
	default:
		if len(configured) > 0 {
			return append([]string(nil), configured...), nil
		}
		return nil, nil
	}
}

func appendUniqueStringsCI(base, extra []string) []string {
	seen := make(map[string]struct{}, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, s := range base {
		seen[strings.ToLower(strings.TrimSpace(s))] = struct{}{}
		out = append(out, s)
	}
	for _, s := range extra {
		k := strings.ToLower(strings.TrimSpace(s))
		if k == "" {
			continue
		}
		if _, dup := seen[k]; !dup {
			seen[k] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

func indexLatestCommitStatuses(statuses []forge.CommitStatus) (map[string]forge.CommitStatus, string) {
	// Gitea returns newest first; keep first seen per context.
	statusByCtx := make(map[string]forge.CommitStatus)
	var firstFailURL string
	for _, st := range statuses {
		if _, exists := statusByCtx[st.Context]; !exists {
			statusByCtx[st.Context] = st
		}
		if isFailureStatus(st.Status) && firstFailURL == "" {
			firstFailURL = st.TargetURL
		}
	}
	return statusByCtx, firstFailURL
}

func findFailedActionRun(prRuns []forge.ActionRun, eff domain.EffectivePolicy, now time.Time) (CheckEvaluation, bool) {
	for _, r := range prRuns {
		if isQuarantinedActionRun(eff, r, now) {
			continue
		}
		if isFailedConclusion(r.Conclusion) {
			return CheckEvaluation{
				Outcome:    ChecksFailed,
				Summary:    fmt.Sprintf("Actions run #%d (%s) concluded with %s", r.RunNumber, r.Path, r.Conclusion),
				SummaryKey: "ci.actions_run_concluded",
				SummaryParams: map[string]string{
					"run":        strconv.FormatInt(r.RunNumber, 10),
					"path":       r.Path,
					"conclusion": r.Conclusion,
				},
				URL:   r.HTMLURL,
				RunID: r.ID,
			}, true
		}
	}
	return CheckEvaluation{}, false
}

func evaluateRequiredContextChecks(
	requiredContexts []string,
	statusByCtx map[string]forge.CommitStatus,
	prRuns []forge.ActionRun,
	headObservedAt time.Time,
	eff domain.EffectivePolicy,
	now time.Time,
) CheckEvaluation {
	res := evalRequiredStatusContexts(requiredContexts, statusByCtx, eff, now)
	if res.failed != nil {
		return *res.failed
	}
	reqRuns := filterRequiredActionRuns(prRuns, requiredContexts, res.matched)
	if failEval, failed := findFailedActionRun(reqRuns, eff, now); failed {
		return failEval
	}
	if len(res.missing) > 0 {
		if now.Sub(headObservedAt) >= time.Duration(eff.CIAppearTimeoutSec)*time.Second {
			return CheckEvaluation{
				Outcome:    ChecksMissing,
				Summary:    fmt.Sprintf("Required checks did not appear within %ds: %s", eff.CIAppearTimeoutSec, strings.Join(res.missing, ", ")),
				SummaryKey: "ci.required_checks_missing",
				SummaryParams: map[string]string{
					"timeout": strconv.Itoa(eff.CIAppearTimeoutSec),
					"checks":  strings.Join(res.missing, ", "),
				},
			}
		}
		return CheckEvaluation{
			Outcome:    ChecksPending,
			Summary:    fmt.Sprintf("Waiting for required checks to start: %s", strings.Join(res.missing, ", ")),
			SummaryKey: "ci.waiting_required_checks",
			SummaryParams: map[string]string{
				"checks": strings.Join(res.missing, ", "),
			},
			AwaitingAppearance: true,
			URL:                res.passURL,
		}
	}
	if len(res.pending) > 0 {
		return CheckEvaluation{
			Outcome:    ChecksPending,
			Summary:    fmt.Sprintf("Checks in progress: %s", strings.Join(res.pending, ", ")),
			SummaryKey: "ci.checks_in_progress",
			SummaryParams: map[string]string{
				"count":  strconv.Itoa(len(res.pending)),
				"checks": strings.Join(res.pending, ", "),
			},
			URL: res.passURL,
		}
	}
	if activeEval, running := findRunningActionRun(reqRuns); running {
		return activeEval
	}
	return CheckEvaluation{
		Outcome:    ChecksPassed,
		Summary:    fmt.Sprintf("All %d required check(s) passed", len(requiredContexts)),
		SummaryKey: "ci.all_required_checks_passed",
		SummaryParams: map[string]string{
			"count": strconv.Itoa(len(requiredContexts)),
		},
		URL: res.passURL,
	}
}

func evaluateFallbackChecks(
	statusByCtx map[string]forge.CommitStatus,
	prRuns []forge.ActionRun,
	headSHA string,
	headObservedAt time.Time,
	actionsErr error,
	eff domain.EffectivePolicy,
	now time.Time,
) CheckEvaluation {
	// Fallback mode (no branch protection contexts configured or any_success mode):
	// require at least one check to exist, zero failures, and zero pending runs/statuses.
	ctxNames := make([]string, 0, len(statusByCtx))
	for ctxName := range statusByCtx {
		ctxNames = append(ctxNames, ctxName)
	}
	sort.Strings(ctxNames)
	for _, ctxName := range ctxNames {
		st := statusByCtx[ctxName]
		if isFailureStatus(st.Status) && !isQuarantinedCheck(eff, ctxName, st.Context, now) {
			return CheckEvaluation{
				Outcome:    ChecksFailed,
				Summary:    fmt.Sprintf("Check %q failed (%s)", ctxName, st.Status),
				SummaryKey: "ci.check_failed",
				SummaryParams: map[string]string{
					"check":  ctxName,
					"status": st.Status,
				},
				URL: st.TargetURL,
			}
		}
	}
	if len(statusByCtx) == 0 && len(prRuns) == 0 {
		if now.Sub(headObservedAt) >= time.Duration(eff.CIAppearTimeoutSec)*time.Second {
			return CheckEvaluation{
				Outcome:    ChecksMissing,
				Summary:    fmt.Sprintf("No CI checks or Actions runs appeared for %s within %ds", shortSHA(headSHA), eff.CIAppearTimeoutSec),
				SummaryKey: "ci.no_checks_appeared",
				SummaryParams: map[string]string{
					"sha":     shortSHA(headSHA),
					"timeout": strconv.Itoa(eff.CIAppearTimeoutSec),
				},
			}
		}
		return CheckEvaluation{
			Outcome:            ChecksPending,
			Summary:            "Waiting for CI checks to appear",
			SummaryKey:         "ci.waiting_checks_appear",
			AwaitingAppearance: true,
			EvidenceIncomplete: actionsErr != nil,
		}
	}
	for _, ctxName := range ctxNames {
		st := statusByCtx[ctxName]
		if isQuarantinedCheck(eff, ctxName, st.Context, now) {
			continue
		}
		if !strings.EqualFold(st.Status, "success") {
			return CheckEvaluation{
				Outcome:    ChecksPending,
				Summary:    fmt.Sprintf("Check %q is %s", ctxName, st.Status),
				SummaryKey: "ci.check_status",
				SummaryParams: map[string]string{
					"check":  ctxName,
					"status": st.Status,
				},
				URL: st.TargetURL,
			}
		}
	}
	eval, done, lastURL := evaluateFallbackActionRuns(prRuns, eff, now)
	if done {
		return eval
	}
	if lastURL == "" {
		lastURL = firstNonEmptyStatusURL(statusByCtx)
	}
	return CheckEvaluation{
		Outcome:    ChecksPassed,
		Summary:    fmt.Sprintf("All checks passed (%d status, %d runs)", len(statusByCtx), len(prRuns)),
		SummaryKey: "ci.all_checks_passed",
		SummaryParams: map[string]string{
			"count":    strconv.Itoa(len(statusByCtx) + len(prRuns)),
			"statuses": strconv.Itoa(len(statusByCtx)),
			"runs":     strconv.Itoa(len(prRuns)),
		},
		URL: lastURL,
	}
}

func evaluateFallbackActionRuns(prRuns []forge.ActionRun, eff domain.EffectivePolicy, now time.Time) (CheckEvaluation, bool, string) {
	var lastURL string
	for _, r := range prRuns {
		if isQuarantinedActionRun(eff, r, now) {
			continue
		}
		if r.HTMLURL != "" && lastURL == "" {
			lastURL = r.HTMLURL
		}
		if r.Status != "completed" {
			return CheckEvaluation{
				Outcome:    ChecksPending,
				Summary:    fmt.Sprintf("Actions run #%d is %s", r.RunNumber, r.Status),
				SummaryKey: "ci.actions_run_status",
				SummaryParams: map[string]string{
					"run":    strconv.FormatInt(r.RunNumber, 10),
					"status": r.Status,
				},
				URL:   r.HTMLURL,
				RunID: r.ID,
			}, true, lastURL
		}
		if !strings.EqualFold(r.Conclusion, "success") {
			return CheckEvaluation{
				Outcome:    ChecksFailed,
				Summary:    fmt.Sprintf("Actions run #%d concluded with %q", r.RunNumber, r.Conclusion),
				SummaryKey: "ci.actions_run_concluded_quoted",
				SummaryParams: map[string]string{
					"run":        strconv.FormatInt(r.RunNumber, 10),
					"conclusion": r.Conclusion,
				},
				URL:   r.HTMLURL,
				RunID: r.ID,
			}, true, lastURL
		}
	}
	return CheckEvaluation{}, false, lastURL
}

func firstNonEmptyStatusURL(statusByCtx map[string]forge.CommitStatus) string {
	for _, st := range statusByCtx {
		if st.TargetURL != "" {
			return st.TargetURL
		}
	}
	return ""
}

func matchBranchRule(pattern, branch string) bool {
	p := strings.TrimSpace(pattern)
	b := strings.TrimSpace(branch)
	if p == "" || b == "" {
		return false
	}
	if p == b {
		return true
	}
	return matchSlashAwareGlob(p, b)
}

func findStatus(m map[string]forge.CommitStatus, pattern string) (forge.CommitStatus, bool) {
	if pattern == "" {
		return forge.CommitStatus{}, false
	}
	if st, ok := m[pattern]; ok {
		return st, true
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if matchSlashAwareGlob(pattern, k) {
			return m[k], true
		}
	}
	return forge.CommitStatus{}, false
}

// matchSlashAwareGlob matches glob patterns (*, ?, [...]) across '/' separators so rules
// like "*", "release/*", and "CI / *" match nested branch names and commit status contexts.
func matchSlashAwareGlob(pattern, value string) bool {
	if !strings.ContainsRune(pattern, '\x00') && !strings.ContainsRune(value, '\x00') {
		p := strings.ReplaceAll(pattern, "/", "\x00")
		v := strings.ReplaceAll(value, "/", "\x00")
		ok, err := path.Match(p, v)
		return err == nil && ok
	}
	ok, err := path.Match(pattern, value)
	return err == nil && ok
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func workflowKey(r forge.ActionRun) string {
	p := strings.TrimSpace(r.Path)
	if idx := strings.Index(p, "@"); idx >= 0 {
		p = p[:idx]
	}
	p = strings.ToLower(strings.TrimSpace(p))
	if p == "" {
		return "run:" + strconv.FormatInt(r.ID, 10)
	}
	return p
}

// latestPRRunsByWorkflow filters pull_request runs for headSHA and keeps only the latest run
// (highest RunNumber, tie-breaking by highest ID) per workflow path.
func latestPRRunsByWorkflow(runs []forge.ActionRun, headSHA string) []forge.ActionRun {
	byWorkflow := make(map[string]forge.ActionRun)
	for _, r := range runs {
		if !strings.EqualFold(r.HeadSHA, headSHA) {
			continue
		}
		if r.Event != "" && r.Event != "pull_request" && r.Event != "pull_request_sync" {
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
	sort.Slice(out, func(i, j int) bool {
		if out[i].RunNumber != out[j].RunNumber {
			return out[i].RunNumber > out[j].RunNumber
		}
		return out[i].ID > out[j].ID
	})
	return out
}
