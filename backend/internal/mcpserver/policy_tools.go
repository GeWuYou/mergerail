package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func policyToolDefinitions() []toolDefinition {
	namingSchema := policyNamingSchema()
	defs := repoOverrideToolDefinitions(namingSchema)
	return append(defs, globalPolicyAndPoolToolDefinitions(namingSchema)...)
}

func policyFreezeWindowsSchema() map[string]any {
	return map[string]any{
		"type":        "array",
		"description": "Recurring UTC maintenance windows or one-shot ad-hoc merge freeze windows.",
		"items": map[string]any{
			"type":     "object",
			"required": []string{"name"},
			"properties": map[string]any{
				"name":                map[string]any{"type": "string"},
				"days_of_week":        map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 0, "maximum": 6}},
				"start_utc":           map[string]any{"type": "string", "description": "HH:MM UTC"},
				"end_utc":             map[string]any{"type": "string", "description": "HH:MM UTC"},
				"until":               map[string]any{"type": "string", "format": "date-time"},
				"reason":              map[string]any{"type": "string"},
				"allow_urgent_bypass": map[string]any{"type": "boolean"},
			},
		},
	}
}

func policyQuarantinedChecksSchema() map[string]any {
	return map[string]any{
		"type":        "array",
		"description": "Checks temporarily exempted from blocking merges until optional expires_at timestamp.",
		"items": map[string]any{
			"type":     "object",
			"required": []string{"name"},
			"properties": map[string]any{
				"name":       map[string]any{"type": "string"},
				"reason":     map[string]any{"type": "string"},
				"expires_at": map[string]any{"type": "string", "format": "date-time"},
			},
		},
	}
}

func policyLanesSchema() map[string]any {
	return map[string]any{
		"type":        "array",
		"description": "Opt-in monorepo scheduling lanes mapping lane names to path globs.",
		"items": map[string]any{
			"type":     "object",
			"required": []string{"name", "paths"},
			"properties": map[string]any{
				"name":  map[string]any{"type": "string", "description": "Lane identifier (reserved: shared)"},
				"paths": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Slash-separated path globs (supports **)"},
			},
		},
	}
}

func policyNamingSchema() map[string]any {
	return map[string]any{
		"type":        "object",
		"description": "Optional naming template overrides (prefer mq_get_naming / mq_preview_naming / mq_set_naming for discovery, preview, and reset).",
		"properties": map[string]any{
			"candidate_pr_title":  map[string]any{"type": "string"},
			"merge_commit_title":  map[string]any{"type": "string"},
			"merge_commit_body":   map[string]any{"type": "string"},
			"squash_commit_title": map[string]any{"type": "string"},
			"squash_commit_body":  map[string]any{"type": "string"},
		},
	}
}

func repoOverrideToolDefinitions(namingSchema map[string]any) []toolDefinition {
	return []toolDefinition{
		{
			Name:        "mq_get_policy",
			Description: "Get the current global merge queue policy configuration (including version for optimistic concurrency).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mq_list_repo_overrides",
			Description: "List all per-repository merge queue policy overrides stored in MergeRail.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mq_get_effective_policy",
			Description: "Resolve the effective 4-layer merge queue policy and field-level provenance for a repository without listing open pull requests.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo"},
				"properties": map[string]any{
					"repo":              map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
					"base_branch":       map[string]any{"type": "string", "description": "Optional base branch ref for in-repo policy files (defaults to main)"},
					"include_repo_file": map[string]any{"type": "boolean", "description": "When true (default), include in-repo .mergerail.toml; when false, resolve strictly from local state"},
				},
			},
		},
		{
			Name:        "mq_set_repo_override",
			Description: "Create or partially update a per-repository merge queue policy override (merges onto existing override). For naming template changes, prefer mq_get_naming / mq_preview_naming / mq_set_naming.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo"},
				"properties": map[string]any{
					"repo":                                   map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
					"paused":                                 map[string]any{"type": "boolean"},
					"preview_only":                           map[string]any{"type": "boolean", "description": "When true, preview before/after/changes without mutating policy state"},
					"dry_run":                                map[string]any{"type": "boolean", "description": "Set the repository override's merge-queue dry_run mode"},
					"enrollment_mode":                        map[string]any{"type": "string", "enum": []string{"label", "auto_ready", "auto_merge"}},
					"merge_method":                           map[string]any{"type": "string", "enum": []string{"auto", "merge", "squash", "rebase", "rebase-merge", "fast-forward-only"}},
					"update_style":                           map[string]any{"type": "string", "enum": []string{"merge", "rebase"}},
					"delete_branch_after_merge":              map[string]any{"type": "string", "enum": []string{"repo_default", "true", "false"}},
					"required_checks_mode":                   map[string]any{"type": "string", "enum": []string{"branch_protection", "explicit", "any_success"}},
					"explicit_required_checks":               map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"pre_enqueue_required_checks":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"queue_required_checks":                  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"on_active_push":                         map[string]any{"type": "string", "enum": []string{"reverify", "requeue_tail", "eject"}},
					"ci_timeout_min":                         map[string]any{"type": "integer", "minimum": 1, "maximum": 360},
					"ci_queue_wait_timeout_min":              map[string]any{"type": "integer", "minimum": 0, "maximum": 1440},
					"ci_early_fail_fast":                     map[string]any{"type": "boolean"},
					"ci_flaky_retry_max":                     map[string]any{"type": "integer", "minimum": 0, "maximum": 3},
					"ci_flaky_retry_max_failed_jobs":         map[string]any{"type": "integer", "minimum": 1, "maximum": 5},
					"ci_flaky_retry_job_patterns":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"quarantined_checks":                     policyQuarantinedChecksSchema(),
					"lane_carry_green_on_disjoint_base":      map[string]any{"type": "boolean"},
					"cancel_superseded_main_ci":              map[string]any{"type": "boolean"},
					"cancel_queued_pr_ci":                    map[string]any{"type": "boolean"},
					"pr_commit_status_enabled":               map[string]any{"type": "boolean"},
					"pr_commit_status_context":               map[string]any{"type": "string"},
					"pr_commands_enabled":                    map[string]any{"type": "boolean"},
					"require_approvals_before_enqueue":       map[string]any{"type": "boolean"},
					"require_codeowners_approval":            map[string]any{"type": "boolean"},
					"dismiss_stale_approvals_on_head_change": map[string]any{"type": "boolean"},
					"codeowners_team_members":                map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}},
					"auto_pause_on_red_main":                 map[string]any{"type": "boolean"},
					"auto_resume_on_green_main":              map[string]any{"type": "boolean"},
					"red_main_workflows":                     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"priority_aging_sec_per_point":           map[string]any{"type": "integer", "minimum": 0, "maximum": 86400},
					"max_preemptions_per_pr":                 map[string]any{"type": "integer", "minimum": 0, "maximum": 100},
					"auto_ready_skip_failed_ci":              map[string]any{"type": "boolean"},
					"preempt_on_urgent":                      map[string]any{"type": "boolean"},
					"freeze_windows":                         policyFreezeWindowsSchema(),
					"lanes":                                  policyLanesSchema(),
					"author_priority_weights":                map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer", "minimum": 0, "maximum": 1000}},
					"bot_authors":                            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"superseded_main_workflows":              map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"batch_enabled":                          map[string]any{"type": "boolean"},
					"batch_max_size":                         map[string]any{"type": "integer", "minimum": 2, "maximum": 10},
					"batch_min_wait_sec":                     map[string]any{"type": "integer", "minimum": 0, "maximum": 300},
					"batch_fallback_strategy":                map[string]any{"type": "string", "enum": []string{"bisect", "serial"}},
					"batch_commit_style":                     map[string]any{"type": "string", "enum": []string{"merge", "squash"}},
					"speculative_depth":                      map[string]any{"type": "integer", "minimum": 1, "maximum": 4},
					"runner_backpressure_enabled":            map[string]any{"type": "boolean"},
					"runner_backpressure_waiting_threshold":  map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
					"naming":                                 namingSchema,
				},
			},
		},
		{
			Name:        "mq_delete_repo_override",
			Description: "Delete a per-repository merge queue policy override so it inherits global defaults again.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo"},
				"properties": map[string]any{
					"repo": map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
				},
			},
		},
	}
}

type setRepoOverrideArgs struct {
	Repo                               string                        `json:"repo"`
	Paused                             *bool                         `json:"paused"`
	PreviewOnly                        *bool                         `json:"preview_only"`
	DryRun                             *bool                         `json:"dry_run"`
	EnrollmentMode                     *string                       `json:"enrollment_mode"`
	MergeMethod                        *string                       `json:"merge_method"`
	UpdateStyle                        *string                       `json:"update_style"`
	DeleteBranchAfterMerge             *string                       `json:"delete_branch_after_merge"`
	RequiredChecksMode                 *string                       `json:"required_checks_mode"`
	ExplicitRequiredChecks             *[]string                     `json:"explicit_required_checks"`
	PreEnqueueRequiredChecks           *[]string                     `json:"pre_enqueue_required_checks"`
	QueueRequiredChecks                *[]string                     `json:"queue_required_checks"`
	OnActivePush                       *string                       `json:"on_active_push"`
	CITimeoutMin                       *int                          `json:"ci_timeout_min"`
	CIQueueWaitTimeoutMin              *int                          `json:"ci_queue_wait_timeout_min"`
	CIEarlyFailFast                    *bool                         `json:"ci_early_fail_fast"`
	CIFlakyRetryMax                    *int                          `json:"ci_flaky_retry_max"`
	CIFlakyRetryMaxFailedJobs          *int                          `json:"ci_flaky_retry_max_failed_jobs"`
	CIFlakyRetryJobPatterns            *[]string                     `json:"ci_flaky_retry_job_patterns"`
	QuarantinedChecks                  *[]generated.QuarantinedCheck `json:"quarantined_checks"`
	LaneCarryGreenOnDisjointBase       *bool                         `json:"lane_carry_green_on_disjoint_base"`
	CancelSupersededMainCI             *bool                         `json:"cancel_superseded_main_ci"`
	CancelQueuedPRCI                   *bool                         `json:"cancel_queued_pr_ci"`
	PRCommitStatusEnabled              *bool                         `json:"pr_commit_status_enabled"`
	PRCommitStatusContext              *string                       `json:"pr_commit_status_context"`
	PRCommandsEnabled                  *bool                         `json:"pr_commands_enabled"`
	RequireApprovalsBeforeEnqueue      *bool                         `json:"require_approvals_before_enqueue"`
	RequireCodeownersApproval          *bool                         `json:"require_codeowners_approval"`
	DismissStaleApprovalsOnHeadChange  *bool                         `json:"dismiss_stale_approvals_on_head_change"`
	CodeownersTeamMembers              *map[string][]string          `json:"codeowners_team_members"`
	AutoPauseOnRedMain                 *bool                         `json:"auto_pause_on_red_main"`
	AutoResumeOnGreenMain              *bool                         `json:"auto_resume_on_green_main"`
	RedMainWorkflows                   *[]string                     `json:"red_main_workflows"`
	PriorityAgingSecPerPoint           *int                          `json:"priority_aging_sec_per_point"`
	MaxPreemptionsPerPR                *int                          `json:"max_preemptions_per_pr"`
	AutoReadySkipFailedCI              *bool                         `json:"auto_ready_skip_failed_ci"`
	PreemptOnUrgent                    *bool                         `json:"preempt_on_urgent"`
	FreezeWindows                      *[]generated.FreezeWindow     `json:"freeze_windows"`
	Lanes                              *[]generated.QueueLane        `json:"lanes"`
	AuthorPriorityWeights              *map[string]int               `json:"author_priority_weights"`
	BotAuthors                         *[]string                     `json:"bot_authors"`
	SupersededMainWorkflows            *[]string                     `json:"superseded_main_workflows"`
	BatchEnabled                       *bool                         `json:"batch_enabled"`
	BatchMaxSize                       *int                          `json:"batch_max_size"`
	BatchMinWaitSec                    *int                          `json:"batch_min_wait_sec"`
	BatchFallbackStrategy              *string                       `json:"batch_fallback_strategy"`
	BatchCommitStyle                   *string                       `json:"batch_commit_style"`
	SpeculativeDepth                   *int                          `json:"speculative_depth"`
	RunnerBackpressureEnabled          *bool                         `json:"runner_backpressure_enabled"`
	RunnerBackpressureWaitingThreshold *int                          `json:"runner_backpressure_waiting_threshold"`
	Naming                             *generated.NamingTemplates    `json:"naming"`
}

func (a setRepoOverrideArgs) toPatch() railclient.RepoOverridePatch {
	return railclient.RepoOverridePatch{
		Paused:                             a.Paused,
		DryRun:                             a.DryRun,
		EnrollmentMode:                     a.EnrollmentMode,
		MergeMethod:                        a.MergeMethod,
		UpdateStyle:                        a.UpdateStyle,
		DeleteBranchAfterMerge:             a.DeleteBranchAfterMerge,
		RequiredChecksMode:                 a.RequiredChecksMode,
		ExplicitRequiredChecks:             a.ExplicitRequiredChecks,
		PreEnqueueRequiredChecks:           a.PreEnqueueRequiredChecks,
		QueueRequiredChecks:                a.QueueRequiredChecks,
		OnActivePush:                       a.OnActivePush,
		CITimeoutMin:                       a.CITimeoutMin,
		CIQueueWaitTimeoutMin:              a.CIQueueWaitTimeoutMin,
		CIEarlyFailFast:                    a.CIEarlyFailFast,
		CIFlakyRetryMax:                    a.CIFlakyRetryMax,
		CIFlakyRetryMaxFailedJobs:          a.CIFlakyRetryMaxFailedJobs,
		CIFlakyRetryJobPatterns:            a.CIFlakyRetryJobPatterns,
		QuarantinedChecks:                  a.QuarantinedChecks,
		LaneCarryGreenOnDisjointBase:       a.LaneCarryGreenOnDisjointBase,
		CancelSupersededMainCI:             a.CancelSupersededMainCI,
		CancelQueuedPRCI:                   a.CancelQueuedPRCI,
		PRCommitStatusEnabled:              a.PRCommitStatusEnabled,
		PRCommitStatusContext:              a.PRCommitStatusContext,
		PRCommandsEnabled:                  a.PRCommandsEnabled,
		RequireApprovalsBeforeEnqueue:      a.RequireApprovalsBeforeEnqueue,
		RequireCodeownersApproval:          a.RequireCodeownersApproval,
		DismissStaleApprovalsOnHeadChange:  a.DismissStaleApprovalsOnHeadChange,
		CodeownersTeamMembers:              a.CodeownersTeamMembers,
		AutoPauseOnRedMain:                 a.AutoPauseOnRedMain,
		AutoResumeOnGreenMain:              a.AutoResumeOnGreenMain,
		RedMainWorkflows:                   a.RedMainWorkflows,
		PriorityAgingSecPerPoint:           a.PriorityAgingSecPerPoint,
		MaxPreemptionsPerPR:                a.MaxPreemptionsPerPR,
		AutoReadySkipFailedCI:              a.AutoReadySkipFailedCI,
		PreemptOnUrgent:                    a.PreemptOnUrgent,
		FreezeWindows:                      a.FreezeWindows,
		Lanes:                              a.Lanes,
		AuthorPriorityWeights:              a.AuthorPriorityWeights,
		BotAuthors:                         a.BotAuthors,
		SupersededMainWorkflows:            a.SupersededMainWorkflows,
		BatchEnabled:                       a.BatchEnabled,
		BatchMaxSize:                       a.BatchMaxSize,
		BatchMinWaitSec:                    a.BatchMinWaitSec,
		BatchFallbackStrategy:              a.BatchFallbackStrategy,
		BatchCommitStyle:                   a.BatchCommitStyle,
		SpeculativeDepth:                   a.SpeculativeDepth,
		RunnerBackpressureEnabled:          a.RunnerBackpressureEnabled,
		RunnerBackpressureWaitingThreshold: a.RunnerBackpressureWaitingThreshold,
		Naming:                             a.Naming,
	}
}

func (s *Server) callSetRepoOverride(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var a setRepoOverrideArgs
	if err := json.Unmarshal(rawArgs, &a); err != nil {
		return nil, err
	}
	owner, repo, ok := splitRepo(a.Repo)
	if !ok {
		return nil, fmt.Errorf("invalid repo %q: expected owner/repo", a.Repo)
	}
	patch := a.toPatch()
	if a.PreviewOnly != nil && *a.PreviewOnly {
		return s.dryRunSetRepoOverride(ctx, owner, repo, patch)
	}
	return s.client.PatchRepoOverride(ctx, owner, repo, patch)
}

func (s *Server) callGetEffectivePolicy(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var a struct {
		Repo            string `json:"repo"`
		BaseBranch      string `json:"base_branch"`
		IncludeRepoFile *bool  `json:"include_repo_file"`
	}
	if err := json.Unmarshal(rawArgs, &a); err != nil {
		return nil, err
	}
	owner, repo, ok := splitRepo(a.Repo)
	if !ok {
		return nil, fmt.Errorf("invalid repo %q: expected owner/repo", a.Repo)
	}
	return s.client.GetRepoEffectivePolicy(ctx, owner, repo, a.BaseBranch, a.IncludeRepoFile)
}
