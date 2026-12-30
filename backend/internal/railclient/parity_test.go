package railclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
)

const (
	parityUserID    = "0195b4e2-3d9a-7000-8000-000000000101"
	paritySessionID = "0195b4e2-3d9a-7000-8000-000000000102"
	parityPasskeyID = "0195b4e2-3d9a-7000-8000-000000000103"
	parityAuditID   = "0195b4e2-3d9a-7000-8000-000000000104"
	parityEventID   = "0195b4e2-3d9a-7000-8000-000000000105"
)

func newAccessAuditTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	routes := map[string]http.HandlerFunc{
		"GET /api/v1/events": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("cursor") != "cur_ev_1" || q.Get("repo") != "acme/app" || q.Get("sort_by") != "repo" || q.Get("sort_dir") != "asc" {
				t.Errorf("unexpected events query: %s", r.URL.RawQuery)
			}
			next := "cur_ev_2"
			_ = json.NewEncoder(w).Encode(generated.AuditEventListResponse{
				Events:     []generated.AuditEvent{{ID: parityEventID, RepoFullName: "acme/app", PrNumber: 7, Kind: "merged", Message: "ok", CreatedAt: time.Now().UTC()}},
				Total:      1,
				NextCursor: &next,
			})
		},
		"GET /api/v1/audit-logs": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("category") != "access" || q.Get("result") != "success" || q.Get("cursor") != "cur_au_1" || q.Get("q") != "role" || q.Get("sort_by") != "outcome" || q.Get("sort_dir") != "asc" {
				t.Errorf("unexpected audit query: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(generated.SecurityAuditListResponse{
				Items: []generated.SecurityAuditLog{{ID: parityAuditID, Category: generated.SecurityAuditCategoryAccess, Action: "role_updated", Result: generated.SecurityAuditResultSuccess, Summary: "updated"}},
				Total: 1,
				Limit: 20,
			})
		},
		"GET /api/v1/queues/history": func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("sort_by") != "duration" || q.Get("sort_dir") != "desc" {
				t.Errorf("unexpected history query: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(generated.QueueHistoryResponse{
				Items: []generated.QueueHistoryItem{{ID: parityEventID, RepoFullName: "acme/app", PrNumber: 7, State: generated.QueueStateMERGED}},
				Total: 1,
			})
		},
		"GET /api/v1/users": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.UserListResponse{
				Users: []generated.UserProfile{{ID: parityUserID, Username: "alice", Role: generated.UserRoleOperator}},
			})
		},
		"PATCH /api/v1/users/" + parityUserID: func(w http.ResponseWriter, r *http.Request) {
			var req generated.UpdateUserRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(generated.UserProfile{ID: parityUserID, Username: "alice", Role: generated.UserRole(req.Role), Disabled: req.Disabled})
		},
		"GET /api/v1/auth/sessions": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.AuthSessionListResponse{
				Sessions: []generated.AuthSessionView{{FamilyID: paritySessionID, UserID: parityUserID, Username: "alice", IP: "127.0.0.1"}},
			})
		},
		"DELETE /api/v1/auth/sessions/" + paritySessionID: func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(generated.ActionResult{Ok: true, Message: "session revoked"})
		},
		"PATCH /api/v1/auth/passkeys/" + parityPasskeyID: func(w http.ResponseWriter, r *http.Request) {
			var req generated.RenamePasskeyRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(generated.PasskeyView{ID: parityPasskeyID, Name: req.Name, Username: "alice"})
		},
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h, ok := routes[r.Method+" "+r.URL.Path]; ok {
			h(w, r)
			return
		}
		http.NotFound(w, r)
	}))
}

func TestClientAccessAuditAndEventsCursor(t *testing.T) {
	srv := newAccessAuditTestServer(t)
	defer srv.Close()

	cli := New(srv.URL, "mrk_test", srv.Client())
	ctx := context.Background()

	evRes, err := cli.ListEvents(ctx, EventQuery{Repo: "acme/app", Limit: 10, Cursor: "cur_ev_1", SortBy: "repo", SortDir: "asc"})
	if err != nil || len(evRes.Events) != 1 || evRes.NextCursor == nil || *evRes.NextCursor != "cur_ev_2" {
		t.Fatalf("ListEvents: res=%+v err=%v", evRes, err)
	}

	auRes, err := cli.ListSecurityAuditLogs(ctx, SecurityAuditQuery{
		Category: "access",
		Result:   "success",
		Query:    "role",
		Cursor:   "cur_au_1",
		Limit:    20,
		SortBy:   "outcome",
		SortDir:  "asc",
	})
	if err != nil || len(auRes.Items) != 1 || auRes.Items[0].ID != parityAuditID {
		t.Fatalf("ListSecurityAuditLogs: res=%+v err=%v", auRes, err)
	}

	histRes, err := cli.ListQueueHistory(ctx, QueueHistoryQuery{SortBy: "duration", SortDir: "desc", Limit: 10})
	if err != nil || len(histRes.Items) != 1 || histRes.Items[0].ID != parityEventID {
		t.Fatalf("ListQueueHistory: res=%+v err=%v", histRes, err)
	}

	users, err := cli.ListUsers(ctx)
	if err != nil || len(users.Users) != 1 || users.Users[0].ID != parityUserID {
		t.Fatalf("ListUsers: res=%+v err=%v", users, err)
	}
	updUser, err := cli.UpdateUser(ctx, parityUserID, generated.UpdateUserRequest{Role: string(generated.UserRoleAdmin), Disabled: true})
	if err != nil || updUser.Role != generated.UserRoleAdmin || !updUser.Disabled {
		t.Fatalf("UpdateUser: res=%+v err=%v", updUser, err)
	}

	sessions, err := cli.ListAuthSessions(ctx)
	if err != nil || len(sessions.Sessions) != 1 || sessions.Sessions[0].FamilyID != paritySessionID {
		t.Fatalf("ListAuthSessions: res=%+v err=%v", sessions, err)
	}
	revSess, err := cli.RevokeAuthSession(ctx, paritySessionID)
	if err != nil || !revSess.Ok {
		t.Fatalf("RevokeAuthSession: res=%+v err=%v", revSess, err)
	}

	pk, err := cli.RenamePasskey(ctx, parityPasskeyID, "Work YubiKey")
	if err != nil || pk.Name != "Work YubiKey" {
		t.Fatalf("RenamePasskey: res=%+v err=%v", pk, err)
	}
}

func newSystemSettingsTestServer(putAttempts *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/system/settings":
			ver := 1
			if putAttempts.Load() > 0 {
				ver = 2
			}
			_ = json.NewEncoder(w).Encode(generated.SystemSettingsResponse{
				Version:   ver,
				ForgeType: "gitea",
				Settings: generated.SystemSettings{
					AccessTokenTTLMin:          15,
					RefreshTokenTTLDays:        14,
					CliRefreshTokenTTLDays:     30,
					DefaultOauthRole:           generated.UserRoleViewer,
					LogLevel:                   generated.SystemLogLevelInfo,
					WebhookRetentionDays:       30,
					AuditRetentionDays:         90,
					SecurityAuditRetentionDays: 180,
					UpdateChannel:              generated.SystemUpdateChannelStable,
					NotifyEvents:               []generated.NotifyEventType{generated.PrEjected},
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/system/settings":
			if putAttempts.Add(1) == 1 {
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(generated.ErrorResponse{Code: "version_conflict", Message: "conflict"})
				return
			}
			var req generated.SystemSettingsUpdateRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(generated.SystemSettingsResponse{
				Version: req.ExpectedVersion + 1,
				Settings: generated.SystemSettings{
					LogLevel:      req.Settings.LogLevel,
					UpdateChannel: req.Settings.UpdateChannel,
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/system/settings/probe-forge":
			_ = json.NewEncoder(w).Encode(generated.ForgeProbeResponse{Ok: true, ForgeType: "gitea", LatencyMs: 12})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/system/settings/backup":
			_ = json.NewEncoder(w).Encode(generated.SystemBackupResponse{Filename: "mergerail-backup.db", SizeBytes: 4096})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/system/settings/notify/test":
			_ = json.NewEncoder(w).Encode(generated.NotifyTestResponse{Ok: true, StatusCode: 200, LatencyMs: 30})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/system/update":
			_ = json.NewEncoder(w).Encode(generated.UpdateInfoResponse{CurrentVersion: "v1.0.0", UpdateAvailable: true})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/system/update/check":
			tag := "v1.1.0"
			_ = json.NewEncoder(w).Encode(generated.UpdateInfoResponse{CurrentVersion: "v1.0.0", LatestTag: &tag, UpdateAvailable: true})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/system/update/apply":
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(generated.UpdateOperationStatus{OperationID: "op-1", State: generated.UpdateOperationStatePulling, TargetVersion: "v1.1.0"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/system/update/updater":
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(generated.UpdateOperationStatus{OperationID: "op-upd", State: generated.UpdateOperationStatePulling, TargetVersion: "v1.1.0"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/system/backups/offsite/rotate-keys":
			_ = json.NewEncoder(w).Encode(generated.OffsiteBackupRotateKeysResponse{DryRun: true, KeyID: "12345678", Scanned: 3, Rotated: 2, AlreadyCurrent: 1})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/repos/acme/app/effective-policy":
			_ = json.NewEncoder(w).Encode(generated.RepoEffectivePolicyResponse{
				RepoFullName: "acme/app", BaseBranch: "main", PoolName: "default", RepoFilePresent: true,
				Provenance: []generated.PolicyFieldProvenance{{Field: "enrollment_mode", Value: "auto_merge", Source: generated.PolicyFieldProvenanceSourceRepoFile}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/system/update/status":
			_ = json.NewEncoder(w).Encode(generated.UpdateOperationStatus{OperationID: "op-1", State: generated.UpdateOperationStateSucceeded, Progress: 100})
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestClientSystemSettingsCASAndServerUpdate(t *testing.T) {
	var putAttempts atomic.Int32
	srv := newSystemSettingsTestServer(&putAttempts)
	defer srv.Close()

	cli := New(srv.URL, "mrk_test", srv.Client())
	ctx := context.Background()

	lvl := "debug"
	saved, err := cli.PatchSystemSettings(ctx, SystemSettingsPatch{LogLevel: &lvl})
	if err != nil || saved.Version != 3 || saved.Settings.LogLevel != generated.SystemLogLevelDebug {
		t.Fatalf("PatchSystemSettings CAS retry failed: res=%+v err=%v", saved, err)
	}
	if putAttempts.Load() != 2 {
		t.Fatalf("expected 2 PUT attempts for CAS retry, got %d", putAttempts.Load())
	}

	if probe, err := cli.ProbeForgeConnection(ctx); err != nil || !probe.Ok {
		t.Fatalf("ProbeForgeConnection: %+v err=%v", probe, err)
	}
	if bkp, err := cli.CreateSystemBackup(ctx); err != nil || bkp.Filename != "mergerail-backup.db" {
		t.Fatalf("CreateSystemBackup: %+v err=%v", bkp, err)
	}
	if nt, err := cli.SendTestNotification(ctx); err != nil || !nt.Ok {
		t.Fatalf("SendTestNotification: %+v err=%v", nt, err)
	}
	if info, err := cli.GetSystemUpdate(ctx); err != nil || !info.UpdateAvailable {
		t.Fatalf("GetSystemUpdate: %+v err=%v", info, err)
	}
	if chk, err := cli.CheckSystemUpdate(ctx); err != nil || chk.LatestTag == nil || *chk.LatestTag != "v1.1.0" {
		t.Fatalf("CheckSystemUpdate: %+v err=%v", chk, err)
	}
	target := "v1.1.0"
	if op, err := cli.ApplySystemUpdate(ctx, generated.ApplyUpdateRequest{TargetVersion: &target}); err != nil || op.State != generated.UpdateOperationStatePulling {
		t.Fatalf("ApplySystemUpdate: %+v err=%v", op, err)
	}
	if st, err := cli.GetSystemUpdateStatus(ctx); err != nil || st.State != generated.UpdateOperationStateSucceeded {
		t.Fatalf("GetSystemUpdateStatus: %+v err=%v", st, err)
	}
	assertWave4ClientParity(ctx, t, cli, target)
}

func assertWave4ClientParity(ctx context.Context, t *testing.T, cli *Client, target string) {
	t.Helper()
	if opUpd, err := cli.ApplyUpdaterSelfUpdate(ctx, generated.ApplyUpdaterUpdateRequest{TargetVersion: &target}); err != nil || opUpd.OperationID != "op-upd" {
		t.Fatalf("ApplyUpdaterSelfUpdate: %+v err=%v", opUpd, err)
	}
	dry := true
	if rot, err := cli.RotateOffsiteBackupKeys(ctx, generated.OffsiteBackupRotateKeysRequest{DryRun: &dry}); err != nil || rot.KeyID != "12345678" || rot.Rotated != 2 {
		t.Fatalf("RotateOffsiteBackupKeys: %+v err=%v", rot, err)
	}
	if eff, err := cli.GetRepoEffectivePolicy(ctx, "acme", "app", "main", nil); err != nil || !eff.RepoFilePresent || eff.RepoFullName != "acme/app" {
		t.Fatalf("GetRepoEffectivePolicy: %+v err=%v", eff, err)
	}
}
