package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func TestMCP2025CapabilitiesAnnotationsAndCapabilityFiltering(t *testing.T) {
	srv := New(nil, "v1.9.0-test")

	initRaw, _, _, negotiated, parseErr := srv.HandleMessage(
		context.Background(),
		[]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`),
	)
	if parseErr || negotiated != "2025-06-18" {
		t.Fatalf("initialize failed: parseErr=%v ver=%q", parseErr, negotiated)
	}
	var initResp struct {
		Result struct {
			Capabilities map[string]any `json:"capabilities"`
		} `json:"result"`
	}
	if err := json.Unmarshal(initRaw, &initResp); err != nil {
		t.Fatal(err)
	}
	for _, capKey := range []string{"tools", "resources", "prompts"} {
		if _, ok := initResp.Result.Capabilities[capKey]; !ok {
			t.Fatalf("initialize missing capability %q: %+v", capKey, initResp.Result.Capabilities)
		}
	}

	listRaw, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`))
	var listResp struct {
		Result struct {
			Tools []toolDefinition `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listRaw, &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Result.Tools) != 79 {
		t.Fatalf("expected 79 tools for nil actor, got %d", len(listResp.Result.Tools))
	}
	for _, td := range listResp.Result.Tools {
		if td.Annotations == nil || td.Annotations.ReadOnlyHint == nil || td.Annotations.DestructiveHint == nil || td.Annotations.IdempotentHint == nil || td.Annotations.OpenWorldHint == nil {
			t.Fatalf("tool %q missing complete annotations: %+v", td.Name, td.Annotations)
		}
	}

	viewerCtx := auth.WithActor(context.Background(), &auth.Actor{
		Username:     "viewer-1",
		Role:         auth.RoleViewer,
		Capabilities: auth.CapabilitiesForRole(auth.RoleViewer),
	})
	viewerRaw, _, _, _, _ := srv.HandleMessage(viewerCtx, []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`))
	var viewerResp struct {
		Result struct {
			Tools []toolDefinition `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(viewerRaw, &viewerResp); err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]bool, len(viewerResp.Result.Tools))
	for _, td := range viewerResp.Result.Tools {
		seen[td.Name] = true
	}
	if !seen["mq_get_overview"] || !seen["mq_get_flaky_jobs"] || !seen["mq_simulate_policy"] {
		t.Fatalf("viewer should see read-only tools")
	}
	for _, forbidden := range []string{"mq_patch_policy", "mq_update_settings", "mq_reconcile_repo", "mq_eject_pr", "mq_abort_batch", "mq_sync_repo_labels", "mq_replay_webhook_delivery", "mq_list_system_backups"} {
		if seen[forbidden] {
			t.Fatalf("viewer should NOT see privileged tool %q", forbidden)
		}
	}
}

func TestMCP2025ViewerDryRunForbidden(t *testing.T) {
	srv := New(nil, "v1.9.0-test")
	viewerCtx := auth.WithActor(context.Background(), &auth.Actor{
		Username:     "viewer-1",
		Role:         auth.RoleViewer,
		Capabilities: auth.CapabilitiesForRole(auth.RoleViewer),
	})
	deniedRaw, _, _, _, _ := srv.HandleMessage(viewerCtx, []byte(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"mq_patch_policy","arguments":{"preview_only":true}}}`))
	var deniedResp struct {
		Error *struct {
			Code    int                 `json:"code"`
			Message string              `json:"message"`
			Data    structuredToolError `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(deniedRaw, &deniedResp); err != nil {
		t.Fatal(err)
	}
	if deniedResp.Error == nil || deniedResp.Error.Code != rpcErrCodeForbidden {
		t.Fatalf("expected JSON-RPC -32003 forbidden error for viewer mq_patch_policy preview_only, got %s", string(deniedRaw))
	}
	if deniedResp.Error.Data.Code != "forbidden" || deniedResp.Error.Data.MissingCapability != "policies.write" {
		t.Fatalf("unexpected viewer denial payload: %+v", deniedResp.Error.Data)
	}
}

func newMCP2025TestServer(now time.Time, mutations *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/overview":
			_ = json.NewEncoder(w).Encode(generated.OverviewResponse{Version: "v1.9.0", GlobalEnabled: true})
		case "GET /api/v1/policies/global":
			batch := false
			_ = json.NewEncoder(w).Encode(generated.GlobalPolicy{Version: 3, Enabled: true, BatchEnabled: &batch, RepoAllowlist: []string{"acme/core"}})
		case "PUT /api/v1/policies/global":
			mutations.Add(1)
			_ = json.NewEncoder(w).Encode(generated.GlobalPolicy{Version: 4, Enabled: true})
		case "GET /api/v1/policies/repos":
			_ = json.NewEncoder(w).Encode(generated.RepoOverrideListResponse{Overrides: []generated.RepoOverride{{RepoFullName: "acme/app", Paused: false}}})
		case "PUT /api/v1/policies/repos/acme/app":
			mutations.Add(1)
			_ = json.NewEncoder(w).Encode(generated.RepoOverride{RepoFullName: "acme/app", Paused: true})
		case "POST /api/v1/repos/acme/app/link":
			mutations.Add(1)
			_ = json.NewEncoder(w).Encode(generated.LinkRepoResponse{Ok: true, RepoFullName: "acme/app"})
		case "GET /api/v1/system/settings":
			_ = json.NewEncoder(w).Encode(generated.SystemSettingsResponse{Version: 2, Settings: generated.SystemSettings{LogLevel: generated.SystemLogLevelInfo}})
		case "PUT /api/v1/system/settings":
			mutations.Add(1)
			_ = json.NewEncoder(w).Encode(generated.SystemSettingsResponse{Version: 3, Settings: generated.SystemSettings{LogLevel: generated.SystemLogLevelDebug}})
		case "GET /api/v1/queues":
			_ = json.NewEncoder(w).Encode(generated.QueueListResponse{Queues: []generated.RepoQueueView{{RepoFullName: "acme/app"}}})
		case "GET /api/v1/runners":
			_ = json.NewEncoder(w).Encode(generated.RunnerTopologyResponse{ProbeScope: generated.RunnerProbeScopeAdmin, OnlineCount: 3})
		case "GET /api/v1/analytics/flaky-jobs":
			_ = json.NewEncoder(w).Encode(generated.FlakyJobsResponse{Window: "7d", GeneratedAt: now, Jobs: []generated.FlakyJobStat{{JobName: "e2e", RepoFullName: "acme/app", RetryCount: 4, FailedCount: 2, SuggestedGlob: "e2e", LastSeenAt: now}}})
		case "POST /api/v1/policies/simulate":
			_ = json.NewEncoder(w).Encode(generated.PolicySimulationResponse{RepoFullName: "acme/app", BaseBranch: "main", OpenPrsEvaluated: 3})
		case "GET /api/v1/webhooks/deliveries":
			_ = json.NewEncoder(w).Encode(generated.WebhookDeliveryListResponse{Deliveries: []generated.WebhookDeliverySummary{{ID: 7, Event: "pull_request", Outcome: "failed", CreatedAt: now}}, Total: 1})
		case "GET /api/v1/webhooks/deliveries/7":
			payload := `{"ok":true}`
			_ = json.NewEncoder(w).Encode(generated.WebhookDeliveryDetail{ID: 7, Event: "pull_request", Outcome: "failed", PayloadJSON: &payload, CreatedAt: now})
		case "POST /api/v1/webhooks/deliveries/7/replay":
			_ = json.NewEncoder(w).Encode(generated.ActionResult{Ok: true, Message: "replayed #7"})
		case "POST /api/v1/auth/tokens/0195b4e2-3d9a-7000-8000-000000000901/rotate":
			_ = json.NewEncoder(w).Encode(generated.CreateAPITokenResponse{Token: generated.APITokenView{ID: "0195b4e2-3d9a-7000-8000-000000000902", Name: "ci"}, PlainToken: "mrk_rotated"})
		case "GET /api/v1/system/backups":
			_ = json.NewEncoder(w).Encode(generated.SystemBackupListResponse{BackupDir: "/data/backups", Backups: []generated.SystemBackupItem{{Name: "mergerail-backup-1.db", Kind: generated.SystemBackupItemKindManual, QuickCheck: generated.SystemBackupItemQuickCheckOk, ModifiedAt: now}}})
		case "POST /api/v1/diagnostics/bundle":
			_ = json.NewEncoder(w).Encode(generated.DiagnosticsBundleResponse{Version: "v1.9.0", Window: "7d", Redacted: true, GeneratedAt: now})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestMCP2025ResourcesPromptsDryRunStructuredContentAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	var mutations atomic.Int32
	apiSrv := newMCP2025TestServer(now, &mutations)
	defer apiSrv.Close()

	srv := New(railclient.New(apiSrv.URL, "mrk_test", apiSrv.Client()), "v1.9.0-test")
	assertMCPResourcesAndPrompts(t, srv)
	assertMCPDryRunTools(t, srv, &mutations)
	assertMCPWave3CNewTools(t, srv)
	assertMCPStructuredErrors(t)
}

func assertMCPResourcesAndPrompts(t *testing.T, srv *Server) {
	t.Helper()
	resListRaw, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":10,"method":"resources/list"}`))
	if !strings.Contains(string(resListRaw), "mergerail://overview") || !strings.Contains(string(resListRaw), "mergerail://runners") {
		t.Fatalf("unexpected resources/list: %s", string(resListRaw))
	}
	for _, uri := range []string{"mergerail://overview", "mergerail://policy/global", "mergerail://queues", "mergerail://runners"} {
		req := fmt.Sprintf(`{"jsonrpc":"2.0","id":11,"method":"resources/read","params":{"uri":%q}}`, uri)
		raw, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(req))
		if !strings.Contains(string(raw), `"mimeType":"application/json"`) {
			t.Fatalf("resources/read(%s) failed: %s", uri, string(raw))
		}
	}
	badResRaw, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":12,"method":"resources/read","params":{"uri":"mergerail://missing"}}`))
	if !strings.Contains(string(badResRaw), "-32602") {
		t.Fatalf("expected -32602 for unknown resource, got %s", string(badResRaw))
	}

	prListRaw, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":13,"method":"prompts/list"}`))
	for _, p := range []string{"triage-ejected-pr", "tune-merge-queue", "onboard-repo"} {
		if !strings.Contains(string(prListRaw), p) {
			t.Fatalf("prompts/list missing %q: %s", p, string(prListRaw))
		}
	}
	prGetRaw, _, _, _, _ := srv.HandleMessage(context.Background(), []byte(`{"jsonrpc":"2.0","id":14,"method":"prompts/get","params":{"name":"triage-ejected-pr","arguments":{"repo":"acme/app","pr":"42"}}}`))
	if !strings.Contains(string(prGetRaw), "acme/app") || !strings.Contains(string(prGetRaw), "#42") {
		t.Fatalf("prompts/get failed: %s", string(prGetRaw))
	}
}

func assertMCPDryRunTools(t *testing.T, srv *Server, mutations *atomic.Int32) {
	t.Helper()
	previewCalls := []struct {
		name string
		args string
	}{
		{"mq_patch_policy", `{"preview_only":true,"batch_enabled":true,"dry_run":true}`},
		{"mq_set_repo_override", `{"repo":"acme/app","preview_only":true,"paused":true,"dry_run":true}`},
		{"mq_link_repo", `{"repo":"acme/app","preview_only":true,"sync_labels":true,"dry_run":true}`},
		{"mq_update_settings", `{"preview_only":true,"log_level":"debug"}`},
	}
	for _, tc := range previewCalls {
		res := invokeMCPTool(t, srv, tc.name, tc.args)
		if res.IsError || res.StructuredContent == nil {
			t.Fatalf("preview_only %s failed: %+v", tc.name, res)
		}
		sc, ok := res.StructuredContent.(map[string]any)
		if !ok || sc["preview_only"] != true || sc["action"] != tc.name || sc["before"] == nil || sc["after"] == nil || sc["changes"] == nil {
			t.Fatalf("unexpected preview_only structuredContent for %s: %+v", tc.name, res.StructuredContent)
		}
	}
	if mutations.Load() != 0 {
		t.Fatalf("expected 0 mutations during preview_only calls, got %d", mutations.Load())
	}
}

func assertMCPWave3CNewTools(t *testing.T, srv *Server) {
	t.Helper()
	newToolCalls := []struct {
		name string
		args string
		want string
	}{
		{"mq_get_flaky_jobs", `{"window":"7d","repo":"acme/app","limit":10}`, `"suggested_glob": "e2e"`},
		{"mq_simulate_policy", `{"repo":"acme/app","base_branch":"main"}`, `"open_prs_evaluated": 3`},
		{"mq_list_webhook_deliveries", `{"repo":"acme/app","outcome":"failed"}`, `"pull_request"`},
		{"mq_get_webhook_delivery", `{"id":7}`, `"payload_json"`},
		{"mq_replay_webhook_delivery", `{"id":7}`, `"replayed #7"`},
		{"mq_rotate_api_token", `{"id":"0195b4e2-3d9a-7000-8000-000000000901"}`, `"mrk_rotated"`},
		{"mq_list_system_backups", `{"verify":true}`, `"mergerail-backup-1.db"`},
		{"mq_create_diagnostics_bundle", `{"window":"7d"}`, `"redacted": true`},
	}
	for _, tc := range newToolCalls {
		res := invokeMCPTool(t, srv, tc.name, tc.args)
		if res.IsError || len(res.Content) == 0 || !strings.Contains(res.Content[0].Text, tc.want) {
			t.Fatalf("tool %s failed: %+v", tc.name, res)
		}
		if res.StructuredContent == nil {
			t.Fatalf("tool %s missing structuredContent", tc.name)
		}
	}
}

func assertMCPStructuredErrors(t *testing.T) {
	t.Helper()
	forbErr := formatToolError("mq_patch_policy", fmt.Errorf("403 forbidden: %w: missing capability policies.write", domain.ErrForbidden))
	var parsedErr structuredToolError
	if err := json.Unmarshal([]byte(forbErr), &parsedErr); err != nil {
		t.Fatalf("unmarshal structured error: %v", err)
	}
	if parsedErr.Code != "forbidden" || parsedErr.MissingCapability != "policies.write" || parsedErr.Retryable || parsedErr.Remediation == "" {
		t.Fatalf("unexpected structured error: %+v", parsedErr)
	}
	confErr := formatToolError("mq_patch_policy", fmt.Errorf("409 conflict: %w", domain.ErrVersionConflict))
	var parsedConf structuredToolError
	_ = json.Unmarshal([]byte(confErr), &parsedConf)
	if parsedConf.Code != "conflict" || !parsedConf.Retryable {
		t.Fatalf("expected retryable conflict error, got %+v", parsedConf)
	}
}
