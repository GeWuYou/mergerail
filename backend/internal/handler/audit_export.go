package handler

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/api/generated"
	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/pagination"
	"github.com/GeWuYou/mergerail/internal/store"
)

const (
	auditExportBatchSize     = 500
	auditExportBatchDeadline = 30 * time.Second
)

// sanitizeCSVCell neutralizes spreadsheet formula injection (CSV injection)
// by prefixing a single quote when a cell begins with =, +, -, @, tab, or CR.
func sanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	default:
		return s
	}
}

type streamingAuditExportResponse struct {
	ctx      context.Context
	store    store.Store
	filter   domain.SecurityAuditFilter
	format   string // "jsonl" | "csv"
	filename string
}

func (r streamingAuditExportResponse) VisitExportSecurityAuditLogsResponse(w http.ResponseWriter) error {
	// Clear http.Server.WriteTimeout for potentially large SIEM exports and refresh per-batch deadlines.
	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	if r.format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, r.filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	if r.format == "csv" {
		return r.streamCSV(w, rc, flusher)
	}
	return r.streamJSONL(w, rc, flusher)
}

func (r streamingAuditExportResponse) streamJSONL(w http.ResponseWriter, rc *http.ResponseController, flusher http.Flusher) error {
	enc := json.NewEncoder(w)
	filter := r.filter
	filter.Limit = auditExportBatchSize
	filter.Offset = 0
	filter.FetchExtra = true

	for {
		items, _, err := r.store.ListSecurityAudits(r.ctx, filter)
		if err != nil {
			return err
		}
		hasMore := len(items) > auditExportBatchSize
		if hasMore {
			items = items[:auditExportBatchSize]
		}
		_ = rc.SetWriteDeadline(time.Now().Add(auditExportBatchDeadline))
		for _, rec := range items {
			if err := enc.Encode(rec); err != nil {
				return err
			}
		}
		if flusher != nil {
			flusher.Flush()
		}
		if !hasMore || len(items) == 0 {
			return nil
		}
		last := items[len(items)-1]
		filter.CursorCreatedAt = pagination.FormatCursorTime(last.CreatedAt)
		filter.CursorID = last.ID
	}
}

func (r streamingAuditExportResponse) streamCSV(w http.ResponseWriter, rc *http.ResponseController, flusher http.Flusher) error {
	cw := csv.NewWriter(w)
	_ = rc.SetWriteDeadline(time.Now().Add(auditExportBatchDeadline))
	if err := cw.Write([]string{
		"id", "created_at", "category", "action", "result",
		"actor_type", "actor_id", "actor_name", "target_type", "target_id",
		"ip_address", "request_id", "summary", "metadata_json",
	}); err != nil {
		return err
	}
	filter := r.filter
	filter.Limit = auditExportBatchSize
	filter.Offset = 0
	filter.FetchExtra = true

	for {
		items, _, err := r.store.ListSecurityAudits(r.ctx, filter)
		if err != nil {
			return err
		}
		hasMore := len(items) > auditExportBatchSize
		if hasMore {
			items = items[:auditExportBatchSize]
		}
		_ = rc.SetWriteDeadline(time.Now().Add(auditExportBatchDeadline))
		for _, rec := range items {
			if err := cw.Write([]string{
				sanitizeCSVCell(rec.ID),
				rec.CreatedAt.UTC().Format(time.RFC3339Nano),
				sanitizeCSVCell(string(rec.Category)),
				sanitizeCSVCell(string(rec.Action)),
				sanitizeCSVCell(string(rec.Result)),
				sanitizeCSVCell(string(rec.ActorType)),
				sanitizeCSVCell(rec.ActorID),
				sanitizeCSVCell(rec.ActorName),
				sanitizeCSVCell(rec.TargetType),
				sanitizeCSVCell(rec.TargetID),
				sanitizeCSVCell(rec.IPAddress),
				sanitizeCSVCell(rec.RequestID),
				sanitizeCSVCell(rec.Summary),
				sanitizeCSVCell(rec.MetadataJSON),
			}); err != nil {
				return err
			}
		}
		cw.Flush()
		if err := cw.Error(); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		if !hasMore || len(items) == 0 {
			return nil
		}
		last := items[len(items)-1]
		filter.CursorCreatedAt = pagination.FormatCursorTime(last.CreatedAt)
		filter.CursorID = last.ID
	}
}

// ExportSecurityAuditLogs streams filtered security & admin audit logs in SIEM-ready JSONL or CSV format.
func (s *Server) ExportSecurityAuditLogs(ctx context.Context, request generated.ExportSecurityAuditLogsRequestObject) (generated.ExportSecurityAuditLogsResponseObject, error) {
	actor, err := s.authorizeGlobal(ctx, auth.CapUsersManage)
	if err != nil {
		if isErr(err, domain.ErrForbidden) {
			return generated.ExportSecurityAuditLogs403JSONResponse(buildErrorResponse(requestContext(ctx), "forbidden", err.Error())), nil
		}
		return nil, err
	}
	reqCtx := requestContext(ctx)
	format := "jsonl"
	if request.Params.Format != nil && strings.TrimSpace(string(*request.Params.Format)) != "" {
		format = strings.ToLower(strings.TrimSpace(string(*request.Params.Format)))
	}
	if format != "jsonl" && format != "csv" {
		return generated.ExportSecurityAuditLogs400JSONResponse(buildErrorResponse(reqCtx, "invalid_request", "format must be jsonl or csv")), nil
	}

	filter := domain.SecurityAuditFilter{
		Limit:      auditExportBatchSize,
		FetchExtra: true,
	}
	if request.Params.Category != nil {
		filter.Category = strings.TrimSpace(string(*request.Params.Category))
	}
	if request.Params.Action != nil {
		filter.Action = strings.TrimSpace(*request.Params.Action)
	}
	if request.Params.Result != nil {
		filter.Result = strings.TrimSpace(string(*request.Params.Result))
	}
	if request.Params.Actor != nil {
		filter.Actor = strings.TrimSpace(*request.Params.Actor)
	}
	if request.Params.Q != nil {
		filter.Query = strings.TrimSpace(*request.Params.Q)
	}
	if request.Params.Since != nil {
		t := request.Params.Since.UTC()
		filter.Since = &t
	}
	if request.Params.Until != nil {
		t := request.Params.Until.UTC()
		filter.Until = &t
	}

	stamp := time.Now().UTC().Format("20060102-150405")
	filename := fmt.Sprintf("mergerail-audit-%s.%s", stamp, format)
	s.recordSecurityAudit(ctx, actor, domain.SecurityAuditLog{
		Category:   domain.AuditCategorySystem,
		Action:     domain.AuditActionSecurityAuditExported,
		TargetType: "audit_logs",
		TargetID:   filename,
		Summary:    fmt.Sprintf("Exported security audit logs as %s (%s)", strings.ToUpper(format), filename),
		SummaryKey: "audit_summary.security_audit_exported",
		SummaryParams: map[string]string{
			"format":   format,
			"filename": filename,
		},
		MetadataJSON: auth.MarshalAuditMetadata(map[string]any{
			"format":   format,
			"category": filter.Category,
			"action":   filter.Action,
			"result":   filter.Result,
		}),
	})

	return streamingAuditExportResponse{
		ctx:      reqCtx,
		store:    s.store,
		filter:   filter,
		format:   format,
		filename: filename,
	}, nil
}
