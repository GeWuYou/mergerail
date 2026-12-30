package mcpserver

import (
	"context"
	"fmt"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
)

type interactivePolicy uint8

const (
	interactiveNotRequired interactivePolicy = iota
	interactiveRequired
	interactiveOrUsersManage
)

type toolMeta struct {
	requiredCaps []auth.Capability
	annotations  toolAnnotations
	interactive  interactivePolicy
}

func boolHint(v bool) *bool {
	return &v
}

func ann(readOnly, destructive, idempotent, openWorld bool) toolAnnotations {
	return toolAnnotations{
		ReadOnlyHint:    boolHint(readOnly),
		DestructiveHint: boolHint(destructive),
		IdempotentHint:  boolHint(idempotent),
		OpenWorldHint:   boolHint(openWorld),
	}
}

func meta(caps []auth.Capability, annotations toolAnnotations) toolMeta {
	return toolMeta{requiredCaps: caps, annotations: annotations}
}

var toolMetadataRegistry = map[string]toolMeta{
	// Diagnostics, overview, analytics & queues
	"mq_diagnose":                   meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, true)),
	"mq_get_overview":               meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_list_runners":               meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, true)),
	"mq_get_analytics":              meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_get_flaky_jobs":             meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_create_diagnostics_bundle":  meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, true)),
	"mq_list_queues":                meta([]auth.Capability{auth.CapQueuesRead}, ann(true, false, true, false)),
	"mq_get_queue_item_diagnostics": meta([]auth.Capability{auth.CapQueuesRead}, ann(true, false, true, false)),
	"mq_wait_pr":                    meta([]auth.Capability{auth.CapQueuesRead}, ann(true, false, true, false)),
	"mq_wait_batch":                 meta([]auth.Capability{auth.CapQueuesRead}, ann(true, false, true, false)),
	"mq_list_stacks":                meta([]auth.Capability{auth.CapQueuesRead}, ann(true, false, true, false)),
	"mq_list_queue_history":         meta([]auth.Capability{auth.CapQueuesRead}, ann(true, false, true, false)),
	"mq_list_events":                meta([]auth.Capability{auth.CapEventsRead}, ann(true, false, true, false)),

	// Webhook deliveries & DLQ replay
	"mq_list_webhook_deliveries": meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_get_webhook_delivery":    meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_replay_webhook_delivery": meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, false, true)),

	// Repositories & queue operations
	"mq_list_repos":           meta([]auth.Capability{auth.CapReposRead}, ann(true, false, true, true)),
	"mq_list_available_repos": meta([]auth.Capability{auth.CapReposRead}, ann(true, false, true, true)),
	"mq_link_repo":            meta([]auth.Capability{auth.CapReposWrite, auth.CapPoliciesWrite}, ann(false, false, true, true)),
	"mq_unlink_repo":          meta([]auth.Capability{auth.CapReposWrite, auth.CapPoliciesWrite}, ann(false, true, true, false)),
	"mq_sync_repo_labels":     meta([]auth.Capability{auth.CapReposWrite}, ann(false, false, true, true)),
	"mq_enable_batch_prereqs": meta([]auth.Capability{auth.CapReposWrite}, ann(false, false, true, true)),
	"mq_revert_merge":         meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, false, true)),
	"mq_reconcile_all":        meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, true)),
	"mq_reconcile_repo":       meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, true)),
	"mq_pause_repo":           meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, false)),
	"mq_resume_repo":          meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, true)),
	"mq_retry_pr":             meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, true)),
	"mq_rerun_failed_pr":      meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, false, true)),
	"mq_promote_pr":           meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, false)),
	"mq_abort_batch":          meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, true, false, true)),
	"mq_eject_pr":             meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, true, false, true)),
	"mq_hold_pr":              meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, true)),
	"mq_unhold_pr":            meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, true)),
	"mq_dequeue_pr":           meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, true)),
	"mq_list_open_pulls":      meta([]auth.Capability{auth.CapQueuesRead}, ann(true, false, true, true)),
	"mq_enqueue_pr":           meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, true)),
	"mq_set_pr_priority":      meta([]auth.Capability{auth.CapQueuesOperate}, ann(false, false, true, false)),

	// Policies, simulator & runner pools
	"mq_get_policy":                 meta([]auth.Capability{auth.CapPoliciesRead}, ann(true, false, true, false)),
	"mq_patch_policy":               meta([]auth.Capability{auth.CapPoliciesWrite}, ann(false, false, true, false)),
	"mq_list_repo_overrides":        meta([]auth.Capability{auth.CapPoliciesRead}, ann(true, false, true, false)),
	"mq_get_effective_policy":       meta([]auth.Capability{auth.CapPoliciesRead}, ann(true, false, true, true)),
	"mq_set_repo_override":          meta([]auth.Capability{auth.CapPoliciesWrite}, ann(false, false, true, false)),
	"mq_delete_repo_override":       meta([]auth.Capability{auth.CapPoliciesWrite}, ann(false, true, true, false)),
	"mq_simulate_policy":            meta([]auth.Capability{auth.CapPoliciesRead}, ann(true, false, true, true)),
	"mq_evaluate_policy_rules":      meta([]auth.Capability{auth.CapPoliciesRead}, ann(true, false, true, false)),
	"mq_export_audit_logs":          meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, false)),
	"mq_list_offsite_backups":       meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, true)),
	"mq_push_offsite_backup":        meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, false, true)),
	"mq_restore_offsite_backup":     meta([]auth.Capability{auth.CapUsersManage}, ann(false, true, false, true)),
	"mq_rotate_offsite_backup_keys": meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, true, true)),
	"mq_get_chatops_status":         meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, false)),
	"mq_list_pools":                 meta([]auth.Capability{auth.CapPoliciesRead}, ann(true, false, true, false)),
	"mq_upsert_pool":                meta([]auth.Capability{auth.CapPoliciesWrite}, ann(false, false, true, false)),
	"mq_delete_pool":                meta([]auth.Capability{auth.CapPoliciesWrite}, ann(false, true, true, false)),

	// Naming catalog & templates
	"mq_get_naming":     meta([]auth.Capability{auth.CapPoliciesRead}, ann(true, false, true, false)),
	"mq_preview_naming": meta([]auth.Capability{auth.CapPoliciesRead}, ann(true, false, true, false)),
	"mq_set_naming":     meta([]auth.Capability{auth.CapPoliciesWrite}, ann(false, false, true, false)),

	// Access, tokens, sessions, passkeys & audit logs
	"mq_list_audit_logs":      meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, false)),
	"mq_list_users":           meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, false)),
	"mq_get_user":             meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, false)),
	"mq_create_user":          meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, false, false)),
	"mq_update_user":          meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, true, false)),
	"mq_delete_user":          meta([]auth.Capability{auth.CapUsersManage}, ann(false, true, true, false)),
	"mq_list_permissions":     meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_list_roles":           meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_get_role":             meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_create_role":          meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, false, false)),
	"mq_update_role":          meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, true, false)),
	"mq_delete_role":          meta([]auth.Capability{auth.CapUsersManage}, ann(false, true, true, false)),
	"mq_set_role_permissions": meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, true, false)),
	"mq_list_sessions":        meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_revoke_session":       {requiredCaps: []auth.Capability{auth.CapDashboardRead}, annotations: ann(false, true, true, false), interactive: interactiveOrUsersManage},
	"mq_list_tokens":          meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_create_token":         {requiredCaps: []auth.Capability{auth.CapDashboardRead}, annotations: ann(false, false, false, false), interactive: interactiveRequired},
	"mq_revoke_token":         {requiredCaps: []auth.Capability{auth.CapDashboardRead}, annotations: ann(false, true, true, false), interactive: interactiveOrUsersManage},
	"mq_rotate_api_token":     {requiredCaps: []auth.Capability{auth.CapDashboardRead}, annotations: ann(false, true, false, false), interactive: interactiveRequired},
	"mq_list_passkeys":        meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_rename_passkey":       {requiredCaps: []auth.Capability{auth.CapDashboardRead}, annotations: ann(false, false, true, false), interactive: interactiveOrUsersManage},
	"mq_delete_passkey":       {requiredCaps: []auth.Capability{auth.CapDashboardRead}, annotations: ann(false, true, true, false), interactive: interactiveOrUsersManage},

	// Notifications
	"mq_list_notify_channels":          meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, false)),
	"mq_create_notify_channel":         meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, false, false)),
	"mq_migrate_legacy_notify_channel": meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, false, false)),
	"mq_update_notify_channel":         meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, true, false)),
	"mq_delete_notify_channel":         meta([]auth.Capability{auth.CapUsersManage}, ann(false, true, true, false)),
	"mq_test_notify_channel":           meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, false, true)),
	"mq_list_notify_deliveries":        meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, false)),

	// System settings, backups & self-update
	"mq_get_settings":             meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, false)),
	"mq_update_settings":          meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, true, false)),
	"mq_probe_forge":              meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, true)),
	"mq_backup_database":          meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, false, false)),
	"mq_list_system_backups":      meta([]auth.Capability{auth.CapUsersManage}, ann(true, false, true, false)),
	"mq_test_notify":              meta([]auth.Capability{auth.CapUsersManage}, ann(false, false, false, true)),
	"mq_get_server_update":        meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
	"mq_check_server_update":      meta([]auth.Capability{auth.CapSystemUpdate}, ann(false, false, true, true)),
	"mq_apply_server_update":      meta([]auth.Capability{auth.CapSystemUpdate}, ann(false, true, false, true)),
	"mq_apply_updater_update":     meta([]auth.Capability{auth.CapSystemUpdate}, ann(false, true, false, true)),
	"mq_get_server_update_status": meta([]auth.Capability{auth.CapDashboardRead}, ann(true, false, true, false)),
}

func applyToolMetadata(defs []toolDefinition) []toolDefinition {
	for i := range defs {
		if m, ok := toolMetadataRegistry[defs[i].Name]; ok {
			a := m.annotations
			defs[i].Annotations = &a
		}
	}
	return defs
}

func (m toolMeta) checkActor(actor *auth.Actor, toolName string) error {
	for _, capReq := range m.requiredCaps {
		if capReq != "" && auth.Authorize(actor, capReq) != nil {
			return fmt.Errorf("403 forbidden: %w: missing capability %s", domain.ErrForbidden, capReq)
		}
	}
	if auth.IsNonInteractiveActor(actor) {
		switch m.interactive {
		case interactiveRequired:
			return fmt.Errorf("403 forbidden: %w: %s requires an interactive web session (non-interactive MCP/CLI/API-token credentials cannot mint or rotate API tokens)", domain.ErrForbidden, toolName)
		case interactiveOrUsersManage:
			if auth.Authorize(actor, auth.CapUsersManage) != nil {
				return fmt.Errorf("403 forbidden: %w: %s requires an interactive web session or missing capability %s", domain.ErrForbidden, toolName, auth.CapUsersManage)
			}
		}
	}
	return nil
}

func (s *Server) visibleToolDefinitions(ctx context.Context) []toolDefinition {
	all := toolDefinitions()
	actor := auth.ActorFromContext(ctx)
	if actor == nil {
		return all
	}
	out := make([]toolDefinition, 0, len(all))
	for _, def := range all {
		m, ok := toolMetadataRegistry[def.Name]
		if !ok || m.checkActor(actor, def.Name) == nil {
			out = append(out, def)
		}
	}
	return out
}

func authorizeTool(ctx context.Context, name string) error {
	actor := auth.ActorFromContext(ctx)
	if actor == nil {
		return nil
	}
	m, ok := toolMetadataRegistry[name]
	if !ok {
		return nil
	}
	return m.checkActor(actor, name)
}
