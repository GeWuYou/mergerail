package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func p2ToolDefinitions() []toolDefinition {
	return []toolDefinition{
		{
			Name:        "mq_evaluate_policy_rules",
			Description: "Validate and dry-run evaluate ordered conditional policy [[rules]] against branch, changed paths, labels, and CODEOWNERS.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"base_branch"},
				"properties": map[string]any{
					"repo":               map[string]any{"type": "string", "description": "Optional repository full name (owner/repo)"},
					"base_branch":        map[string]any{"type": "string", "description": "Target base branch name (e.g. main, release/1.0)"},
					"changed_files":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Changed file paths to match against path globs and CODEOWNERS"},
					"labels":             map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "PR labels"},
					"codeowners":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Explicit CODEOWNERS owners to include"},
					"codeowners_content": map[string]any{"type": "string", "description": "Optional inline CODEOWNERS file content for dry-run resolution"},
					"rules":              map[string]any{"type": "array", "description": "Optional candidate PolicyRule array overriding effective repo/global rules"},
				},
			},
		},
		{
			Name:        "mq_export_audit_logs",
			Description: "Export security and administrative audit logs in SIEM-ready JSONL or CSV format (admin only).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"format":   map[string]any{"type": "string", "enum": []string{"jsonl", "csv"}, "description": "Export format (default jsonl)"},
					"category": map[string]any{"type": "string", "description": "Optional category filter: auth|access|policy|repo|system"},
					"action":   map[string]any{"type": "string", "description": "Optional audit action filter"},
					"result":   map[string]any{"type": "string", "description": "Optional result filter: success|denied|failed"},
					"actor":    map[string]any{"type": "string", "description": "Optional actor filter"},
					"q":        map[string]any{"type": "string", "description": "Optional search substring"},
					"since":    map[string]any{"type": "string", "description": "Optional RFC3339 lower bound timestamp"},
					"until":    map[string]any{"type": "string", "description": "Optional RFC3339 upper bound timestamp"},
				},
			},
		},
		{
			Name:        "mq_list_offsite_backups",
			Description: "List encrypted offsite backup archives and provider cron schedule status (admin only).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mq_push_offsite_backup",
			Description: "Create an AES-256-GCM encrypted SQLite backup snapshot, upload offsite, and enforce retention (admin only).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
		{
			Name:        "mq_restore_offsite_backup",
			Description: "Download, decrypt, quick_check verify, and optionally restore an encrypted offsite backup archive (admin only).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"key"},
				"properties": map[string]any{
					"key":         map[string]any{"type": "string", "description": "Offsite backup object key"},
					"verify_only": map[string]any{"type": "boolean", "description": "When true (default), decrypt and run PRAGMA quick_check without staging a restored database file"},
					"target_path": map[string]any{"type": "string", "description": "Optional bare filename (no path separators or traversal) staged under the managed restored/ directory"},
				},
			},
		},
		{
			Name:        "mq_rotate_offsite_backup_keys",
			Description: "Re-encrypt existing offsite MRBK backup archives from configured fallback keys onto the active primary encryption key (admin only).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dry_run": map[string]any{"type": "boolean", "description": "When true, verify and report which archives need rotation without uploading replacements"},
				},
			},
		},
		{
			Name:        "mq_get_chatops_status",
			Description: "Get signed two-way Slack & Feishu ChatOps interactive callback readiness and URLs (admin only).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
}

func (s *Server) callP2Tool(ctx context.Context, name string, rawArgs json.RawMessage) (any, bool, error) {
	switch name {
	case "mq_evaluate_policy_rules":
		res, err := s.callEvaluatePolicyRules(ctx, rawArgs)
		return res, true, err
	case "mq_export_audit_logs":
		res, err := s.callExportAuditLogs(ctx, rawArgs)
		return res, true, err
	case "mq_list_offsite_backups":
		res, err := s.client.ListOffsiteBackups(ctx)
		return res, true, err
	case "mq_push_offsite_backup":
		res, err := s.client.PushOffsiteBackup(ctx)
		return res, true, err
	case "mq_restore_offsite_backup":
		res, err := s.callRestoreOffsiteBackup(ctx, rawArgs)
		return res, true, err
	case "mq_rotate_offsite_backup_keys":
		res, err := s.callRotateOffsiteBackupKeys(ctx, rawArgs)
		return res, true, err
	case "mq_get_chatops_status":
		res, err := s.client.GetChatOpsStatus(ctx)
		return res, true, err
	default:
		return nil, false, nil
	}
}

func (s *Server) callEvaluatePolicyRules(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var req generated.PolicyRulesEvalRequest
	if err := json.Unmarshal(rawArgs, &req); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.BaseBranch) == "" {
		return nil, fmt.Errorf("base_branch is required for mq_evaluate_policy_rules")
	}
	return s.client.EvaluatePolicyRules(ctx, req)
}

func (s *Server) callExportAuditLogs(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var a struct {
		Format   string `json:"format"`
		Category string `json:"category"`
		Action   string `json:"action"`
		Result   string `json:"result"`
		Actor    string `json:"actor"`
		Q        string `json:"q"`
		Since    string `json:"since"`
		Until    string `json:"until"`
	}
	if err := json.Unmarshal(rawArgs, &a); err != nil {
		return nil, err
	}
	q := railclient.AuditExportQuery{
		Format:   a.Format,
		Category: a.Category,
		Action:   a.Action,
		Result:   a.Result,
		Actor:    a.Actor,
		Query:    a.Q,
	}
	if strings.TrimSpace(a.Since) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(a.Since))
		if err != nil {
			return nil, fmt.Errorf("invalid since timestamp: %w", err)
		}
		q.Since = &t
	}
	if strings.TrimSpace(a.Until) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(a.Until))
		if err != nil {
			return nil, fmt.Errorf("invalid until timestamp: %w", err)
		}
		q.Until = &t
	}
	payload, err := s.client.ExportSecurityAuditLogs(ctx, q)
	if err != nil {
		return nil, err
	}
	format := strings.ToLower(strings.TrimSpace(a.Format))
	if format == "" {
		format = "jsonl"
	}
	return map[string]any{
		"format":  format,
		"content": payload,
	}, nil
}

func (s *Server) callRestoreOffsiteBackup(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var req generated.OffsiteBackupRestoreRequest
	if err := json.Unmarshal(rawArgs, &req); err != nil {
		return nil, err
	}
	if strings.TrimSpace(req.Key) == "" {
		return nil, fmt.Errorf("key is required for mq_restore_offsite_backup")
	}
	return s.client.RestoreOffsiteBackup(ctx, req)
}

func (s *Server) callRotateOffsiteBackupKeys(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var req generated.OffsiteBackupRotateKeysRequest
	if err := json.Unmarshal(rawArgs, &req); err != nil {
		return nil, err
	}
	return s.client.RotateOffsiteBackupKeys(ctx, req)
}
