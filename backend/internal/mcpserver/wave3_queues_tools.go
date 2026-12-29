package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
)

func wave3QueueToolDefinitions() []toolDefinition {
	return []toolDefinition{
		{
			Name:        "mq_list_open_pulls",
			Description: "List open pull requests from the forge for a repository along with whether each PR is already queued.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo"},
				"properties": map[string]any{
					"repo": map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
				},
			},
		},
		{
			Name:        "mq_enqueue_pr",
			Description: "Manually enqueue an open pull request into the repository merge queue.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo", "pr"},
				"properties": map[string]any{
					"repo": map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
					"pr":   map[string]any{"type": "integer", "minimum": 1, "description": "Pull request number"},
				},
			},
		},
		{
			Name:        "mq_set_pr_priority",
			Description: "Adjust the scheduling priority weight (0-1000, lower runs sooner) or named tier (urgent, high, normal, low) of a queued pull request.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"repo", "pr"},
				"properties": map[string]any{
					"repo":   map[string]any{"type": "string", "description": "Repository full name (owner/repo)"},
					"pr":     map[string]any{"type": "integer", "minimum": 1, "description": "Pull request number"},
					"weight": map[string]any{"type": "integer", "minimum": 0, "maximum": 1000, "description": "Explicit priority weight (0-1000)"},
					"tier":   map[string]any{"type": "string", "enum": []string{"urgent", "high", "normal", "low"}, "description": "Optional priority tier preset"},
				},
			},
		},
	}
}

func (s *Server) callWave3QueueTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, bool, error) {
	switch name {
	case "mq_list_open_pulls":
		res, err := repoOnlyOp(s.client.ListRepoOpenPulls)(ctx, rawArgs)
		return res, true, err
	case "mq_enqueue_pr":
		res, err := prOnlyOp("mq_enqueue_pr", s.client.EnqueuePR)(ctx, rawArgs)
		return res, true, err
	case "mq_set_pr_priority":
		res, err := s.callSetPRPriority(ctx, rawArgs)
		return res, true, err
	default:
		return nil, false, nil
	}
}

func (s *Server) callSetPRPriority(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var a struct {
		Repo   string `json:"repo"`
		PR     int    `json:"pr"`
		Weight *int   `json:"weight"`
		Tier   string `json:"tier"`
	}
	if err := json.Unmarshal(rawArgs, &a); err != nil {
		return nil, err
	}
	owner, repo, ok := splitRepo(a.Repo)
	if !ok {
		return nil, fmt.Errorf("invalid repo %q: expected owner/repo", a.Repo)
	}
	if a.PR <= 0 {
		return nil, fmt.Errorf("pr number > 0 is required for mq_set_pr_priority")
	}
	req := generated.SetPriorityRequest{Weight: a.Weight}
	if t := strings.TrimSpace(a.Tier); t != "" {
		tier := generated.SetPriorityRequestTier(t)
		req.Tier = &tier
	}
	return s.client.SetPRPriority(ctx, owner, repo, a.PR, req)
}
