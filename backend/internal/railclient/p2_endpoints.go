package railclient

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
)

// AuditExportQuery filters SIEM streaming security audit log exports.
type AuditExportQuery struct {
	Format   string
	Category string
	Action   string
	Result   string
	Actor    string
	Query    string
	Since    *time.Time
	Until    *time.Time
}

// EvaluatePolicyRules validates and dry-run evaluates ordered conditional policy rules.
func (c *Client) EvaluatePolicyRules(ctx context.Context, req generated.PolicyRulesEvalRequest) (generated.PolicyRulesEvalResponse, error) {
	var out generated.PolicyRulesEvalResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/policies/rules/evaluate", req, &out)
	return out, err
}

// ExportSecurityAuditLogs streams SIEM-formatted (jsonl or csv) security audit logs.
func (c *Client) ExportSecurityAuditLogs(ctx context.Context, query AuditExportQuery) (string, error) {
	q := url.Values{}
	if f := strings.TrimSpace(query.Format); f != "" {
		q.Set("format", f)
	}
	if query.Category != "" {
		q.Set("category", strings.TrimSpace(query.Category))
	}
	if query.Action != "" {
		q.Set("action", strings.TrimSpace(query.Action))
	}
	if query.Result != "" {
		q.Set("result", strings.TrimSpace(query.Result))
	}
	if query.Actor != "" {
		q.Set("actor", strings.TrimSpace(query.Actor))
	}
	if query.Query != "" {
		q.Set("q", strings.TrimSpace(query.Query))
	}
	if query.Since != nil && !query.Since.IsZero() {
		q.Set("since", query.Since.UTC().Format(time.RFC3339))
	}
	if query.Until != nil && !query.Until.IsZero() {
		q.Set("until", query.Until.UTC().Format(time.RFC3339))
	}
	p := "/api/v1/audit-logs/export"
	if encoded := q.Encode(); encoded != "" {
		p += "?" + encoded
	}
	return c.doRawText(ctx, http.MethodGet, p)
}

func (c *Client) doRawText(ctx context.Context, method, path string) (string, error) {
	if c.needsProactiveRefresh() {
		if _, err := c.refreshCLISession(ctx, ""); err != nil && c.isAccessTokenMissingOrExpired() {
			return "", err
		}
	}
	bearer := c.currentBearerToken()
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, nil)
	if err != nil {
		return "", err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", parseAPIError(resp.StatusCode, raw)
	}
	return string(raw), nil
}

// ListOffsiteBackups fetches offsite backup provider status and encrypted archive objects.
func (c *Client) ListOffsiteBackups(ctx context.Context) (generated.OffsiteBackupListResponse, error) {
	var out generated.OffsiteBackupListResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/system/backups/offsite", nil, &out)
	return out, err
}

// PushOffsiteBackup triggers an immediate encrypted offsite backup upload and retention prune.
func (c *Client) PushOffsiteBackup(ctx context.Context) (generated.OffsiteBackupPushResponse, error) {
	var out generated.OffsiteBackupPushResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/system/backups/offsite/push", nil, &out)
	return out, err
}

// RestoreOffsiteBackup downloads, decrypts, verifies, and optionally restores an offsite backup archive.
func (c *Client) RestoreOffsiteBackup(ctx context.Context, req generated.OffsiteBackupRestoreRequest) (generated.OffsiteBackupRestoreResponse, error) {
	var out generated.OffsiteBackupRestoreResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/system/backups/offsite/restore", req, &out)
	return out, err
}

// RotateOffsiteBackupKeys re-encrypts existing offsite MRBK archives onto the current primary key.
func (c *Client) RotateOffsiteBackupKeys(ctx context.Context, req generated.OffsiteBackupRotateKeysRequest) (generated.OffsiteBackupRotateKeysResponse, error) {
	var out generated.OffsiteBackupRotateKeysResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/v1/system/backups/offsite/rotate-keys", req, &out)
	return out, err
}

// GetChatOpsStatus fetches redacted readiness and callback URLs for two-way Slack & Feishu ChatOps.
func (c *Client) GetChatOpsStatus(ctx context.Context) (generated.ChatOpsStatusResponse, error) {
	var out generated.ChatOpsStatusResponse
	err := c.doJSON(ctx, http.MethodGet, "/api/v1/chatops/status", nil, &out)
	return out, err
}
