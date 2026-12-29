package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/GeWuYou/mergerail/internal/railclient"
)

func p1ToolDefinitions() []toolDefinition {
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
			Name:        "mq_hold_pr",
			Description: "Place a pull request on hold and remove it from active merge queue scheduling.",
			InputSchema: repoPRSchema(),
		},
		{
			Name:        "mq_unhold_pr",
			Description: "Remove hold labels from a pull request and resume merge queue eligibility.",
			InputSchema: repoPRSchema(),
		},
		{
			Name:        "mq_dequeue_pr",
			Description: "Cleanly dequeue a pull request from the merge queue without stamping a failed label.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo", "pr"},
				"properties": map[string]any{
					"repo":   map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
					"pr":     map[string]any{"type": "integer", "minimum": 1, "description": "Pull request number"},
					"reason": map[string]any{"type": "string", "description": "Optional reason recorded on the dequeue audit event"},
				},
			},
		},
		{
			Name:        "mq_list_stacks",
			Description: "List auto-discovered active stacked pull request chains for a repository.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo"},
				"properties": map[string]any{
					"repo": map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
				},
			},
		},
		{
			Name:        "mq_wait_batch",
			Description: "Wait for an active speculative batch on a repository to reach a terminal state (MERGED, FALLBACK, or ABORTED), emitting notifications/progress heartbeats.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo"},
				"properties": map[string]any{
					"repo":        map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
					"batch_id":    map[string]any{"type": "string", "description": "Optional specific batch UUIDv7 (defaults to current active batch)"},
					"timeout_sec": map[string]any{"type": "integer", "minimum": 1, "maximum": 300, "description": "Maximum seconds to wait before returning current state (default 60, max 300)"},
				},
			},
		},
	}
}

func (s *Server) callP1Tool(ctx context.Context, name string, rawArgs json.RawMessage) (any, bool, error) {
	switch name {
	case "mq_hold_pr":
		res, err := prOnlyOp("mq_hold_pr", s.client.HoldPR)(ctx, rawArgs)
		return res, true, err
	case "mq_unhold_pr":
		res, err := prOnlyOp("mq_unhold_pr", s.client.UnholdPR)(ctx, rawArgs)
		return res, true, err
	case "mq_dequeue_pr":
		res, err := s.callDequeuePR(ctx, rawArgs)
		return res, true, err
	case "mq_list_stacks":
		res, err := repoOnlyOp(s.client.ListRepoStacks)(ctx, rawArgs)
		return res, true, err
	case "mq_wait_batch":
		res, err := s.callWaitBatch(ctx, rawArgs)
		return res, true, err
	default:
		return nil, false, nil
	}
}

func (s *Server) callDequeuePR(ctx context.Context, rawArgs json.RawMessage) (any, error) {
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
		return nil, fmt.Errorf("pr number > 0 is required for mq_dequeue_pr")
	}
	return s.client.DequeuePR(ctx, owner, repo, a.PR, a.Reason)
}

func (s *Server) callWaitBatch(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var a struct {
		Repo       string `json:"repo"`
		BatchID    string `json:"batch_id"`
		TimeoutSec int    `json:"timeout_sec"`
	}
	if err := json.Unmarshal(rawArgs, &a); err != nil {
		return nil, err
	}
	owner, repo, ok := splitRepo(a.Repo)
	if !ok {
		return nil, fmt.Errorf("invalid repo %q: expected owner/repo", a.Repo)
	}
	timeoutSec := a.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = 60
	}
	if timeoutSec > 300 {
		timeoutSec = 300
	}
	return s.client.WaitBatch(ctx, owner, repo, railclient.WaitBatchOptions{
		BatchID: a.BatchID,
		Timeout: time.Duration(timeoutSec) * time.Second,
		OnProgress: func(progress int, message string) {
			ReportProgress(ctx, progress, message)
		},
	})
}
