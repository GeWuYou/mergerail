package handler

import (
	"context"
	"fmt"
	"strings"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/backupfile"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
)

// WithOffsiteBackupManager attaches the encrypted offsite backup manager.
func (s *Server) WithOffsiteBackupManager(m *backupfile.OffsiteManager) *Server {
	s.offsiteBackups = m
	return s
}

// ListOffsiteBackups returns offsite backup provider status and encrypted archive inventory.
func (s *Server) ListOffsiteBackups(ctx context.Context, _ generated.ListOffsiteBackupsRequestObject) (generated.ListOffsiteBackupsResponseObject, error) {
	reqCtx := requestContext(ctx)
	if _, err := s.authorizeGlobal(ctx, auth.CapUsersManage); err != nil {
		if isErr(err, domain.ErrForbidden) {
			return generated.ListOffsiteBackups403JSONResponse(buildErrorResponse(reqCtx, "forbidden", err.Error())), nil
		}
		return nil, err
	}
	if s.offsiteBackups == nil {
		return generated.ListOffsiteBackups200JSONResponse{
			Status: generated.OffsiteBackupStatus{
				Enabled:        false,
				RetentionCount: 14,
				Encrypted:      false,
			},
			Objects: []generated.OffsiteBackupObject{},
		}, nil
	}
	st := s.offsiteBackups.Status()
	objs, err := s.offsiteBackups.List(reqCtx)
	if err != nil {
		return nil, err
	}
	out := make([]generated.OffsiteBackupObject, 0, len(objs))
	for _, o := range objs {
		out = append(out, generated.OffsiteBackupObject{
			Key:          o.Key,
			SizeBytes:    o.SizeBytes,
			LastModified: o.LastModified,
			Etag:         strPtrOrNil(o.ETag),
		})
	}
	var prevKeysCount *int
	if st.PreviousKeysCount > 0 || st.Encrypted {
		v := st.PreviousKeysCount
		prevKeysCount = &v
	}
	return generated.ListOffsiteBackups200JSONResponse{
		Status: generated.OffsiteBackupStatus{
			Enabled:           st.Enabled,
			Provider:          strPtrOrNil(st.Provider),
			Bucket:            strPtrOrNil(st.Bucket),
			Prefix:            strPtrOrNil(st.Prefix),
			Schedule:          strPtrOrNil(st.Schedule),
			RetentionCount:    st.RetentionCount,
			Encrypted:         st.Encrypted,
			KeyID:             strPtrOrNil(st.KeyID),
			PreviousKeysCount: prevKeysCount,
			LastRunAt:         st.LastRunAt,
			LastSuccessAt:     st.LastSuccessAt,
			LastError:         strPtrOrNil(st.LastError),
			LastUploadedKey:   strPtrOrNil(st.LastUploadedKey),
		},
		Objects: out,
	}, nil
}

// PushOffsiteBackup creates an encrypted SQLite backup, uploads it offsite, and prunes old archives.
func (s *Server) PushOffsiteBackup(ctx context.Context, _ generated.PushOffsiteBackupRequestObject) (generated.PushOffsiteBackupResponseObject, error) {
	extendWriteDeadline(ctx, slowAdminWriteDeadline)
	reqCtx := requestContext(ctx)
	actor, err := s.authorizeGlobal(ctx, auth.CapUsersManage)
	if err != nil {
		if isErr(err, domain.ErrForbidden) {
			return generated.PushOffsiteBackup403JSONResponse(buildErrorResponse(reqCtx, "forbidden", err.Error())), nil
		}
		return nil, err
	}
	if s.offsiteBackups == nil || !s.offsiteBackups.Enabled() {
		return generated.PushOffsiteBackup400JSONResponse(buildErrorResponse(reqCtx, "offsite_not_configured", "offsite backup provider is not configured")), nil
	}
	s.backupMu.Lock()
	defer s.backupMu.Unlock()

	res, err := s.offsiteBackups.Push(reqCtx)
	if err != nil {
		if isErr(err, domain.ErrInvalidPolicy) {
			httpresponse.RecordRejection(reqCtx, "invalid_policy", err)
			return generated.PushOffsiteBackup400JSONResponse(buildErrorResponse(reqCtx, "invalid_policy", err.Error())), nil
		}
		return nil, err
	}
	s.recordSecurityAudit(ctx, actor, domain.SecurityAuditLog{
		Category:   domain.AuditCategorySystem,
		Action:     domain.AuditActionOffsiteBackupPushed,
		TargetType: "offsite_backup",
		TargetID:   res.Key,
		Summary:    fmt.Sprintf("Pushed encrypted offsite backup %s to %s (%d bytes, pruned %d)", res.Key, res.Provider, res.SizeBytes, res.PrunedCount),
		SummaryKey: "audit_summary.offsite_backup_pushed",
		SummaryParams: map[string]string{
			"key":      res.Key,
			"provider": res.Provider,
			"size":     fmt.Sprintf("%d", res.SizeBytes),
		},
		MetadataJSON: auth.MarshalAuditMetadata(map[string]any{
			"key":          res.Key,
			"provider":     res.Provider,
			"size_bytes":   res.SizeBytes,
			"plain_bytes":  res.PlainBytes,
			"pruned_count": res.PrunedCount,
			"encrypted":    res.Encrypted,
		}),
	})
	return generated.PushOffsiteBackup200JSONResponse{
		Key:         res.Key,
		SizeBytes:   res.SizeBytes,
		PlainBytes:  res.PlainBytes,
		PrunedCount: res.PrunedCount,
		UploadedAt:  res.UploadedAt,
		Provider:    res.Provider,
		Encrypted:   res.Encrypted,
	}, nil
}

// RestoreOffsiteBackup downloads, decrypts, verifies via PRAGMA quick_check, and optionally restores an offsite backup.
func (s *Server) RestoreOffsiteBackup(ctx context.Context, request generated.RestoreOffsiteBackupRequestObject) (generated.RestoreOffsiteBackupResponseObject, error) {
	extendWriteDeadline(ctx, slowAdminWriteDeadline)
	reqCtx := requestContext(ctx)
	actor, err := s.authorizeGlobal(ctx, auth.CapUsersManage)
	if err != nil {
		if isErr(err, domain.ErrForbidden) {
			return generated.RestoreOffsiteBackup403JSONResponse(buildErrorResponse(reqCtx, "forbidden", err.Error())), nil
		}
		return nil, err
	}
	if request.Body == nil || strings.TrimSpace(request.Body.Key) == "" {
		return generated.RestoreOffsiteBackup400JSONResponse(buildErrorResponse(reqCtx, "invalid_request", "backup key is required")), nil
	}
	if s.offsiteBackups == nil || !s.offsiteBackups.Enabled() {
		return generated.RestoreOffsiteBackup400JSONResponse(buildErrorResponse(reqCtx, "offsite_not_configured", "offsite backup provider is not configured")), nil
	}
	s.backupMu.Lock()
	defer s.backupMu.Unlock()

	verifyOnly := true
	if request.Body.VerifyOnly != nil {
		verifyOnly = *request.Body.VerifyOnly
	}
	targetPath := ""
	if request.Body.TargetPath != nil {
		targetPath = strings.TrimSpace(*request.Body.TargetPath)
	}
	res, err := s.offsiteBackups.Restore(reqCtx, request.Body.Key, verifyOnly, targetPath)
	if err != nil {
		if isErr(err, domain.ErrInvalidPolicy) {
			httpresponse.RecordRejection(reqCtx, "invalid_policy", err)
			return generated.RestoreOffsiteBackup400JSONResponse(buildErrorResponse(reqCtx, "invalid_policy", err.Error())), nil
		}
		return nil, err
	}
	s.recordSecurityAudit(ctx, actor, domain.SecurityAuditLog{
		Category:   domain.AuditCategorySystem,
		Action:     domain.AuditActionOffsiteBackupRestored,
		TargetType: "offsite_backup",
		TargetID:   res.Key,
		Summary:    fmt.Sprintf("Verified offsite backup %s (verify_only=%v, quick_check=%s)", res.Key, res.VerifiedOnly, res.QuickCheck),
		SummaryKey: "audit_summary.offsite_backup_restored",
		SummaryParams: map[string]string{
			"key":         res.Key,
			"verify_only": fmt.Sprintf("%t", res.VerifiedOnly),
			"quick_check": res.QuickCheck,
		},
		MetadataJSON: auth.MarshalAuditMetadata(map[string]any{
			"key":                res.Key,
			"verified_only":      res.VerifiedOnly,
			"quick_check":        res.QuickCheck,
			"plain_bytes":        res.PlainBytes,
			"restored_to":        res.RestoredTo,
			"safety_backup_path": res.SafetyBackupPath,
		}),
	})
	return generated.RestoreOffsiteBackup200JSONResponse{
		Key:              res.Key,
		VerifiedOnly:     res.VerifiedOnly,
		QuickCheck:       res.QuickCheck,
		PlainBytes:       res.PlainBytes,
		RestoredTo:       strPtrOrNil(res.RestoredTo),
		SafetyBackupPath: strPtrOrNil(res.SafetyBackupPath),
		CompletedAt:      res.CompletedAt,
	}, nil
}

// RotateOffsiteBackupKeys re-encrypts existing offsite MRBK archives from fallback keys onto the primary encryption key.
func (s *Server) RotateOffsiteBackupKeys(ctx context.Context, request generated.RotateOffsiteBackupKeysRequestObject) (generated.RotateOffsiteBackupKeysResponseObject, error) {
	extendWriteDeadline(ctx, slowAdminWriteDeadline)
	reqCtx := requestContext(ctx)
	actor, err := s.authorizeGlobal(ctx, auth.CapUsersManage)
	if err != nil {
		if isErr(err, domain.ErrForbidden) {
			return generated.RotateOffsiteBackupKeys403JSONResponse(buildErrorResponse(reqCtx, "forbidden", err.Error())), nil
		}
		return nil, err
	}
	if s.offsiteBackups == nil || !s.offsiteBackups.Enabled() {
		return generated.RotateOffsiteBackupKeys400JSONResponse(buildErrorResponse(reqCtx, "offsite_not_configured", "offsite backup provider is not configured")), nil
	}
	dryRun := false
	if request.Body != nil && request.Body.DryRun != nil {
		dryRun = *request.Body.DryRun
	}
	s.backupMu.Lock()
	defer s.backupMu.Unlock()

	res, err := s.offsiteBackups.RotateKeys(reqCtx, dryRun)
	if err != nil {
		if isErr(err, domain.ErrInvalidPolicy) {
			httpresponse.RecordRejection(reqCtx, "invalid_policy", err)
			return generated.RotateOffsiteBackupKeys400JSONResponse(buildErrorResponse(reqCtx, "invalid_policy", err.Error())), nil
		}
		return nil, err
	}
	s.recordSecurityAudit(ctx, actor, domain.SecurityAuditLog{
		Category:   domain.AuditCategorySystem,
		Action:     domain.AuditActionOffsiteBackupKeysRotated,
		TargetType: "offsite_backup",
		TargetID:   res.KeyID,
		Summary:    fmt.Sprintf("Rotated offsite backup keys (dry_run=%v, key_id=%s, scanned=%d, rotated=%d, current=%d, failed=%d)", res.DryRun, res.KeyID, res.Scanned, res.Rotated, res.AlreadyCurrent, res.Failed),
		SummaryKey: "audit_summary.offsite_backup_keys_rotated",
		SummaryParams: map[string]string{
			"dry_run": fmt.Sprintf("%t", res.DryRun),
			"key_id":  res.KeyID,
			"rotated": fmt.Sprintf("%d", res.Rotated),
			"scanned": fmt.Sprintf("%d", res.Scanned),
		},
		MetadataJSON: auth.MarshalAuditMetadata(map[string]any{
			"dry_run":         res.DryRun,
			"key_id":          res.KeyID,
			"scanned":         res.Scanned,
			"rotated":         res.Rotated,
			"already_current": res.AlreadyCurrent,
			"failed":          res.Failed,
		}),
	})
	var failedKeys *[]string
	if len(res.FailedKeys) > 0 {
		cp := append([]string(nil), res.FailedKeys...)
		failedKeys = &cp
	}
	return generated.RotateOffsiteBackupKeys200JSONResponse{
		DryRun:         res.DryRun,
		KeyID:          res.KeyID,
		Scanned:        res.Scanned,
		Rotated:        res.Rotated,
		AlreadyCurrent: res.AlreadyCurrent,
		Failed:         res.Failed,
		FailedKeys:     failedKeys,
		CompletedAt:    res.CompletedAt,
	}, nil
}
