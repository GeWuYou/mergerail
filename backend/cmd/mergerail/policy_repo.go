package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/GeWuYou/mergerail/internal/railclient"
)

func runPolicyRepo(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		args = []string{"list"}
	}
	switch args[0] {
	case "list":
		return runPolicyRepoList(ctx, cli, opts, args[1:], stdout, stderr)
	case "get":
		return runPolicyRepoGet(ctx, cli, opts, args[1:], stdout, stderr)
	case "set":
		return runPolicyRepoSet(ctx, cli, opts, args[1:], stdout, stderr)
	case "delete":
		return runPolicyRepoDelete(ctx, cli, opts, args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown policy repo subcommand %q (expected: list|get|set|delete)", args[0])
	}
}

func runPolicyRepoList(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("policy repo list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	res, err := cli.ListRepoOverrides(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, res)
	}
	if len(res.Overrides) == 0 {
		outln(stdout, "No repository policy overrides configured.")
		return nil
	}
	for _, ov := range res.Overrides {
		outf(stdout, "%-30s paused=%-5v mode=%-10s merge=%-17s del_branch=%-12s ci_timeout=%dm batch=%v(max=%d,depth=%d)\n",
			ov.RepoFullName, ov.Paused, strVal(ov.EnrollmentMode), strVal(ov.MergeMethod),
			strVal(ov.DeleteBranchAfterMerge), intVal(ov.CiTimeoutMin), boolVal(ov.BatchEnabled), intVal(ov.BatchMaxSize), intVal(ov.SpeculativeDepth))
	}
	return nil
}

func runPolicyRepoGet(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("policy repo get", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: mergerail policy repo get <owner/repo> [--json]")
	}
	owner, repo, err := parseRepoArg(fs.Arg(0))
	if err != nil {
		return err
	}
	res, err := cli.ListRepoOverrides(ctx)
	if err != nil {
		return err
	}
	target := owner + "/" + repo
	for _, ov := range res.Overrides {
		if !strings.EqualFold(ov.RepoFullName, target) {
			continue
		}
		if *asJSON {
			return writeJSON(stdout, ov)
		}
		outf(stdout, "Repo Override %s:\n", ov.RepoFullName)
		outf(stdout, "  paused=%v red_main_paused=%v dry_run=%v enrollment=%s merge_method=%s update_style=%s delete_branch=%s\n",
			ov.Paused, boolVal(ov.RedMainPaused), boolVal(ov.DryRun), strVal(ov.EnrollmentMode), strVal(ov.MergeMethod),
			strVal(ov.UpdateStyle), strVal(ov.DeleteBranchAfterMerge))
		outf(stdout, "  ci_timeout_min=%d ci_queue_wait_timeout_min=%d ci_early_fail_fast=%v ci_flaky_retry_max=%d cancel_main_ci=%v cancel_queued_pr_ci=%v batch=%v max=%d min_wait=%d fallback=%s style=%s speculative_depth=%d\n",
			intVal(ov.CiTimeoutMin), intVal(ov.CiQueueWaitTimeoutMin), boolVal(ov.CiEarlyFailFast), intVal(ov.CiFlakyRetryMax),
			boolVal(ov.CancelSupersededMainCi), boolVal(ov.CancelQueuedPrCi),
			boolVal(ov.BatchEnabled), intVal(ov.BatchMaxSize), intVal(ov.BatchMinWaitSec),
			strVal(ov.BatchFallbackStrategy), strVal(ov.BatchCommitStyle), intVal(ov.SpeculativeDepth))
		outf(stdout, "  pr_commit_status=%v(%s) codeowners=%v dismiss_stale=%v red_main_pause=%v red_main_resume=%v aging_sec=%d max_preemptions=%d\n",
			boolVal(ov.PrCommitStatusEnabled), strVal(ov.PrCommitStatusContext), boolVal(ov.RequireCodeownersApproval),
			boolVal(ov.DismissStaleApprovalsOnHeadChange), boolVal(ov.AutoPauseOnRedMain), boolVal(ov.AutoResumeOnGreenMain),
			intVal(ov.PriorityAgingSecPerPoint), intVal(ov.MaxPreemptionsPerPr))
		outf(stdout, "  auto_ready_skip_failed_ci=%v pr_commands_enabled=%v lanes=%d bot_authors=%v author_priority_weights=%v\n",
			boolVal(ov.AutoReadySkipFailedCi), boolVal(ov.PrCommandsEnabled), lenLanes(ov.Lanes), sliceVal(ov.BotAuthors), intMapVal(ov.AuthorPriorityWeights))
		return nil
	}
	return fmt.Errorf("no repository override found for %s", target)
}

func runPolicyRepoSet(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	repoArg, patch, asJSON, err := parsePolicyRepoSetFlags(opts, args, stderr)
	if err != nil {
		return err
	}
	owner, repo, err := parseRepoArg(repoArg)
	if err != nil {
		return err
	}
	saved, err := cli.PatchRepoOverride(ctx, owner, repo, patch)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(stdout, saved)
	}
	outf(stdout, "Saved repo override for %s (mode=%s, merge=%s, delete_branch=%s, ci_timeout=%dm, batch=%v, speculative_depth=%d)\n",
		saved.RepoFullName, strVal(saved.EnrollmentMode), strVal(saved.MergeMethod),
		strVal(saved.DeleteBranchAfterMerge), intVal(saved.CiTimeoutMin), boolVal(saved.BatchEnabled), intVal(saved.SpeculativeDepth))
	return nil
}

func parsePolicyRepoSetFlags(opts globalOpts, args []string, stderr io.Writer) (string, railclient.RepoOverridePatch, bool, error) {
	fs := flag.NewFlagSet("policy repo set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	paused := fs.String("paused", "", "true|false")
	dryRun := fs.String("dry-run", "", "true|false")
	enrollment := fs.String("enrollment-mode", "", "label|auto_ready|auto_merge")
	mergeMethod := fs.String("merge-method", "", "auto|merge|squash|rebase|rebase-merge|fast-forward-only")
	updateStyle := fs.String("update-style", "", "merge|rebase")
	deleteBranch := fs.String("delete-branch", "", "repo_default|true|false")
	requiredChecks := fs.String("required-checks-mode", "", "branch_protection|explicit|any_success")
	explicitChecks := fs.String("explicit-checks", "", "Comma-separated required check contexts")
	preEnqueueChecks := fs.String("pre-enqueue-required-checks", "", "Comma-separated fast PR checks required before enqueue")
	queueChecks := fs.String("queue-required-checks", "", "Comma-separated required checks evaluated while active/batched")
	onActivePush := fs.String("on-active-push", "", "reverify|requeue_tail|eject")
	ciTimeout := fs.Int("ci-timeout-min", 0, "CI watchdog timeout in minutes (1..360)")
	ciQueueWait := fs.Int("ci-queue-wait-timeout-min", -1, "0..1440 (0 uses ci_timeout_min wall-clock)")
	ciEarlyFailFast := fs.String("ci-early-fail-fast", "", "true|false")
	ciFlakyMax := fs.Int("ci-flaky-retry-max", -1, "0..3")
	ciFlakyMaxJobs := fs.Int("ci-flaky-retry-max-failed-jobs", 0, "1..5")
	ciFlakyPatterns := fs.String("ci-flaky-retry-job-patterns", "", "Comma-separated job name glob patterns")
	quarantinedChecksJSON := fs.String("quarantined-checks", "", "JSON array of quarantined check objects ({name, reason, expires_at})")
	laneCarryGreen := fs.String("lane-carry-green-on-disjoint-base", "", "true|false")
	cancelMain := fs.String("cancel-superseded-main-ci", "", "true|false")
	cancelQueued := fs.String("cancel-queued-pr-ci", "", "true|false")
	prCommitStatus := fs.String("pr-commit-status-enabled", "", "true|false")
	prCommitStatusCtx := fs.String("pr-commit-status-context", "", "Commit status context name (default mergerail/queue)")
	prCommands := fs.String("pr-commands-enabled", "", "true|false")
	requireApprovals := fs.String("require-approvals-before-enqueue", "", "true|false")
	requireCodeowners := fs.String("require-codeowners-approval", "", "true|false")
	dismissStale := fs.String("dismiss-stale-approvals-on-head-change", "", "true|false")
	codeownersTeamsJSON := fs.String("codeowners-team-members", "", "JSON object mapping @org/team to member logins")
	autoPauseRedMain := fs.String("auto-pause-on-red-main", "", "true|false")
	autoResumeGreenMain := fs.String("auto-resume-on-green-main", "", "true|false")
	redMainWorkflows := fs.String("red-main-workflows", "", "Comma-separated default-branch push workflow filenames")
	priorityAgingSec := fs.Int("priority-aging-sec-per-point", -1, "0..86400 seconds per aged priority point")
	maxPreemptions := fs.Int("max-preemptions-per-pr", -1, "0..100 max preemptions per PR")
	skipFailedCI := fs.String("auto-ready-skip-failed-ci", "", "true|false")
	preemptUrgent := fs.String("preempt-on-urgent", "", "true|false")
	freezeWindowsJSON := fs.String("freeze-windows", "", "JSON array of freeze window objects")
	lanesJSON := fs.String("lanes", "", "JSON array of monorepo lane objects ({name, paths})")
	authorWeights := fs.String("author-priority-weights", "", "Comma-separated author=weight pairs (0..1000; lower=higher priority)")
	botAuthors := fs.String("bot-authors", "", "Comma-separated bot author logins")
	mainWorkflows := fs.String("superseded-main-workflows", "", "Comma-separated workflow filenames")
	batchEnabled := fs.String("batch-enabled", "", "true|false")
	batchMax := fs.Int("batch-max-size", 0, "2..10")
	batchWait := fs.Int("batch-min-wait", -1, "0..300")
	batchFallback := fs.String("batch-fallback", "", "bisect|serial")
	batchStyle := fs.String("batch-commit-style", "", "merge|squash")
	specDepth := fs.Int("speculative-depth", 0, "1..4 (speculative train depth)")
	backpressureEnabled := fs.String("runner-backpressure-enabled", "", "true|false")
	backpressureThreshold := fs.Int("runner-backpressure-waiting-threshold", 0, "1..200 (queued jobs threshold)")
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return "", railclient.RepoOverridePatch{}, false, err
	}
	if fs.NArg() < 1 {
		return "", railclient.RepoOverridePatch{}, false, fmt.Errorf("usage: mergerail policy repo set <owner/repo> [flags]")
	}
	patch, jsonOut, err := assemblePolicyRepoSetPatch(
		paused, dryRun, enrollment, mergeMethod, updateStyle, deleteBranch, requiredChecks,
		explicitChecks, onActivePush, ciTimeout, ciQueueWait, ciEarlyFailFast, ciFlakyMax,
		ciFlakyMaxJobs, ciFlakyPatterns, cancelMain, cancelQueued, prCommands, requireApprovals, skipFailedCI, preemptUrgent,
		freezeWindowsJSON, authorWeights, botAuthors, mainWorkflows, batchEnabled, batchMax, batchWait,
		batchFallback, batchStyle, specDepth, backpressureEnabled, backpressureThreshold, *asJSON,
		prCommitStatus, prCommitStatusCtx, preEnqueueChecks, queueChecks,
		requireCodeowners, dismissStale, codeownersTeamsJSON, autoPauseRedMain,
		autoResumeGreenMain, redMainWorkflows, priorityAgingSec, maxPreemptions,
		lanesJSON, laneCarryGreen, quarantinedChecksJSON,
	)
	return fs.Arg(0), patch, jsonOut, err
}

func assemblePolicyRepoSetPatch(
	paused, dryRun, enrollment, mergeMethod, updateStyle, deleteBranch, requiredChecks,
	explicitChecks, onActivePush *string,
	ciTimeout, ciQueueWait *int,
	ciEarlyFailFast *string,
	ciFlakyMax, ciFlakyMaxJobs *int,
	ciFlakyPatterns, cancelMain, cancelQueued, prCommands, requireApprovals, skipFailedCI, preemptUrgent,
	freezeWindowsJSON, authorWeights, botAuthors, mainWorkflows, batchEnabled *string,
	batchMax, batchWait *int,
	batchFallback, batchStyle *string,
	specDepth *int,
	backpressureEnabled *string,
	backpressureThreshold *int,
	asJSON bool,
	prCommitStatus, prCommitStatusCtx, preEnqueueChecks, queueChecks,
	requireCodeowners, dismissStale, codeownersTeamsJSON, autoPauseRedMain,
	autoResumeGreenMain, redMainWorkflows *string,
	priorityAgingSec, maxPreemptions *int,
	lanesJSON, laneCarryGreen, quarantinedChecksJSON *string,
) (railclient.RepoOverridePatch, bool, error) {
	patch, jsonOut, err := buildPolicyRepoSetPatch(
		paused, dryRun, enrollment, mergeMethod, updateStyle, deleteBranch, requiredChecks,
		explicitChecks, onActivePush, ciTimeout, ciQueueWait, ciEarlyFailFast, ciFlakyMax,
		ciFlakyMaxJobs, ciFlakyPatterns, cancelMain, cancelQueued, prCommands, requireApprovals, skipFailedCI, preemptUrgent,
		freezeWindowsJSON, authorWeights, botAuthors, mainWorkflows, batchEnabled, batchMax, batchWait,
		batchFallback, batchStyle, specDepth, backpressureEnabled, backpressureThreshold, asJSON,
	)
	if err != nil {
		return railclient.RepoOverridePatch{}, false, err
	}
	if err := applyWave3PolicyRepoSetFlags(
		&patch, prCommitStatus, prCommitStatusCtx, preEnqueueChecks, queueChecks,
		requireCodeowners, dismissStale, codeownersTeamsJSON, autoPauseRedMain,
		autoResumeGreenMain, redMainWorkflows, priorityAgingSec, maxPreemptions,
		lanesJSON, laneCarryGreen, quarantinedChecksJSON,
	); err != nil {
		return railclient.RepoOverridePatch{}, false, err
	}
	return patch, jsonOut, nil
}

func applyWave3PolicyRepoSetFlags(
	patch *railclient.RepoOverridePatch,
	prCommitStatus, prCommitStatusCtx, preEnqueueChecks, queueChecks,
	requireCodeowners, dismissStale, codeownersTeamsJSON, autoPauseRedMain,
	autoResumeGreenMain, redMainWorkflows *string,
	priorityAgingSec, maxPreemptions *int,
	lanesJSON, laneCarryGreen, quarantinedChecksJSON *string,
) error {
	if err := parseOptionalBools([]boolFlagSpec{
		{"--pr-commit-status-enabled", *prCommitStatus, &patch.PRCommitStatusEnabled},
		{"--require-codeowners-approval", *requireCodeowners, &patch.RequireCodeownersApproval},
		{"--dismiss-stale-approvals-on-head-change", *dismissStale, &patch.DismissStaleApprovalsOnHeadChange},
		{"--auto-pause-on-red-main", *autoPauseRedMain, &patch.AutoPauseOnRedMain},
		{"--auto-resume-on-green-main", *autoResumeGreenMain, &patch.AutoResumeOnGreenMain},
		{"--lane-carry-green-on-disjoint-base", *laneCarryGreen, &patch.LaneCarryGreenOnDisjointBase},
	}); err != nil {
		return err
	}
	setNonEmptyStringPtr(&patch.PRCommitStatusContext, prCommitStatusCtx)
	setCSVSlicePtr(&patch.PreEnqueueRequiredChecks, *preEnqueueChecks)
	setCSVSlicePtr(&patch.QueueRequiredChecks, *queueChecks)
	setCSVSlicePtr(&patch.RedMainWorkflows, *redMainWorkflows)
	setNonNegativeIntPtr(&patch.PriorityAgingSecPerPoint, priorityAgingSec)
	setNonNegativeIntPtr(&patch.MaxPreemptionsPerPR, maxPreemptions)
	if err := setCodeownersTeamMembersJSONPtr(&patch.CodeownersTeamMembers, *codeownersTeamsJSON); err != nil {
		return fmt.Errorf("--codeowners-team-members: %w", err)
	}
	if err := setLanesJSONPtr(&patch.Lanes, *lanesJSON); err != nil {
		return fmt.Errorf("--lanes: %w", err)
	}
	if err := setQuarantinedChecksJSONPtr(&patch.QuarantinedChecks, *quarantinedChecksJSON); err != nil {
		return fmt.Errorf("--quarantined-checks: %w", err)
	}
	return nil
}

func buildPolicyRepoSetPatch(
	paused, dryRun, enrollment, mergeMethod, updateStyle, deleteBranch, requiredChecks,
	explicitChecks, onActivePush *string,
	ciTimeout, ciQueueWait *int,
	ciEarlyFailFast *string,
	ciFlakyMax, ciFlakyMaxJobs *int,
	ciFlakyPatterns, cancelMain, cancelQueued, prCommands, requireApprovals, skipFailedCI, preemptUrgent,
	freezeWindowsJSON, authorWeights, botAuthors, mainWorkflows, batchEnabled *string,
	batchMax, batchWait *int,
	batchFallback, batchStyle *string,
	specDepth *int,
	backpressureEnabled *string,
	backpressureThreshold *int,
	asJSON bool,
) (railclient.RepoOverridePatch, bool, error) {
	var patch railclient.RepoOverridePatch
	if err := parseOptionalBools([]boolFlagSpec{
		{"--paused", *paused, &patch.Paused},
		{"--dry-run", *dryRun, &patch.DryRun},
		{"--cancel-superseded-main-ci", *cancelMain, &patch.CancelSupersededMainCI},
		{"--cancel-queued-pr-ci", *cancelQueued, &patch.CancelQueuedPRCI},
		{"--pr-commands-enabled", *prCommands, &patch.PRCommandsEnabled},
		{"--require-approvals-before-enqueue", *requireApprovals, &patch.RequireApprovalsBeforeEnqueue},
		{"--auto-ready-skip-failed-ci", *skipFailedCI, &patch.AutoReadySkipFailedCI},
		{"--preempt-on-urgent", *preemptUrgent, &patch.PreemptOnUrgent},
		{"--ci-early-fail-fast", *ciEarlyFailFast, &patch.CIEarlyFailFast},
		{"--batch-enabled", *batchEnabled, &patch.BatchEnabled},
		{"--runner-backpressure-enabled", *backpressureEnabled, &patch.RunnerBackpressureEnabled},
	}); err != nil {
		return railclient.RepoOverridePatch{}, false, err
	}
	setNonEmptyStringPtr(&patch.EnrollmentMode, enrollment)
	setNonEmptyStringPtr(&patch.MergeMethod, mergeMethod)
	setNonEmptyStringPtr(&patch.UpdateStyle, updateStyle)
	setNonEmptyStringPtr(&patch.DeleteBranchAfterMerge, deleteBranch)
	setNonEmptyStringPtr(&patch.RequiredChecksMode, requiredChecks)
	setCSVSlicePtr(&patch.ExplicitRequiredChecks, *explicitChecks)
	setNonEmptyStringPtr(&patch.OnActivePush, onActivePush)
	setPositiveIntPtr(&patch.CITimeoutMin, ciTimeout)
	setNonNegativeIntPtr(&patch.CIQueueWaitTimeoutMin, ciQueueWait)
	setNonNegativeIntPtr(&patch.CIFlakyRetryMax, ciFlakyMax)
	setPositiveIntPtr(&patch.CIFlakyRetryMaxFailedJobs, ciFlakyMaxJobs)
	setCSVSlicePtr(&patch.CIFlakyRetryJobPatterns, *ciFlakyPatterns)
	setCSVSlicePtr(&patch.SupersededMainWorkflows, *mainWorkflows)
	setPositiveIntPtr(&patch.BatchMaxSize, batchMax)
	setNonNegativeIntPtr(&patch.BatchMinWaitSec, batchWait)
	setNonEmptyStringPtr(&patch.BatchFallbackStrategy, batchFallback)
	setNonEmptyStringPtr(&patch.BatchCommitStyle, batchStyle)
	setPositiveIntPtr(&patch.SpeculativeDepth, specDepth)
	setPositiveIntPtr(&patch.RunnerBackpressureWaitingThreshold, backpressureThreshold)
	setCSVSlicePtr(&patch.BotAuthors, *botAuthors)
	if err := setAuthorPriorityWeightsPtr(&patch.AuthorPriorityWeights, *authorWeights); err != nil {
		return railclient.RepoOverridePatch{}, false, fmt.Errorf("--author-priority-weights: %w", err)
	}
	if err := setFreezeWindowsJSONPtr(&patch.FreezeWindows, *freezeWindowsJSON); err != nil {
		return railclient.RepoOverridePatch{}, false, fmt.Errorf("--freeze-windows: %w", err)
	}
	return patch, asJSON, nil
}

func runPolicyRepoDelete(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("policy repo delete", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	if fs.NArg() < 1 {
		return fmt.Errorf("usage: mergerail policy repo delete <owner/repo> [--json]")
	}
	owner, repo, err := parseRepoArg(fs.Arg(0))
	if err != nil {
		return err
	}
	res, err := cli.DeleteRepoOverride(ctx, owner, repo)
	if err != nil {
		return err
	}
	return outputAction(stdout, *asJSON, res)
}
