package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
)

func queueOpsToolDefinitions() []toolDefinition {
	repoOnlySchema := func() map[string]any {
		return map[string]any{
			"type":     "object",
			"required": []string{"repo"},
			"properties": map[string]any{
				"repo": map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
			},
		}
	}
	repoPRSchema := func() map[string]any {
		return map[string]any{
			"type":     "object",
			"required": []string{"repo", "pr"},
			"properties": map[string]any{
				"repo": map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
				"pr":   map[string]any{"type": "integer", "minimum": 1, "description": "Pull request number"},
			},
		}
	}

	return []toolDefinition{
		{
			Name:        "mq_reconcile_repo",
			Description: "Schedule an immediate idempotent merge queue reconciliation pass for one repository.",
			InputSchema: repoOnlySchema(),
		},
		{
			Name:        "mq_pause_repo",
			Description: "Pause merge queue processing for a repository (idempotent; does not eject queued PRs).",
			InputSchema: repoOnlySchema(),
		},
		{
			Name:        "mq_resume_repo",
			Description: "Resume merge queue processing for a paused repository (idempotent).",
			InputSchema: repoOnlySchema(),
		},
		{
			Name:        "mq_retry_pr",
			Description: "Re-enqueue a previously ejected or removed pull request into the repository merge queue.",
			InputSchema: repoPRSchema(),
		},
		{
			Name:        "mq_rerun_failed_pr",
			Description: "Trigger a Forge CI rerun for failed jobs on an active queued pull request.",
			InputSchema: repoPRSchema(),
		},
		{
			Name:        "mq_promote_pr",
			Description: "Promote a queued pull request to high priority near the front of its repository merge queue.",
			InputSchema: repoPRSchema(),
		},
		{
			Name:        "mq_abort_batch",
			Description: "Destructively abort the active speculative batch for a repository, closing its ephemeral batch PR/branch and falling back its members to the serial queue.",
			InputSchema: repoOnlySchema(),
		},
		{
			Name:        "mq_eject_pr",
			Description: "Destructively eject a pull request from a repository merge queue with an optional explanation reason.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo", "pr"},
				"properties": map[string]any{
					"repo":   map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
					"pr":     map[string]any{"type": "integer", "minimum": 1, "description": "Pull request number"},
					"reason": map[string]any{"type": "string", "description": "Optional reason recorded on the ejection event and PR comment"},
				},
			},
		},
		{
			Name:        "mq_sync_repo_labels",
			Description: "Ensure standard MergeRail merge-queue labels exist on a repository (idempotent; requires repos.write).",
			InputSchema: repoOnlySchema(),
		},
		{
			Name:        "mq_enable_batch_prereqs",
			Description: "Enable speculative batch repository merge prerequisites on the Forge (fast-forward-only, manual merge, autodetect manual merge; idempotent; requires repos.write).",
			InputSchema: repoOnlySchema(),
		},
	}
}

func (s *Server) callQueueOpsTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, bool, error) {
	handlers := map[string]toolHandler{
		"mq_reconcile_repo":       repoOnlyOp(s.client.ReconcileRepo),
		"mq_pause_repo":           repoOnlyOp(s.client.PauseRepo),
		"mq_resume_repo":          repoOnlyOp(s.client.ResumeRepo),
		"mq_abort_batch":          repoOnlyOp(s.client.AbortRepoBatch),
		"mq_enable_batch_prereqs": repoOnlyOp(s.client.EnableRepoBatchPrerequisites),
		"mq_sync_repo_labels":     repoOnlyOp(s.client.SyncRepoLabels),
		"mq_retry_pr":             prOnlyOp("mq_retry_pr", s.client.RetryPR),
		"mq_rerun_failed_pr":      prOnlyOp("mq_rerun_failed_pr", s.client.RerunFailedPR),
		"mq_promote_pr":           prOnlyOp("mq_promote_pr", s.client.PromotePR),
		"mq_eject_pr":             s.callEjectPR,
	}
	fn, ok := handlers[name]
	if !ok {
		return nil, false, nil
	}
	res, err := fn(ctx, rawArgs)
	return res, true, err
}

func repoOnlyOp[T any](fn func(context.Context, string, string) (T, error)) toolHandler {
	return func(ctx context.Context, rawArgs json.RawMessage) (any, error) {
		var a struct {
			Repo string `json:"repo"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		owner, repo, ok := splitRepo(a.Repo)
		if !ok {
			return nil, fmt.Errorf("invalid repo %q: expected owner/repo", a.Repo)
		}
		return fn(ctx, owner, repo)
	}
}

func prOnlyOp[T any](toolName string, fn func(context.Context, string, string, int) (T, error)) toolHandler {
	return func(ctx context.Context, rawArgs json.RawMessage) (any, error) {
		var a struct {
			Repo string `json:"repo"`
			PR   int    `json:"pr"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, err
		}
		owner, repo, ok := splitRepo(a.Repo)
		if !ok {
			return nil, fmt.Errorf("invalid repo %q: expected owner/repo", a.Repo)
		}
		if a.PR <= 0 {
			return nil, fmt.Errorf("pr number > 0 is required for %s", toolName)
		}
		return fn(ctx, owner, repo, a.PR)
	}
}

func (s *Server) callEjectPR(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var a struct {
		Repo   string `json:"repo"`
		PR     int    `json:"pr"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(rawArgs, &a); err != nil {
		return nil, err
	}
	owner, repo, ok := splitRepo(a.Repo)
	if !ok {
		return nil, fmt.Errorf("invalid repo %q: expected owner/repo", a.Repo)
	}
	if a.PR <= 0 {
		return nil, fmt.Errorf("pr number > 0 is required for mq_eject_pr")
	}
	return s.client.EjectPR(ctx, owner, repo, a.PR, a.Reason)
}
