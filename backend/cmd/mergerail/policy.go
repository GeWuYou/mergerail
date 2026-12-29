package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/GeWuYou/mergerail/internal/railclient"
)

func runPolicy(ctx context.Context, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		args = []string{"get"}
	}
	cli, err := makeClient(opts)
	if err != nil {
		return err
	}
	switch args[0] {
	case "get":
		return runPolicyGet(ctx, cli, opts, args[1:], stdout, stderr)
	case "set":
		return runPolicySet(ctx, cli, opts, args[1:], stdout, stderr)
	case "simulate":
		return runPolicySimulate(ctx, cli, opts, args[1:], stdout, stderr)
	case "effective":
		return runPolicyEffective(ctx, cli, opts, args[1:], stdout, stderr)
	case "rules-eval":
		return runPolicyRulesEval(ctx, cli, opts, args[1:], stdout, stderr)
	case "repo":
		return runPolicyRepo(ctx, cli, opts, args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown policy subcommand %q (expected: get|set|simulate|effective|rules-eval|repo)", args[0])
	}
}

func runPolicyGet(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("policy get", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	gp, err := cli.GetGlobalPolicy(ctx)
	if err != nil {
		return err
	}
	if *asJSON {
		return writeJSON(stdout, gp)
	}
	outf(stdout, "Global Policy v%d:\n", gp.Version)
	outf(stdout, "  enabled=%v dry_run=%v enrollment=%s merge_method=%s update_style=%s\n",
		gp.Enabled, gp.DryRun, gp.EnrollmentMode, gp.MergeMethod, gp.UpdateStyle)
	outf(stdout, "  batch_enabled=%v batch_max_size=%d batch_min_wait_sec=%d speculative_depth=%d\n",
		boolVal(gp.BatchEnabled), intVal(gp.BatchMaxSize), intVal(gp.BatchMinWaitSec), max(1, intVal(gp.SpeculativeDepth)))
	outf(stdout, "  cancel_superseded_main_ci=%v cancel_queued_pr_ci=%v pr_commit_status=%v(%s)\n",
		gp.CancelSupersededMainCi, boolVal(gp.CancelQueuedPrCi), boolVal(gp.PrCommitStatusEnabled), strVal(gp.PrCommitStatusContext))
	outf(stdout, "  ci_queue_wait_timeout_min=%d ci_early_fail_fast=%v ci_flaky_retry_max=%d ci_flaky_retry_max_failed_jobs=%d\n",
		intVal(gp.CiQueueWaitTimeoutMin), boolVal(gp.CiEarlyFailFast), intVal(gp.CiFlakyRetryMax), intVal(gp.CiFlakyRetryMaxFailedJobs))
	outf(stdout, "  runner_backpressure_enabled=%v runner_backpressure_waiting_threshold=%d\n",
		boolVal(gp.RunnerBackpressureEnabled), intVal(gp.RunnerBackpressureWaitingThreshold))
	outf(stdout, "  auto_ready_skip_failed_ci=%v pr_commands_enabled=%v require_approvals=%v codeowners=%v dismiss_stale=%v\n",
		boolVal(gp.AutoReadySkipFailedCi), boolValOrDefault(gp.PrCommandsEnabled, true), boolVal(gp.RequireApprovalsBeforeEnqueue),
		boolVal(gp.RequireCodeownersApproval), boolVal(gp.DismissStaleApprovalsOnHeadChange))
	outf(stdout, "  red_main_pause=%v red_main_resume=%v aging_sec=%d max_preemptions=%d freeze_windows=%d\n",
		boolVal(gp.AutoPauseOnRedMain), boolVal(gp.AutoResumeOnGreenMain), intVal(gp.PriorityAgingSecPerPoint),
		intVal(gp.MaxPreemptionsPerPr), lenFreezeWindows(gp.FreezeWindows))
	outf(stdout, "  repo_allowlist=%v repo_denylist=%v\n", gp.RepoAllowlist, gp.RepoDenylist)
	return nil
}

func runPolicySet(ctx context.Context, cli *railclient.Client, opts globalOpts, args []string, stdout, stderr io.Writer) error {
	patch, asJSON, err := parsePolicySetFlags(opts, args, stderr)
	if err != nil {
		return err
	}
	saved, err := cli.PatchGlobalPolicy(ctx, patch)
	if err != nil {
		return err
	}
	if asJSON {
		return writeJSON(stdout, saved)
	}
	outf(stdout, "Saved global policy v%d (enabled=%v, dry_run=%v, batch=%v, speculative_depth=%d, cancel_queued_pr_ci=%v)\n",
		saved.Version, saved.Enabled, saved.DryRun, boolVal(saved.BatchEnabled), max(1, intVal(saved.SpeculativeDepth)), boolVal(saved.CancelQueuedPrCi))
	return nil
}

func parsePolicySetFlags(opts globalOpts, args []string, stderr io.Writer) (railclient.PolicyPatch, bool, error) {
	fs := flag.NewFlagSet("policy set", flag.ContinueOnError)
	fs.SetOutput(stderr)
	enabled := fs.String("enabled", "", "true|false")
	dryRun := fs.String("dry-run", "", "true|false")
	enrollment := fs.String("enrollment-mode", "", "label|auto_ready|auto_merge")
	mergeMethod := fs.String("merge-method", "", "auto|merge|squash|rebase|rebase-merge|fast-forward-only")
	updateStyle := fs.String("update-style", "", "merge|rebase")
	deleteBranch := fs.String("delete-branch", "", "repo_default|true|false")
	onActivePush := fs.String("on-active-push", "", "reverify|requeue_tail|eject")
	cancelMain := fs.String("cancel-superseded-main-ci", "", "true|false")
	cancelQueued := fs.String("cancel-queued-pr-ci", "", "true|false")
	prCommitStatus := fs.String("pr-commit-status-enabled", "", "true|false")
	prCommitStatusCtx := fs.String("pr-commit-status-context", "", "Commit status context name (default mergerail/queue)")
	preEnqueueChecks := fs.String("pre-enqueue-required-checks", "", "Comma-separated fast PR checks required before enqueue")
	queueChecks := fs.String("queue-required-checks", "", "Comma-separated required checks evaluated while active/batched")
	prCommands := fs.String("pr-commands-enabled", "", "true|false")
	requireApprovals := fs.String("require-approvals-before-enqueue", "", "true|false")
	requireCodeowners := fs.String("require-codeowners-approval", "", "true|false")
	dismissStale := fs.String("dismiss-stale-approvals-on-head-change", "", "true|false")
	codeownersTeamsJSON := fs.String("codeowners-team-members", "", "JSON object mapping @org/team to member logins")
	autoPauseRedMain := fs.String("auto-pause-on-red-main", "", "true|false")
	autoResumeGreenMain := fs.String("auto-resume-on-green-main", "", "true|false")
	redMainWorkflows := fs.String("red-main-workflows", "", "Comma-separated default-branch push workflow filenames to monitor")
	priorityAgingSec := fs.Int("priority-aging-sec-per-point", -1, "0..86400 seconds per aged priority point (0=disabled)")
	maxPreemptions := fs.Int("max-preemptions-per-pr", -1, "0..100 max preemptions per PR (0=unlimited)")
	skipFailedCI := fs.String("auto-ready-skip-failed-ci", "", "true|false")
	preemptUrgent := fs.String("preempt-on-urgent", "", "true|false")
	freezeWindowsJSON := fs.String("freeze-windows", "", "JSON array of freeze window objects")
	authorWeights := fs.String("author-priority-weights", "", "Comma-separated author=weight pairs (0..1000; lower=higher priority)")
	botAuthors := fs.String("bot-authors", "", "Comma-separated bot author logins (e.g. renovate[bot],dependabot[bot])")
	ciQueueWait := fs.Int("ci-queue-wait-timeout-min", -1, "0..1440 (0 uses ci_timeout_min wall-clock)")
	ciEarlyFailFast := fs.String("ci-early-fail-fast", "", "true|false")
	ciFlakyMax := fs.Int("ci-flaky-retry-max", -1, "0..3")
	ciFlakyMaxJobs := fs.Int("ci-flaky-retry-max-failed-jobs", 0, "1..5")
	ciFlakyPatterns := fs.String("ci-flaky-retry-job-patterns", "", "Comma-separated job name glob patterns")
	quarantinedChecksJSON := fs.String("quarantined-checks", "", "JSON array of quarantined check objects ({name, reason, expires_at})")
	laneCarryGreen := fs.String("lane-carry-green-on-disjoint-base", "", "true|false")
	batchEnabled := fs.String("batch-enabled", "", "true|false")
	batchMax := fs.Int("batch-max-size", 0, "2..10")
	batchWait := fs.Int("batch-min-wait", -1, "0..300")
	batchFallback := fs.String("batch-fallback", "", "bisect|serial")
	batchStyle := fs.String("batch-commit-style", "", "merge|squash")
	specDepth := fs.Int("speculative-depth", 0, "1..4 (speculative train depth)")
	backpressureEnabled := fs.String("runner-backpressure-enabled", "", "true|false")
	backpressureThreshold := fs.Int("runner-backpressure-waiting-threshold", 0, "1..200 (queued jobs threshold)")
	allowCSV := fs.String("repo-allowlist", "", "Comma-separated repo patterns (replaces allowlist)")
	denyCSV := fs.String("repo-denylist", "", "Comma-separated repo patterns (replaces denylist)")
	asJSON := fs.Bool("json", opts.JSONOut, "Output JSON")
	if err := fs.Parse(args); err != nil {
		return railclient.PolicyPatch{}, false, err
	}
	patch, err := buildPolicySetPatch(
		enabled, dryRun, enrollment, mergeMethod, updateStyle, deleteBranch, onActivePush,
		cancelMain, cancelQueued, prCommands, requireApprovals, skipFailedCI, preemptUrgent,
		freezeWindowsJSON, authorWeights, botAuthors, ciQueueWait, ciEarlyFailFast, ciFlakyMax,
		ciFlakyMaxJobs, ciFlakyPatterns, batchEnabled, batchMax, batchWait, batchFallback,
		batchStyle, specDepth, backpressureEnabled, backpressureThreshold, allowCSV, denyCSV,
	)
	if err != nil {
		return railclient.PolicyPatch{}, false, err
	}
	if err := applyWave3PolicySetFlags(
		&patch, prCommitStatus, prCommitStatusCtx, preEnqueueChecks, queueChecks,
		requireCodeowners, dismissStale, codeownersTeamsJSON, autoPauseRedMain,
		autoResumeGreenMain, redMainWorkflows, priorityAgingSec, maxPreemptions,
		laneCarryGreen, quarantinedChecksJSON,
	); err != nil {
		return railclient.PolicyPatch{}, false, err
	}
	return patch, *asJSON, nil
}

func applyWave3PolicySetFlags(
	patch *railclient.PolicyPatch,
	prCommitStatus, prCommitStatusCtx, preEnqueueChecks, queueChecks,
	requireCodeowners, dismissStale, codeownersTeamsJSON, autoPauseRedMain,
	autoResumeGreenMain, redMainWorkflows *string,
	priorityAgingSec, maxPreemptions *int,
	laneCarryGreen, quarantinedChecksJSON *string,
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
	if err := setQuarantinedChecksJSONPtr(&patch.QuarantinedChecks, *quarantinedChecksJSON); err != nil {
		return fmt.Errorf("--quarantined-checks: %w", err)
	}
	return nil
}

func buildPolicySetPatch(
	enabled, dryRun, enrollment, mergeMethod, updateStyle, deleteBranch, onActivePush,
	cancelMain, cancelQueued, prCommands, requireApprovals, skipFailedCI, preemptUrgent,
	freezeWindowsJSON, authorWeights, botAuthors *string,
	ciQueueWait *int,
	ciEarlyFailFast *string,
	ciFlakyMax, ciFlakyMaxJobs *int,
	ciFlakyPatterns, batchEnabled *string,
	batchMax, batchWait *int,
	batchFallback, batchStyle *string,
	specDepth *int,
	backpressureEnabled *string,
	backpressureThreshold *int,
	allowCSV, denyCSV *string,
) (railclient.PolicyPatch, error) {
	var patch railclient.PolicyPatch
	if err := parseOptionalBools([]boolFlagSpec{
		{"--enabled", *enabled, &patch.Enabled},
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
		return railclient.PolicyPatch{}, err
	}
	setNonEmptyStringPtr(&patch.EnrollmentMode, enrollment)
	setNonEmptyStringPtr(&patch.MergeMethod, mergeMethod)
	setNonEmptyStringPtr(&patch.UpdateStyle, updateStyle)
	setNonEmptyStringPtr(&patch.DeleteBranchAfterMerge, deleteBranch)
	setNonEmptyStringPtr(&patch.OnActivePush, onActivePush)
	setNonNegativeIntPtr(&patch.CIQueueWaitTimeoutMin, ciQueueWait)
	setNonNegativeIntPtr(&patch.CIFlakyRetryMax, ciFlakyMax)
	setPositiveIntPtr(&patch.CIFlakyRetryMaxFailedJobs, ciFlakyMaxJobs)
	setCSVSlicePtr(&patch.CIFlakyRetryJobPatterns, *ciFlakyPatterns)
	setPositiveIntPtr(&patch.BatchMaxSize, batchMax)
	setNonNegativeIntPtr(&patch.BatchMinWaitSec, batchWait)
	setNonEmptyStringPtr(&patch.BatchFallbackStrategy, batchFallback)
	setNonEmptyStringPtr(&patch.BatchCommitStyle, batchStyle)
	setPositiveIntPtr(&patch.SpeculativeDepth, specDepth)
	setPositiveIntPtr(&patch.RunnerBackpressureWaitingThreshold, backpressureThreshold)
	setCSVSlicePtr(&patch.RepoAllowlist, *allowCSV)
	setCSVSlicePtr(&patch.RepoDenylist, *denyCSV)
	setCSVSlicePtr(&patch.BotAuthors, *botAuthors)
	if err := setAuthorPriorityWeightsPtr(&patch.AuthorPriorityWeights, *authorWeights); err != nil {
		return railclient.PolicyPatch{}, fmt.Errorf("--author-priority-weights: %w", err)
	}
	if err := setFreezeWindowsJSONPtr(&patch.FreezeWindows, *freezeWindowsJSON); err != nil {
		return railclient.PolicyPatch{}, fmt.Errorf("--freeze-windows: %w", err)
	}
	return patch, nil
}
