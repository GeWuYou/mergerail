package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/railclient"
)

func (b *mcpBackend) EvaluatePolicyRules(ctx context.Context, req generated.PolicyRulesEvalRequest) (generated.PolicyRulesEvalResponse, error) {
	resp, err := b.srv.EvaluatePolicyRules(ctx, generated.EvaluatePolicyRulesRequestObject{Body: &req})
	if err != nil {
		return generated.PolicyRulesEvalResponse{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.EvaluatePolicyRules200JSONResponse:
		return generated.PolicyRulesEvalResponse(typed), nil
	case generated.EvaluatePolicyRules400JSONResponse:
		return generated.PolicyRulesEvalResponse{}, &railclient.APIError{StatusCode: http.StatusBadRequest, Code: typed.Code, Message: typed.Message}
	case generated.EvaluatePolicyRules403JSONResponse:
		return generated.PolicyRulesEvalResponse{}, &railclient.APIError{StatusCode: http.StatusForbidden, Code: typed.Code, Message: typed.Message}
	default:
		return generated.PolicyRulesEvalResponse{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) ExportSecurityAuditLogs(ctx context.Context, query railclient.AuditExportQuery) (string, error) {
	params := generated.ExportSecurityAuditLogsParams{}
	if f := strings.TrimSpace(query.Format); f != "" {
		pf := generated.ExportSecurityAuditLogsParamsFormat(f)
		params.Format = &pf
	}
	if query.Category != "" {
		c := generated.SecurityAuditCategory(query.Category)
		params.Category = &c
	}
	if query.Action != "" {
		params.Action = &query.Action
	}
	if query.Result != "" {
		r := generated.SecurityAuditResult(query.Result)
		params.Result = &r
	}
	if query.Actor != "" {
		params.Actor = &query.Actor
	}
	if query.Query != "" {
		params.Q = &query.Query
	}
	params.Since = query.Since
	params.Until = query.Until

	resp, err := b.srv.ExportSecurityAuditLogs(ctx, generated.ExportSecurityAuditLogsRequestObject{Params: params})
	if err != nil {
		return "", formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.ExportSecurityAuditLogs400JSONResponse:
		return "", &railclient.APIError{StatusCode: http.StatusBadRequest, Code: typed.Code, Message: typed.Message}
	case generated.ExportSecurityAuditLogs403JSONResponse:
		return "", &railclient.APIError{StatusCode: http.StatusForbidden, Code: typed.Code, Message: typed.Message}
	default:
		rec := httptest.NewRecorder()
		if err := resp.VisitExportSecurityAuditLogsResponse(rec); err != nil {
			return "", err
		}
		return rec.Body.String(), nil
	}
}

func (b *mcpBackend) ListOffsiteBackups(ctx context.Context) (generated.OffsiteBackupListResponse, error) {
	resp, err := b.srv.ListOffsiteBackups(ctx, generated.ListOffsiteBackupsRequestObject{})
	if err != nil {
		return generated.OffsiteBackupListResponse{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.ListOffsiteBackups200JSONResponse:
		return generated.OffsiteBackupListResponse(typed), nil
	case generated.ListOffsiteBackups403JSONResponse:
		return generated.OffsiteBackupListResponse{}, &railclient.APIError{StatusCode: http.StatusForbidden, Code: typed.Code, Message: typed.Message}
	default:
		return generated.OffsiteBackupListResponse{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) PushOffsiteBackup(ctx context.Context) (generated.OffsiteBackupPushResponse, error) {
	resp, err := b.srv.PushOffsiteBackup(ctx, generated.PushOffsiteBackupRequestObject{})
	if err != nil {
		return generated.OffsiteBackupPushResponse{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.PushOffsiteBackup200JSONResponse:
		return generated.OffsiteBackupPushResponse(typed), nil
	case generated.PushOffsiteBackup400JSONResponse:
		return generated.OffsiteBackupPushResponse{}, &railclient.APIError{StatusCode: http.StatusBadRequest, Code: typed.Code, Message: typed.Message}
	case generated.PushOffsiteBackup403JSONResponse:
		return generated.OffsiteBackupPushResponse{}, &railclient.APIError{StatusCode: http.StatusForbidden, Code: typed.Code, Message: typed.Message}
	default:
		return generated.OffsiteBackupPushResponse{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) RestoreOffsiteBackup(ctx context.Context, req generated.OffsiteBackupRestoreRequest) (generated.OffsiteBackupRestoreResponse, error) {
	resp, err := b.srv.RestoreOffsiteBackup(ctx, generated.RestoreOffsiteBackupRequestObject{Body: &req})
	if err != nil {
		return generated.OffsiteBackupRestoreResponse{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.RestoreOffsiteBackup200JSONResponse:
		return generated.OffsiteBackupRestoreResponse(typed), nil
	case generated.RestoreOffsiteBackup400JSONResponse:
		return generated.OffsiteBackupRestoreResponse{}, &railclient.APIError{StatusCode: http.StatusBadRequest, Code: typed.Code, Message: typed.Message}
	case generated.RestoreOffsiteBackup403JSONResponse:
		return generated.OffsiteBackupRestoreResponse{}, &railclient.APIError{StatusCode: http.StatusForbidden, Code: typed.Code, Message: typed.Message}
	default:
		return generated.OffsiteBackupRestoreResponse{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) RotateOffsiteBackupKeys(ctx context.Context, req generated.OffsiteBackupRotateKeysRequest) (generated.OffsiteBackupRotateKeysResponse, error) {
	resp, err := b.srv.RotateOffsiteBackupKeys(ctx, generated.RotateOffsiteBackupKeysRequestObject{Body: &req})
	if err != nil {
		return generated.OffsiteBackupRotateKeysResponse{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.RotateOffsiteBackupKeys200JSONResponse:
		return generated.OffsiteBackupRotateKeysResponse(typed), nil
	case generated.RotateOffsiteBackupKeys400JSONResponse:
		return generated.OffsiteBackupRotateKeysResponse{}, &railclient.APIError{StatusCode: http.StatusBadRequest, Code: typed.Code, Message: typed.Message}
	case generated.RotateOffsiteBackupKeys403JSONResponse:
		return generated.OffsiteBackupRotateKeysResponse{}, &railclient.APIError{StatusCode: http.StatusForbidden, Code: typed.Code, Message: typed.Message}
	default:
		return generated.OffsiteBackupRotateKeysResponse{}, fmt.Errorf("unexpected response type %T", resp)
	}
}

func (b *mcpBackend) GetChatOpsStatus(ctx context.Context) (generated.ChatOpsStatusResponse, error) {
	resp, err := b.srv.GetChatOpsStatus(ctx, generated.GetChatOpsStatusRequestObject{})
	if err != nil {
		return generated.ChatOpsStatusResponse{}, formatMCPBackendErr(err)
	}
	switch typed := resp.(type) {
	case generated.GetChatOpsStatus200JSONResponse:
		return generated.ChatOpsStatusResponse(typed), nil
	case generated.GetChatOpsStatus403JSONResponse:
		return generated.ChatOpsStatusResponse{}, &railclient.APIError{StatusCode: http.StatusForbidden, Code: typed.Code, Message: typed.Message}
	default:
		return generated.ChatOpsStatusResponse{}, fmt.Errorf("unexpected response type %T", resp)
	}
}
