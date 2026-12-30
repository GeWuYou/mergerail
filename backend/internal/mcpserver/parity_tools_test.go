package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

const (
	parityTestUserID    = "0195b4e2-3d9a-7000-8000-000000000201"
	parityTestSessionID = "0195b4e2-3d9a-7000-8000-000000000202"
	parityTestTokenID   = "0195b4e2-3d9a-7000-8000-000000000203"
	parityTestPasskeyID = "0195b4e2-3d9a-7000-8000-000000000204"
	parityTestAuditID   = "0195b4e2-3d9a-7000-8000-000000000205"
)

func newParityToolsAPIServer() *httptest.Server {
	routes := map[string]http.HandlerFunc{
		"GET /api/v1/events": parityEventsRouteHandler,
		"GET /api/v1/audit-logs": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("cursor") != "au_cur" && r.URL.Query().Get("sort_by") != "target" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(generated.SecurityAuditListResponse{Items: []generated.SecurityAuditLog{{ID: parityTestAuditID, Action: "login"}}, Total: 1, Limit: 10})
		},
		"GET /api/v1/policies/pools": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.RunnerPoolListResponse{Pools: []generated.RunnerPool{{Name: "gpu", MaxActive: 2, Enabled: true}}})
		},
		"GET /api/v1/runners": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.RunnerTopologyResponse{
				ProbeScope:       generated.RunnerProbeScopeAdmin,
				OnlineCount:      2,
				WaitingJobsTotal: 1,
				Runners:          []generated.ForgeRunnerView{{ID: 1, Name: "linux-1", Scope: "admin", Labels: []string{"ci-general"}, Status: "online", Online: true}},
				LabelBacklogs:    []generated.RunnerLabelBacklog{{Label: "ci-general", OnlineRunners: 2, WaitingJobs: 1}},
				RepoBacklogs:     []generated.RunnerRepoBacklog{{RepoFullName: "acme/app", WaitingJobs: 1}},
			})
		},
		"PUT /api/v1/policies/pools/gpu": func(w http.ResponseWriter, r *http.Request) {
			var p generated.RunnerPool
			_ = json.NewDecoder(r.Body).Decode(&p)
			_ = json.NewEncoder(w).Encode(p)
		},
		"DELETE /api/v1/policies/pools/gpu": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.ActionResult{Ok: true, Message: "pool deleted"})
		},
		"POST /api/v1/queues/reconcile-all": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(generated.ActionResult{Ok: true, Message: "reconciling all"})
		},
		"POST /api/v1/queues/acme/app/items/7/rerun-failed": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.ActionResult{Ok: true, Message: "failed CI jobs rerun triggered"})
		},
		"GET /api/v1/queues/acme/app": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.RepoQueueView{RepoFullName: "acme/app"})
		},
		"GET /api/v1/queues/history": func(w http.ResponseWriter, r *http.Request) {
			if sb := r.URL.Query().Get("sort_by"); sb != "" && sb != "duration" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(generated.QueueHistoryResponse{
				Items: []generated.QueueHistoryItem{{ID: parityTestAuditID, RepoFullName: "acme/app", PrNumber: 7, State: generated.QueueStateMERGED, MergedByQueue: true}},
				Total: 1,
			})
		},
		"GET /api/v1/queues/acme/app/items/7/diagnostics": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.QueueItemDiagnostics{
				AttemptID: parityTestAuditID, RepoFullName: "acme/app", PrNumber: 7, State: generated.QueueStateMERGED, Reason: generated.QueueDiagnosticReasonMerged, NextAction: generated.None,
			})
		},
		"GET /api/v1/users": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.UserListResponse{Users: []generated.UserProfile{{ID: parityTestUserID, Username: "bob", Role: generated.UserRoleViewer}}})
		},
		"PATCH /api/v1/users/" + parityTestUserID: func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.UserProfile{ID: parityTestUserID, Username: "bob", Role: generated.UserRoleOperator})
		},
		"GET /api/v1/auth/sessions": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.AuthSessionListResponse{Sessions: []generated.AuthSessionView{{FamilyID: parityTestSessionID, Username: "bob"}}})
		},
		"DELETE /api/v1/auth/sessions/" + parityTestSessionID: func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.ActionResult{Ok: true, Message: "session revoked"})
		},
		"GET /api/v1/auth/tokens": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.APITokenListResponse{Tokens: []generated.APITokenView{{ID: parityTestTokenID, Name: "ci"}}})
		},
		"POST /api/v1/auth/tokens": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(generated.CreateAPITokenResponse{Token: generated.APITokenView{ID: parityTestTokenID, Name: "agent"}, PlainToken: "mrk_secret_once"})
		},
		"DELETE /api/v1/auth/tokens/" + parityTestTokenID: func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.ActionResult{Ok: true, Message: "token revoked"})
		},
		"GET /api/v1/auth/passkeys": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.PasskeyListResponse{Passkeys: []generated.PasskeyView{{ID: parityTestPasskeyID, Name: "Mac"}}})
		},
		"PATCH /api/v1/auth/passkeys/" + parityTestPasskeyID: func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.PasskeyView{ID: parityTestPasskeyID, Name: "YubiKey"})
		},
		"DELETE /api/v1/auth/passkeys/" + parityTestPasskeyID: func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.ActionResult{Ok: true, Message: "passkey deleted"})
		},
	}
	registerParityToolsSystemRoutes(routes)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h, ok := routes[r.Method+" "+r.URL.Path]; ok {
			h(w, r)
			return
		}
		http.NotFound(w, r)
	}))
}

func parityEventsRouteHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("cursor") != "ev_cur" && r.URL.Query().Get("sort_by") != "kind" {
		http.NotFound(w, r)
		return
	}
	details := `{"schema":1,"type":"merge_conflict","batch_ref":"B-1","base_branch":"main","conflict_files":["app.go"],"raw_reason":"CONFLICT"}`
	_ = json.NewEncoder(w).Encode(generated.AuditEventListResponse{
		Events: []generated.AuditEvent{{
			ID:           parityTestAuditID,
			RepoFullName: "acme/app",
			PrNumber:     7,
			Kind:         "ejected",
			Message:      "Merge conflict against `main` (1 file) during B-1",
			DetailsJSON:  &details,
		}},
		Total: 3,
	})
}

func registerParityToolsSystemRoutes(routes map[string]http.HandlerFunc) {
	routes["GET /api/v1/system/settings"] = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(generated.SystemSettingsResponse{Version: 4, ForgeType: "gitea", Settings: generated.SystemSettings{LogLevel: generated.SystemLogLevelInfo}})
	}
	routes["PUT /api/v1/system/settings"] = func(w http.ResponseWriter, r *http.Request) {
		var req generated.SystemSettingsUpdateRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		_ = json.NewEncoder(w).Encode(generated.SystemSettingsResponse{Version: 5, Settings: generated.SystemSettings{LogLevel: req.Settings.LogLevel}})
	}
	routes["POST /api/v1/system/settings/probe-forge"] = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(generated.ForgeProbeResponse{Ok: true, ForgeType: "gitea", LatencyMs: 5})
	}
	routes["POST /api/v1/system/settings/backup"] = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(generated.SystemBackupResponse{Filename: "bkp.db", SizeBytes: 1024})
	}
	routes["POST /api/v1/system/settings/notify/test"] = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(generated.NotifyTestResponse{Ok: true, StatusCode: 200})
	}
	routes["POST /api/v1/notifications/channels/migrate-legacy"] = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(generated.MigrateLegacyNotificationResponse{
			Channel: generated.NotificationChannel{
				ID:           "0195b4e2-3d9a-7000-8000-000000000777",
				Name:         "Migrated Legacy Webhook",
				Kind:         generated.NotificationChannelKindGenericWebhook,
				Enabled:      true,
				TargetURL:    "https://hooks.example.invalid/mr",
				HasSecret:    true,
				Config:       map[string]any{},
				Events:       []generated.NotificationEventType{generated.NotificationEventPREjected},
				RepoPatterns: []string{},
			},
			SettingsVersion: 6,
		})
	}
	routes["GET /api/v1/system/update"] = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(generated.UpdateInfoResponse{CurrentVersion: "v1.0.0"})
	}
	routes["POST /api/v1/system/update/check"] = func(w http.ResponseWriter, _ *http.Request) {
		tag := "v1.2.0"
		_ = json.NewEncoder(w).Encode(generated.UpdateInfoResponse{CurrentVersion: "v1.0.0", LatestTag: &tag})
	}
	routes["POST /api/v1/system/update/apply"] = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(generated.UpdateOperationStatus{OperationID: "op-9", State: generated.UpdateOperationStatePulling})
	}
	routes["POST /api/v1/system/update/updater"] = func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(generated.UpdateOperationStatus{OperationID: "op-upd-9", State: generated.UpdateOperationStatePulling})
	}
	routes["POST /api/v1/system/backups/offsite/rotate-keys"] = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(generated.OffsiteBackupRotateKeysResponse{DryRun: true, KeyID: "abcdef12", Scanned: 2, Rotated: 1, AlreadyCurrent: 1})
	}
	routes["GET /api/v1/repos/acme/app/effective-policy"] = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(generated.RepoEffectivePolicyResponse{
			RepoFullName: "acme/app", BaseBranch: "main", PoolName: "default", RepoFilePresent: true,
			Provenance: []generated.PolicyFieldProvenance{{Field: "enrollment_mode", Value: "auto_merge", Source: generated.PolicyFieldProvenanceSourceRepoFile}},
		})
	}
	routes["GET /api/v1/system/update/status"] = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(generated.UpdateOperationStatus{OperationID: "op-9", State: generated.UpdateOperationStateSucceeded})
	}
	routes["GET /api/v1/policies/global"] = func(w http.ResponseWriter, _ *http.Request) {
		prCmd := true
		_ = json.NewEncoder(w).Encode(generated.GlobalPolicy{Version: 1, Enabled: true, PrCommandsEnabled: &prCmd})
	}
	routes["PUT /api/v1/policies/global"] = func(w http.ResponseWriter, r *http.Request) {
		var p generated.GlobalPolicy
		_ = json.NewDecoder(r.Body).Decode(&p)
		p.Version++
		_ = json.NewEncoder(w).Encode(p)
	}
	routes["GET /api/v1/policies/repos"] = func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(generated.RepoOverrideListResponse{Overrides: []generated.RepoOverride{}})
	}
	routes["PUT /api/v1/policies/repos/acme/app"] = func(w http.ResponseWriter, r *http.Request) {
		var ov generated.RepoOverride
		_ = json.NewDecoder(r.Body).Decode(&ov)
		_ = json.NewEncoder(w).Encode(ov)
	}
}

func TestMCPServerParityToolsEndToEnd(t *testing.T) {
	apiSrv := newParityToolsAPIServer()
	defer apiSrv.Close()

	srv := New(railclient.New(apiSrv.URL, "mrk_test", apiSrv.Client()), "v1.0.0-test")

	calls := []struct {
		name string
		args string
		want string
	}{
		{"mq_list_events", `{"cursor":"ev_cur","limit":10}`, `"details_json"`},
		{"mq_list_events", `{"sort_by":"kind","sort_dir":"asc","limit":10}`, `"details_json"`},
		{"mq_list_audit_logs", `{"cursor":"au_cur","limit":10}`, parityTestAuditID},
		{"mq_list_audit_logs", `{"sort_by":"target","sort_dir":"desc","limit":10}`, parityTestAuditID},
		{"mq_list_queue_history", `{"sort_by":"duration","sort_dir":"asc","limit":10}`, parityTestAuditID},
		{"mq_list_pools", `{}`, `"gpu"`},
		{"mq_list_runners", `{}`, `"linux-1"`},
		{"mq_upsert_pool", `{"name":"gpu","max_active":3,"repo_patterns":["acme/*"]}`, `"max_active": 3`},
		{"mq_delete_pool", `{"name":"gpu"}`, `"pool deleted"`},
		{"mq_reconcile_all", `{}`, `"reconciling all"`},
		{"mq_rerun_failed_pr", `{"repo":"acme/app","pr":7}`, `"failed CI jobs rerun triggered"`},
		{"mq_wait_pr", `{"repo":"acme/app","pr":7,"timeout_sec":10}`, `"state": "MERGED"`},
		{"mq_list_users", `{}`, parityTestUserID},
		{"mq_update_user", `{"id":"` + parityTestUserID + `","role":"operator","disabled":false}`, `"operator"`},
		{"mq_list_sessions", `{}`, parityTestSessionID},
		{"mq_revoke_session", `{"family_id":"` + parityTestSessionID + `"}`, `"session revoked"`},
		{"mq_list_tokens", `{}`, parityTestTokenID},
		{"mq_create_token", `{"name":"agent","role":"operator","expires_in_days":30}`, `"mrk_secret_once"`},
		{"mq_revoke_token", `{"id":"` + parityTestTokenID + `"}`, `"token revoked"`},
		{"mq_list_passkeys", `{}`, parityTestPasskeyID},
		{"mq_rename_passkey", `{"id":"` + parityTestPasskeyID + `","name":"YubiKey"}`, `"YubiKey"`},
		{"mq_delete_passkey", `{"id":"` + parityTestPasskeyID + `"}`, `"passkey deleted"`},
		{"mq_get_settings", `{}`, `"version": 4`},
		{"mq_update_settings", `{"log_level":"warn"}`, `"warn"`},
		{"mq_probe_forge", `{}`, `"latency_ms": 5`},
		{"mq_backup_database", `{}`, `"bkp.db"`},
		{"mq_test_notify", `{}`, `"status_code": 200`},
		{"mq_migrate_legacy_notify_channel", `{"name":"Migrated Legacy Webhook"}`, `"settings_version": 6`},
		{"mq_get_server_update", `{}`, `"v1.0.0"`},
		{"mq_check_server_update", `{}`, `"v1.2.0"`},
		{"mq_apply_server_update", `{"target_version":"v1.2.0","strategy":"blue_green"}`, `"pulling"`},
		{"mq_apply_updater_update", `{"target_version":"v1.2.0"}`, `"op-upd-9"`},
		{"mq_rotate_offsite_backup_keys", `{"dry_run":true}`, `"abcdef12"`},
		{"mq_get_effective_policy", `{"repo":"acme/app","base_branch":"main","include_repo_file":true}`, `"repo_file_present": true`},
		{"mq_get_server_update_status", `{}`, `"succeeded"`},
		{"mq_patch_policy", `{"auto_ready_skip_failed_ci":true,"pr_commands_enabled":false,"bot_authors":["renovate[bot]"],"author_priority_weights":{"renovate[bot]":95}}`, `"auto_ready_skip_failed_ci": true`},
		{"mq_set_repo_override", `{"repo":"acme/app","auto_ready_skip_failed_ci":true,"pr_commands_enabled":true,"bot_authors":["dependabot[bot]"],"author_priority_weights":{"dependabot[bot]":90}}`, `"dependabot[bot]": 90`},
	}

	for _, tc := range calls {
		t.Run(tc.name, func(t *testing.T) {
			req := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tc.name + `","arguments":` + tc.args + `}}`
			respBytes, isNotif, _, _, parseErr := srv.HandleMessage(context.Background(), []byte(req))
			if isNotif || parseErr {
				t.Fatalf("HandleMessage unexpected flags: isNotif=%v parseErr=%v", isNotif, parseErr)
			}
			var decoded struct {
				Result toolCallResult `json:"result"`
			}
			if err := json.Unmarshal(respBytes, &decoded); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if decoded.Result.IsError || len(decoded.Result.Content) == 0 || !strings.Contains(decoded.Result.Content[0].Text, tc.want) {
				t.Fatalf("tool %s failed: got=%+v want substr %q", tc.name, decoded.Result, tc.want)
			}
		})
	}
}
