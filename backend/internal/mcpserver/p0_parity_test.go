package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func newDryRunCollisionTestServer(globalDryRun, overrideDryRun, linkDryRun *atomic.Bool, mutations *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/policies/global":
			_ = json.NewEncoder(w).Encode(generated.GlobalPolicy{Version: 1, Enabled: true, DryRun: globalDryRun.Load()})
		case "PUT /api/v1/policies/global":
			var body generated.GlobalPolicy
			_ = json.NewDecoder(r.Body).Decode(&body)
			globalDryRun.Store(body.DryRun)
			mutations.Add(1)
			body.Version = 2
			_ = json.NewEncoder(w).Encode(body)
		case "GET /api/v1/policies/repos":
			_ = json.NewEncoder(w).Encode(generated.RepoOverrideListResponse{Overrides: []generated.RepoOverride{{RepoFullName: "acme/app"}}})
		case "PUT /api/v1/policies/repos/acme/app":
			var body generated.RepoOverride
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.DryRun != nil {
				overrideDryRun.Store(*body.DryRun)
			}
			mutations.Add(1)
			_ = json.NewEncoder(w).Encode(body)
		case "POST /api/v1/repos/acme/app/link":
			var body generated.LinkRepoRequest
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.DryRun != nil {
				linkDryRun.Store(*body.DryRun)
			}
			mutations.Add(1)
			_ = json.NewEncoder(w).Encode(generated.LinkRepoResponse{Ok: true, RepoFullName: "acme/app", Managed: true})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestMCPPreviewOnlyVsDryRunNoCollision(t *testing.T) {
	var globalDryRun, overrideDryRun, linkDryRun atomic.Bool
	var mutations atomic.Int32

	apiSrv := newDryRunCollisionTestServer(&globalDryRun, &overrideDryRun, &linkDryRun, &mutations)
	defer apiSrv.Close()

	srv := New(railclient.New(apiSrv.URL, "mrk_test", apiSrv.Client()), "v1.10.0-test")

	for _, def := range toolDefinitions() {
		props, _ := def.InputSchema["properties"].(map[string]any)
		if _, has := props["policy_dry_run"]; has {
			t.Fatalf("tool %q must not define colliding policy_dry_run field", def.Name)
		}
	}

	prevRes := invokeMCPTool(t, srv, "mq_patch_policy", `{"preview_only":true,"dry_run":true}`)
	if prevRes.IsError || mutations.Load() != 0 || globalDryRun.Load() {
		t.Fatalf("preview_only mutated state: err=%v mutations=%d globalDryRun=%v", prevRes.IsError, mutations.Load(), globalDryRun.Load())
	}
	sc := prevRes.StructuredContent.(map[string]any)
	if sc["preview_only"] != true {
		t.Fatalf("expected preview_only=true in result, got %+v", sc)
	}

	if res := invokeMCPTool(t, srv, "mq_patch_policy", `{"dry_run":true}`); res.IsError || !globalDryRun.Load() {
		t.Fatalf("mq_patch_policy dry_run=true did not set global policy dry_run: %+v", res)
	}
	if res := invokeMCPTool(t, srv, "mq_set_repo_override", `{"repo":"acme/app","dry_run":true}`); res.IsError || !overrideDryRun.Load() {
		t.Fatalf("mq_set_repo_override dry_run=true did not set repo override dry_run: %+v", res)
	}
	if res := invokeMCPTool(t, srv, "mq_link_repo", `{"repo":"acme/app","dry_run":true}`); res.IsError || !linkDryRun.Load() {
		t.Fatalf("mq_link_repo dry_run=true did not set link dry_run: %+v", res)
	}
	if mutations.Load() != 3 {
		t.Fatalf("expected 3 live mutations, got %d", mutations.Load())
	}
}

func TestMCPCustomRBACRoleSlugsNoHardcodedEnum(t *testing.T) {
	defs := toolDefMap()
	for _, pair := range [][2]string{
		{"mq_create_token", "role"},
		{"mq_update_settings", "default_oauth_role"},
		{"mq_update_user", "role"},
		{"mq_create_user", "role"},
	} {
		props := defs[pair[0]].InputSchema["properties"].(map[string]any)
		field := props[pair[1]].(map[string]any)
		if _, hasEnum := field["enum"]; hasEnum {
			t.Fatalf("%s.%s must not hardcode role enum: %+v", pair[0], pair[1], field)
		}
	}

	var gotTokenRole, gotOAuthRole string
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/auth/tokens":
			var req generated.CreateAPITokenRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotTokenRole = string(req.Role)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(generated.CreateAPITokenResponse{
				Token:      generated.APITokenView{ID: "0195b4e2-3d9a-7000-8000-000000000999", Name: req.Name, Role: req.Role},
				PlainToken: "mrk_custom_role",
			})
		case "GET /api/v1/system/settings":
			_ = json.NewEncoder(w).Encode(generated.SystemSettingsResponse{Version: 1, Settings: generated.SystemSettings{DefaultOauthRole: "viewer"}})
		case "PUT /api/v1/system/settings":
			var req generated.SystemSettingsUpdateRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotOAuthRole = string(req.Settings.DefaultOauthRole)
			_ = json.NewEncoder(w).Encode(generated.SystemSettingsResponse{Version: 2, Settings: generated.SystemSettings{DefaultOauthRole: req.Settings.DefaultOauthRole}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer apiSrv.Close()

	srv := New(railclient.New(apiSrv.URL, "mrk_test", apiSrv.Client()), "v1.10.0-test")
	if res := invokeMCPTool(t, srv, "mq_create_token", `{"name":"rel-bot","role":"release-manager"}`); res.IsError || gotTokenRole != "release-manager" {
		t.Fatalf("custom role mq_create_token failed: role=%q res=%+v", gotTokenRole, res)
	}
	if res := invokeMCPTool(t, srv, "mq_update_settings", `{"default_oauth_role":"release-manager"}`); res.IsError || gotOAuthRole != "release-manager" {
		t.Fatalf("custom role mq_update_settings failed: role=%q res=%+v", gotOAuthRole, res)
	}
}

func toolDefMap() map[string]toolDefinition {
	defs := make(map[string]toolDefinition)
	for _, d := range toolDefinitions() {
		defs[d.Name] = d
	}
	return defs
}

func visibleToolSet(srv *Server, actor *auth.Actor) map[string]bool {
	ctx := auth.WithActor(context.Background(), actor)
	seen := make(map[string]bool)
	for _, d := range srv.visibleToolDefinitions(ctx) {
		seen[d.Name] = true
	}
	return seen
}

func assertSplitQueueOpsAnnotations(t *testing.T) {
	t.Helper()
	defs := toolDefMap()
	if _, exists := defs["mq_operate_queue"]; exists {
		t.Fatal("mq_operate_queue should be split into dedicated tools")
	}
	wantAnnotations := map[string][4]bool{
		"mq_reconcile_repo":       {false, false, true, true},
		"mq_pause_repo":           {false, false, true, false},
		"mq_resume_repo":          {false, false, true, true},
		"mq_retry_pr":             {false, false, true, true},
		"mq_rerun_failed_pr":      {false, false, false, true},
		"mq_promote_pr":           {false, false, true, false},
		"mq_abort_batch":          {false, true, false, true},
		"mq_eject_pr":             {false, true, false, true},
		"mq_sync_repo_labels":     {false, false, true, true},
		"mq_enable_batch_prereqs": {false, false, true, true},
	}
	for name, want := range wantAnnotations {
		def, ok := defs[name]
		if !ok || def.Annotations == nil {
			t.Fatalf("missing tool or annotations for %s", name)
		}
		got := [4]bool{*def.Annotations.ReadOnlyHint, *def.Annotations.DestructiveHint, *def.Annotations.IdempotentHint, *def.Annotations.OpenWorldHint}
		if got != want {
			t.Fatalf("%s annotations = %v, want %v", name, got, want)
		}
	}
}

func assertSplitQueueOpsEndToEnd(t *testing.T) {
	t.Helper()
	opsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/repos/acme/app/sync-labels" {
			_ = json.NewEncoder(w).Encode(generated.SyncLabelsResponse{Created: []string{"merge-queue"}})
			return
		}
		if r.URL.Path == "/api/v1/queues/acme/app/reconcile" {
			w.WriteHeader(http.StatusAccepted)
		}
		_ = json.NewEncoder(w).Encode(generated.ActionResult{Ok: true, Message: r.URL.Path})
	}))
	defer opsSrv.Close()

	opsMCP := New(railclient.New(opsSrv.URL, "mrk_test", opsSrv.Client()), "v1.10.0-test")
	for _, tc := range []struct {
		tool string
		args string
		want string
	}{
		{"mq_reconcile_repo", `{"repo":"acme/app"}`, `/reconcile`},
		{"mq_pause_repo", `{"repo":"acme/app"}`, `/pause`},
		{"mq_resume_repo", `{"repo":"acme/app"}`, `/resume`},
		{"mq_abort_batch", `{"repo":"acme/app"}`, `/batch/abort`},
		{"mq_retry_pr", `{"repo":"acme/app","pr":42}`, `/items/42/retry`},
		{"mq_rerun_failed_pr", `{"repo":"acme/app","pr":42}`, `/items/42/rerun-failed`},
		{"mq_promote_pr", `{"repo":"acme/app","pr":42}`, `/items/42/promote`},
		{"mq_eject_pr", `{"repo":"acme/app","pr":42,"reason":"manual"}`, `/items/42/eject`},
		{"mq_sync_repo_labels", `{"repo":"acme/app"}`, `merge-queue`},
		{"mq_enable_batch_prereqs", `{"repo":"acme/app"}`, `/enable-batch-prerequisites`},
	} {
		res := invokeMCPTool(t, opsMCP, tc.tool, tc.args)
		if res.IsError || len(res.Content) == 0 || !strings.Contains(res.Content[0].Text, tc.want) {
			t.Fatalf("split tool %s failed: %+v", tc.tool, res)
		}
	}
}

func TestMCPSplitQueueOpsHintsAndRBAC(t *testing.T) {
	assertSplitQueueOpsAnnotations(t)

	srv := New(nil, "v1.10.0-test")
	repoVisible := visibleToolSet(srv, &auth.Actor{
		Username:     "repo-mgr",
		Role:         "repo-manager",
		Capabilities: []auth.Capability{auth.CapReposWrite},
	})
	if !repoVisible["mq_sync_repo_labels"] || !repoVisible["mq_enable_batch_prereqs"] {
		t.Fatalf("repos.write actor must see mq_sync_repo_labels and mq_enable_batch_prereqs")
	}
	if repoVisible["mq_pause_repo"] || repoVisible["mq_eject_pr"] || repoVisible["mq_abort_batch"] {
		t.Fatalf("repos.write actor must NOT see queues.operate tools")
	}

	queueVisible := visibleToolSet(srv, &auth.Actor{
		Username:     "queue-op",
		Role:         "queue-operator",
		Capabilities: []auth.Capability{auth.CapQueuesOperate},
	})
	if !queueVisible["mq_pause_repo"] || !queueVisible["mq_eject_pr"] || !queueVisible["mq_abort_batch"] {
		t.Fatalf("queues.operate actor must see split queue tools")
	}
	if queueVisible["mq_sync_repo_labels"] || queueVisible["mq_enable_batch_prereqs"] {
		t.Fatalf("queues.operate actor must NOT see repos.write tools")
	}

	assertSplitQueueOpsEndToEnd(t)
}

func assertInteractiveOnlyToolDenied(t *testing.T, srv *Server, actor *auth.Actor, toolName string) {
	t.Helper()
	ctx := auth.WithActor(context.Background(), actor)
	req := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + toolName + `","arguments":{"name":"x","role":"viewer","id":"0195b4e2-3d9a-7000-8000-000000000901"}}}`
	raw, _, _, _, _ := srv.HandleMessage(ctx, []byte(req))
	var resp struct {
		Error *struct {
			Code    int                 `json:"code"`
			Message string              `json:"message"`
			Data    structuredToolError `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error == nil || resp.Error.Code != rpcErrCodeForbidden || !strings.Contains(resp.Error.Data.Remediation, "interactive") {
		t.Fatalf("expected JSON-RPC -32003 interactive error for %s, got %s", toolName, string(raw))
	}
}

func TestMCPNonInteractiveTokenToolsGating(t *testing.T) {
	srv := New(nil, "v1.10.0-test")

	nonInteractiveCases := []struct {
		name  string
		actor *auth.Actor
	}{
		{
			name: "mcp oauth admin session",
			actor: &auth.Actor{
				Username:     "alice",
				Role:         auth.RoleAdmin,
				AuthMethod:   "jwt",
				SessionKind:  "mcp",
				Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
			},
		},
		{
			name: "service api token admin",
			actor: &auth.Actor{
				Username:     "bot",
				Role:         auth.RoleAdmin,
				AuthMethod:   "api_token",
				Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
			},
		},
	}

	for _, tc := range nonInteractiveCases {
		t.Run(tc.name, func(t *testing.T) {
			seen := visibleToolSet(srv, tc.actor)
			for _, hidden := range []string{"mq_create_token", "mq_rotate_api_token"} {
				if seen[hidden] {
					t.Fatalf("%s must hide %s from tools/list", tc.name, hidden)
				}
				assertInteractiveOnlyToolDenied(t, srv, tc.actor, hidden)
			}
			if !seen["mq_revoke_token"] || !seen["mq_revoke_session"] {
				t.Fatalf("admin non-interactive actor should retain revoke tools")
			}
		})
	}

	viewerSeen := visibleToolSet(srv, &auth.Actor{
		Username:     "bob",
		Role:         auth.RoleViewer,
		AuthMethod:   "jwt",
		SessionKind:  "mcp",
		Capabilities: auth.CapabilitiesForRole(auth.RoleViewer),
	})
	for _, hidden := range []string{"mq_create_token", "mq_rotate_api_token", "mq_revoke_token", "mq_revoke_session", "mq_rename_passkey", "mq_delete_passkey"} {
		if viewerSeen[hidden] {
			t.Fatalf("non-admin MCP session must hide %s", hidden)
		}
	}

	adminSeen := visibleToolSet(srv, &auth.Actor{
		Username:     "admin-token",
		Role:         auth.RoleAdmin,
		AuthMethod:   "admin_token",
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	})
	if !adminSeen["mq_create_token"] || !adminSeen["mq_rotate_api_token"] {
		t.Fatalf("admin_token should keep visibility of mq_create_token and mq_rotate_api_token")
	}
}

func TestMCPResourcesRBACListAndForbiddenErrorCode(t *testing.T) {
	srv := New(nil, "v1.10.0-test")

	dashOnlyCtx := auth.WithActor(context.Background(), &auth.Actor{
		Username:     "dash-bot",
		Role:         auth.RoleViewer,
		AuthMethod:   "api_token",
		Capabilities: []auth.Capability{auth.CapDashboardRead},
	})

	listRaw, _, _, _, _ := srv.HandleMessage(dashOnlyCtx, []byte(`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`))
	var listResp struct {
		Result struct {
			Resources []mcpResource `json:"resources"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listRaw, &listResp); err != nil {
		t.Fatal(err)
	}
	uris := make(map[string]bool)
	for _, r := range listResp.Result.Resources {
		uris[r.URI] = true
	}
	if !uris["mergerail://overview"] || !uris["mergerail://runners"] {
		t.Fatalf("dashboard.read actor should see overview and runners, got %+v", uris)
	}
	if uris["mergerail://queues"] || uris["mergerail://policy/global"] {
		t.Fatalf("dashboard.read actor must NOT see queues or policy resources, got %+v", uris)
	}

	readRaw, _, _, _, _ := srv.HandleMessage(dashOnlyCtx, []byte(`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"mergerail://queues"}}`))
	var readResp struct {
		Error *struct {
			Code    int                 `json:"code"`
			Message string              `json:"message"`
			Data    structuredToolError `json:"data"`
		} `json:"error"`
	}
	if err := json.Unmarshal(readRaw, &readResp); err != nil {
		t.Fatal(err)
	}
	if readResp.Error == nil || readResp.Error.Code != rpcErrCodeForbidden || readResp.Error.Data.MissingCapability != "queues.read" {
		t.Fatalf("expected JSON-RPC -32003 with queues.read, got %s", string(readRaw))
	}

	forbAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(generated.ErrorResponse{Code: "forbidden", Message: "repository acme/secret is outside token scope"})
	}))
	defer forbAPI.Close()

	srvWithAPI := New(railclient.New(forbAPI.URL, "mrk_test", forbAPI.Client()), "v1.10.0-test")
	for _, payload := range []string{
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"mergerail://overview"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"mq_get_overview","arguments":{}}}`,
	} {
		raw, _, _, _, _ := srvWithAPI.HandleMessage(context.Background(), []byte(payload))
		var resp struct {
			Error *struct {
				Code int `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Error == nil || resp.Error.Code != rpcErrCodeForbidden {
			t.Fatalf("expected backend 403 to map to JSON-RPC -32003 for %s, got %s", payload, string(raw))
		}
	}
}
