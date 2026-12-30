package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/handler"
)

func TestMigrateLegacyNotificationChannelPreservesSecretAndClearsLegacy(t *testing.T) {
	fx := newSystemSettingsTestFixture(t)
	ctx := context.Background()
	adminUser, err := fx.st.EnsureBreakGlassUser(ctx)
	if err != nil {
		t.Fatalf("ensure break-glass user: %v", err)
	}
	adminActor := &auth.Actor{
		UserID:       adminUser.ID,
		Username:     adminUser.Username,
		Role:         auth.RoleAdmin,
		Capabilities: auth.CapabilitiesForRole(auth.RoleAdmin),
	}
	_, adminToken, err := fx.srv.AuthService().CreateServiceAPIToken(ctx, *adminActor, "admin-tok", auth.RoleAdmin, nil, 7)
	if err != nil {
		t.Fatalf("create admin token: %v", err)
	}
	doReq := func(method, path string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		if len(body) > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		fx.r.ServeHTTP(w, req)
		return w
	}

	// 1. Unconfigured legacy webhook returns 400 legacy_notify_not_configured.
	wEmpty := doReq(http.MethodPost, "/api/v1/notifications/channels/migrate-legacy", []byte(`{}`))
	if wEmpty.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when legacy webhook unconfigured, got %d: %s", wEmpty.Code, wEmpty.Body.String())
	}

	// 2. Configure legacy webhook URL + HMAC secret via PUT /api/v1/system/settings.
	getW := doReq(http.MethodGet, "/api/v1/system/settings", nil)
	var current generated.SystemSettingsResponse
	if err := json.Unmarshal(getW.Body.Bytes(), &current); err != nil {
		t.Fatalf("decode settings: %v", err)
	}
	secretVal := "legacy-hmac-secret-xyz"
	putBody, _ := json.Marshal(generated.SystemSettingsUpdateRequest{
		ExpectedVersion: current.Version,
		Settings: generated.SystemSettingsWrite{
			AccessTokenTTLMin:          current.Settings.AccessTokenTTLMin,
			RefreshTokenTTLDays:        current.Settings.RefreshTokenTTLDays,
			CliRefreshTokenTTLDays:     current.Settings.CliRefreshTokenTTLDays,
			DefaultOauthRole:           current.Settings.DefaultOauthRole,
			WebauthnEnabled:            current.Settings.WebauthnEnabled,
			LogLevel:                   current.Settings.LogLevel,
			WebhookRetentionDays:       current.Settings.WebhookRetentionDays,
			AuditRetentionDays:         current.Settings.AuditRetentionDays,
			SecurityAuditRetentionDays: &current.Settings.SecurityAuditRetentionDays,
			UpdateCheckEnabled:         current.Settings.UpdateCheckEnabled,
			UpdateCleanupOldArtifacts:  &current.Settings.UpdateCleanupOldArtifacts,
			UpdateChannel:              current.Settings.UpdateChannel,
			NotifyWebhookURL:           fx.hookURL,
			NotifyWebhookSecret:        &secretVal,
			NotifyEvents:               []generated.NotifyEventType{generated.NotifyEventType("pr_ejected"), generated.NotifyEventType("batch_fallback")},
		},
	})
	putW := doReq(http.MethodPut, "/api/v1/system/settings", putBody)
	if putW.Code != http.StatusOK {
		t.Fatalf("PUT settings expected 200, got %d: %s", putW.Code, putW.Body.String())
	}

	// 3. Call POST /api/v1/notifications/channels/migrate-legacy.
	migW := doReq(http.MethodPost, "/api/v1/notifications/channels/migrate-legacy", []byte(`{"name":"Ops Legacy Hook"}`))
	if migW.Code != http.StatusCreated {
		t.Fatalf("migrate-legacy expected 201, got %d: %s", migW.Code, migW.Body.String())
	}
	var migResp generated.MigrateLegacyNotificationResponse
	if err := json.Unmarshal(migW.Body.Bytes(), &migResp); err != nil {
		t.Fatalf("decode migrate response: %v", err)
	}
	if migResp.Channel.Name != "Ops Legacy Hook" || migResp.Channel.Kind != generated.NotificationChannelKindGenericWebhook || !migResp.Channel.HasSecret {
		t.Fatalf("unexpected migrated channel: %+v", migResp.Channel)
	}

	// Verify secret was preserved intact in persisted store.
	persisted, err := fx.st.GetNotificationChannel(ctx, migResp.Channel.ID)
	if err != nil || persisted == nil || persisted.Secret != secretVal {
		t.Fatalf("expected secret %q to be preserved in new channel, got %+v err=%v", secretVal, persisted, err)
	}

	// Verify legacy settings were cleared.
	afterW := doReq(http.MethodGet, "/api/v1/system/settings", nil)
	var after generated.SystemSettingsResponse
	if err := json.Unmarshal(afterW.Body.Bytes(), &after); err != nil {
		t.Fatalf("decode settings after migrate: %v", err)
	}
	if after.Settings.NotifyWebhookURL != "" || after.NotifyWebhookSecretConfigured {
		t.Fatalf("expected legacy webhook url and secret cleared, got url=%q secretConfigured=%v", after.Settings.NotifyWebhookURL, after.NotifyWebhookSecretConfigured)
	}

	// Verify MCP backend parity method works too (returns 400 now that legacy is cleared).
	actCtx := auth.WithActor(ctx, adminActor)
	if _, err := handler.NewMCPBackend(fx.srv).MigrateLegacyNotificationChannel(actCtx, generated.MigrateLegacyNotificationRequest{}); err == nil {
		t.Fatalf("expected error on second migrate-legacy call")
	}
}
