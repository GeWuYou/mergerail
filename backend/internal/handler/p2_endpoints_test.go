package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/backupfile"
	"github.com/GeWuYou/mergerail/internal/chatops"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/handler"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/router"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
	"github.com/gin-gonic/gin"
)

func TestP2EndpointsEndToEnd(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "test.db")
	st, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()

	pm, err := policy.NewManager(ctx, st, nil, nil)
	if err != nil {
		t.Fatalf("policy manager: %v", err)
	}
	eng := scheduler.NewEngine(st, nil, pm, nil, nil)

	offsiteMgr, err := backupfile.NewOffsiteManager(backupfile.OffsiteConfig{
		Enabled:        true,
		Provider:       "local",
		Endpoint:       filepath.Join(tmp, "offsite"),
		Prefix:         "test-p2",
		EncryptionKey:  "p2-test-key",
		RetentionCount: 5,
	}, st, tmp, dbPath, nil)
	if err != nil {
		t.Fatalf("offsite manager: %v", err)
	}

	chatSvc := chatops.NewService(chatops.Config{
		SlackSigningSecret:  "test-slack-secret",
		FeishuSigningSecret: "test-feishu-secret",
		ReplayWindow:        5 * time.Minute,
	}, eng, st)

	srv := handler.NewServer("test", "http://forge.local", "", st, pm, eng, nil).
		WithOffsiteBackupManager(offsiteMgr).
		WithChatOpsService(chatSvc)
	engine := router.New(srv, nil, httpresponse.NewWriter(nil), router.Options{})

	assertEvaluatePolicyRules(t, engine)
	assertOffsiteBackupFlow(t, engine)
	assertSIEMAuditExport(t, st, engine)
	assertChatOpsEndpoints(t, engine)
}

func assertEvaluatePolicyRules(t *testing.T, engine http.Handler) {
	t.Helper()
	evalPayload := `{"base_branch":"release/1.0","changed_files":["infra/main.tf"],"codeowners_content":"infra/** @org/infra","rules":[{"name":"infra-guard","match":{"base_branches":["release/*"],"codeowners":["@org/infra"]},"actions":{"extra_approvals":2,"required_checks":["terraform-plan"]}}]}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/policies/rules/evaluate", strings.NewReader(evalPayload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"infra-guard"`) || !strings.Contains(rec.Body.String(), `"terraform-plan"`) {
		t.Fatalf("evaluatePolicyRules failed: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func assertOffsiteBackupFlow(t *testing.T, engine http.Handler) {
	t.Helper()
	pushRec := httptest.NewRecorder()
	engine.ServeHTTP(pushRec, httptest.NewRequest(http.MethodPost, "/api/v1/system/backups/offsite/push", nil))
	if pushRec.Code != http.StatusOK {
		t.Fatalf("pushOffsiteBackup failed: status=%d body=%s", pushRec.Code, pushRec.Body.String())
	}
	var pushOut struct {
		Key       string `json:"key"`
		Encrypted bool   `json:"encrypted"`
	}
	if err := json.Unmarshal(pushRec.Body.Bytes(), &pushOut); err != nil || !pushOut.Encrypted || pushOut.Key == "" {
		t.Fatalf("unexpected push response: %s", pushRec.Body.String())
	}

	listRec := httptest.NewRecorder()
	engine.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/api/v1/system/backups/offsite", nil))
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), pushOut.Key) {
		t.Fatalf("listOffsiteBackups failed: status=%d body=%s", listRec.Code, listRec.Body.String())
	}

	// Default verify_only (omitted) must default safely to true without staging a file.
	defaultRestoreBody, _ := json.Marshal(map[string]any{"key": pushOut.Key})
	defaultReq := httptest.NewRequest(http.MethodPost, "/api/v1/system/backups/offsite/restore", bytes.NewReader(defaultRestoreBody))
	defaultReq.Header.Set("Content-Type", "application/json")
	defaultRec := httptest.NewRecorder()
	engine.ServeHTTP(defaultRec, defaultReq)
	if defaultRec.Code != http.StatusOK || !strings.Contains(defaultRec.Body.String(), `"verified_only":true`) || strings.Contains(defaultRec.Body.String(), `"restored_to"`) {
		t.Fatalf("default restoreOffsiteBackup must default to verify_only=true: status=%d body=%s", defaultRec.Code, defaultRec.Body.String())
	}

	// Out-of-prefix key must be rejected with 400.
	outOfPrefixBody, _ := json.Marshal(map[string]any{"key": "other-prefix/evil.mrbackup.enc", "verify_only": true})
	oopReq := httptest.NewRequest(http.MethodPost, "/api/v1/system/backups/offsite/restore", bytes.NewReader(outOfPrefixBody))
	oopReq.Header.Set("Content-Type", "application/json")
	oopRec := httptest.NewRecorder()
	engine.ServeHTTP(oopRec, oopReq)
	if oopRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for out-of-prefix backup key, got %d body=%s", oopRec.Code, oopRec.Body.String())
	}

	// Path traversal target_path must be rejected with 400.
	traversalBody, _ := json.Marshal(map[string]any{"key": pushOut.Key, "verify_only": false, "target_path": "../escape.db"})
	travReq := httptest.NewRequest(http.MethodPost, "/api/v1/system/backups/offsite/restore", bytes.NewReader(traversalBody))
	travReq.Header.Set("Content-Type", "application/json")
	travRec := httptest.NewRecorder()
	engine.ServeHTTP(travRec, travReq)
	if travRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal target_path, got %d body=%s", travRec.Code, travRec.Body.String())
	}

	restoreBody, _ := json.Marshal(map[string]any{"key": pushOut.Key, "verify_only": true})
	restoreReq := httptest.NewRequest(http.MethodPost, "/api/v1/system/backups/offsite/restore", bytes.NewReader(restoreBody))
	restoreReq.Header.Set("Content-Type", "application/json")
	restoreRec := httptest.NewRecorder()
	engine.ServeHTTP(restoreRec, restoreReq)
	if restoreRec.Code != http.StatusOK || !strings.Contains(restoreRec.Body.String(), `"quick_check":"ok"`) {
		t.Fatalf("restoreOffsiteBackup failed: status=%d body=%s", restoreRec.Code, restoreRec.Body.String())
	}
}

func assertSIEMAuditExport(t *testing.T, st *sqlite.Store, engine http.Handler) {
	t.Helper()
	_ = st.AppendSecurityAudit(context.Background(), domain.SecurityAuditLog{
		Category:  domain.AuditCategorySystem,
		Action:    domain.AuditActionSystemBackupCreated,
		Result:    domain.AuditResultSuccess,
		ActorType: domain.AuditActorUser,
		ActorName: "admin",
		Summary:   "test audit entry",
	})
	expJSONL := httptest.NewRecorder()
	engine.ServeHTTP(expJSONL, httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs/export?format=jsonl", nil))
	if expJSONL.Code != http.StatusOK || !strings.Contains(expJSONL.Header().Get("Content-Type"), "application/x-ndjson") || !strings.Contains(expJSONL.Header().Get("Content-Disposition"), "attachment;") {
		t.Fatalf("jsonl export headers/status failed: code=%d ct=%q cd=%q", expJSONL.Code, expJSONL.Header().Get("Content-Type"), expJSONL.Header().Get("Content-Disposition"))
	}
	if !strings.Contains(expJSONL.Body.String(), "test audit entry") {
		t.Fatalf("jsonl export missing audit record: %s", expJSONL.Body.String())
	}

	expCSV := httptest.NewRecorder()
	engine.ServeHTTP(expCSV, httptest.NewRequest(http.MethodGet, "/api/v1/audit-logs/export?format=csv", nil))
	if expCSV.Code != http.StatusOK || !strings.Contains(expCSV.Header().Get("Content-Type"), "text/csv") || !strings.Contains(expCSV.Body.String(), "id,created_at,category") {
		t.Fatalf("csv export failed: code=%d ct=%q body=%s", expCSV.Code, expCSV.Header().Get("Content-Type"), expCSV.Body.String())
	}
}

func assertChatOpsEndpoints(t *testing.T, engine http.Handler) {
	t.Helper()
	statusRec := httptest.NewRecorder()
	engine.ServeHTTP(statusRec, httptest.NewRequest(http.MethodGet, "/api/v1/chatops/status", nil))
	if statusRec.Code != http.StatusOK || !strings.Contains(statusRec.Body.String(), `"slack_enabled":true`) {
		t.Fatalf("getChatOpsStatus failed: code=%d body=%s", statusRec.Code, statusRec.Body.String())
	}

	ts := strconv.FormatInt(time.Now().UTC().Unix(), 10)
	feishuChal := []byte(`{"type":"url_verification","challenge":"ok-chal"}`)
	fReq := httptest.NewRequest(http.MethodPost, "/api/v1/chatops/feishu/interactions", bytes.NewReader(feishuChal))
	fReq.Header.Set("X-Lark-Request-Timestamp", ts)
	fReq.Header.Set("X-Lark-Request-Nonce", "n-1")
	fReq.Header.Set("X-Lark-Signature", chatops.SignFeishuCallback(ts, "n-1", "test-feishu-secret", feishuChal))
	fRec := httptest.NewRecorder()
	engine.ServeHTTP(fRec, fReq)
	if fRec.Code != http.StatusOK || !strings.Contains(fRec.Body.String(), `"ok-chal"`) {
		t.Fatalf("feishu challenge failed: code=%d body=%s", fRec.Code, fRec.Body.String())
	}

	badSlack := httptest.NewRequest(http.MethodPost, "/api/v1/chatops/slack/interactions", strings.NewReader("payload="+url.QueryEscape(`{}`)))
	badSlack.Header.Set("X-Slack-Request-Timestamp", ts)
	badSlack.Header.Set("X-Slack-Signature", "v0=invalid")
	badRec := httptest.NewRecorder()
	engine.ServeHTTP(badRec, badSlack)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid slack signature, got %d", badRec.Code)
	}
}
