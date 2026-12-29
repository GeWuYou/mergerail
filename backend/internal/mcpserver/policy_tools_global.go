package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func globalPolicyAndPoolToolDefinitions(namingSchema map[string]any) []toolDefinition {
	return []toolDefinition{
		{
			Name:        "mq_patch_policy",
			Description: "Partially update global merge queue policy settings with automatic CAS version handling. For naming template changes, prefer mq_get_naming / mq_preview_naming / mq_set_naming.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"enabled":                                map[string]any{"type": "boolean"},
					"preview_only":                           map[string]any{"type": "boolean", "description": "When true, preview before/after/changes without mutating global policy state"},
					"dry_run":                                map[string]any{"type": "boolean", "description": "Set the global policy's merge-queue dry_run mode"},
					"enrollment_mode":                        map[string]any{"type": "string", "enum": []string{"label", "auto_ready", "auto_merge"}},
					"merge_method":                           map[string]any{"type": "string", "enum": []string{"auto", "merge", "squash", "rebase", "rebase-merge", "fast-forward-only"}},
					"update_style":                           map[string]any{"type": "string", "enum": []string{"merge", "rebase"}},
					"delete_branch_after_merge":              map[string]any{"type": "string", "enum": []string{"repo_default", "true", "false"}},
					"pre_enqueue_required_checks":            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"queue_required_checks":                  map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"on_active_push":                         map[string]any{"type": "string", "enum": []string{"reverify", "requeue_tail", "eject"}},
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
					"author_priority_weights":                map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "integer", "minimum": 0, "maximum": 1000}},
					"bot_authors":                            map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"batch_enabled":                          map[string]any{"type": "boolean"},
					"batch_max_size":                         map[string]any{"type": "integer", "minimum": 2, "maximum": 10},
					"batch_min_wait_sec":                     map[string]any{"type": "integer", "minimum": 0, "maximum": 300},
					"batch_fallback_strategy":                map[string]any{"type": "string", "enum": []string{"bisect", "serial"}},
					"batch_commit_style":                     map[string]any{"type": "string", "enum": []string{"merge", "squash"}},
					"speculative_depth":                      map[string]any{"type": "integer", "minimum": 1, "maximum": 4},
					"runner_backpressure_enabled":            map[string]any{"type": "boolean"},
					"runner_backpressure_waiting_threshold":  map[string]any{"type": "integer", "minimum": 1, "maximum": 200},
					"naming":                                 namingSchema,
					"repo_allowlist":                         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"repo_denylist":                          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
		},
		{
			Name:        "mq_list_pools",
			Description: "List all configured runner concurrency pools and their repository match patterns.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mq_upsert_pool",
			Description: "Create or update a runner concurrency pool limiting simultaneous active merge pipelines across matching repositories.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name", "max_active"},
				"properties": map[string]any{
					"name":          map[string]any{"type": "string", "description": "Runner pool name"},
					"max_active":    map[string]any{"type": "integer", "minimum": 1, "description": "Maximum concurrent active pipelines"},
					"enabled":       map[string]any{"type": "boolean", "description": "Whether the pool is enabled (default true)"},
					"repo_patterns": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Glob patterns matching owner/repo (default [\"*\"])"},
				},
			},
		},
		{
			Name:        "mq_delete_pool",
			Description: "Delete a runner concurrency pool by name.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"name"},
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Runner pool name"},
				},
			},
		},
		{
			Name:        "mq_reconcile_all",
			Description: "Trigger an immediate merge queue reconciliation pass across all managed repositories.",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

type patchPolicyArgs struct {
	Enabled                            *bool                         `json:"enabled"`
	PreviewOnly                        *bool                         `json:"preview_only"`
	DryRun                             *bool                         `json:"dry_run"`
	EnrollmentMode                     *string                       `json:"enrollment_mode"`
	MergeMethod                        *string                       `json:"merge_method"`
	UpdateStyle                        *string                       `json:"update_style"`
	DeleteBranchAfterMerge             *string                       `json:"delete_branch_after_merge"`
	PreEnqueueRequiredChecks           *[]string                     `json:"pre_enqueue_required_checks"`
	QueueRequiredChecks                *[]string                     `json:"queue_required_checks"`
	OnActivePush                       *string                       `json:"on_active_push"`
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
	AuthorPriorityWeights              *map[string]int               `json:"author_priority_weights"`
	BotAuthors                         *[]string                     `json:"bot_authors"`
	BatchEnabled                       *bool                         `json:"batch_enabled"`
	BatchMaxSize                       *int                          `json:"batch_max_size"`
	BatchMinWaitSec                    *int                          `json:"batch_min_wait_sec"`
	BatchFallbackStrategy              *string                       `json:"batch_fallback_strategy"`
	BatchCommitStyle                   *string                       `json:"batch_commit_style"`
	SpeculativeDepth                   *int                          `json:"speculative_depth"`
	RunnerBackpressureEnabled          *bool                         `json:"runner_backpressure_enabled"`
	RunnerBackpressureWaitingThreshold *int                          `json:"runner_backpressure_waiting_threshold"`
	Naming                             *generated.NamingTemplates    `json:"naming"`
	RepoAllowlist                      *[]string                     `json:"repo_allowlist"`
	RepoDenylist                       *[]string                     `json:"repo_denylist"`
}

func (a patchPolicyArgs) toPatch() railclient.PolicyPatch {
	return railclient.PolicyPatch{
		Enabled:                            a.Enabled,
		DryRun:                             a.DryRun,
		EnrollmentMode:                     a.EnrollmentMode,
		MergeMethod:                        a.MergeMethod,
		UpdateStyle:                        a.UpdateStyle,
		DeleteBranchAfterMerge:             a.DeleteBranchAfterMerge,
		PreEnqueueRequiredChecks:           a.PreEnqueueRequiredChecks,
		QueueRequiredChecks:                a.QueueRequiredChecks,
		OnActivePush:                       a.OnActivePush,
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
		AuthorPriorityWeights:              a.AuthorPriorityWeights,
		BotAuthors:                         a.BotAuthors,
		BatchEnabled:                       a.BatchEnabled,
		BatchMaxSize:                       a.BatchMaxSize,
		BatchMinWaitSec:                    a.BatchMinWaitSec,
		BatchFallbackStrategy:              a.BatchFallbackStrategy,
		BatchCommitStyle:                   a.BatchCommitStyle,
		SpeculativeDepth:                   a.SpeculativeDepth,
		RunnerBackpressureEnabled:          a.RunnerBackpressureEnabled,
		RunnerBackpressureWaitingThreshold: a.RunnerBackpressureWaitingThreshold,
		Naming:                             a.Naming,
		RepoAllowlist:                      a.RepoAllowlist,
		RepoDenylist:                       a.RepoDenylist,
	}
}

func (s *Server) callPatchPolicy(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var a patchPolicyArgs
	if err := json.Unmarshal(rawArgs, &a); err != nil {
		return nil, err
	}
	patch := a.toPatch()
	if a.PreviewOnly != nil && *a.PreviewOnly {
		return s.dryRunPatchPolicy(ctx, patch)
	}
	return s.client.PatchGlobalPolicy(ctx, patch)
}

func (s *Server) callUpsertPool(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var a struct {
		Name         string    `json:"name"`
		MaxActive    int       `json:"max_active"`
		Enabled      *bool     `json:"enabled"`
		RepoPatterns *[]string `json:"repo_patterns"`
	}
	if err := json.Unmarshal(rawArgs, &a); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(a.Name)
	if name == "" {
		return nil, fmt.Errorf("pool name is required")
	}
	if a.MaxActive < 1 {
		return nil, fmt.Errorf("max_active must be >= 1")
	}
	enabled := true
	if a.Enabled != nil {
		enabled = *a.Enabled
	}
	patterns := []string{"*"}
	if a.RepoPatterns != nil {
		patterns = append([]string(nil), (*a.RepoPatterns)...)
	}
	return s.client.UpsertRunnerPool(ctx, name, generated.RunnerPool{
		Name:         name,
		MaxActive:    a.MaxActive,
		Enabled:      enabled,
		RepoPatterns: patterns,
	})
}

func (s *Server) callDeletePool(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var a struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rawArgs, &a); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(a.Name)
	if name == "" {
		return nil, fmt.Errorf("pool name is required")
	}
	return s.client.DeleteRunnerPool(ctx, name)
}
