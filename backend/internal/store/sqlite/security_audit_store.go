package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
)

// AppendSecurityAudit inserts a new append-only security/admin audit record.
func (s *Store) AppendSecurityAudit(ctx context.Context, entry domain.SecurityAuditLog) error {
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	if strings.TrimSpace(entry.ID) == "" {
		newID, err := businessid.New()
		if err != nil {
			return err
		}
		entry.ID = newID
	}
	if entry.Result == "" {
		entry.Result = domain.AuditResultSuccess
	}
	if entry.ActorType == "" {
		if strings.TrimSpace(entry.ActorName) == "" {
			entry.ActorType = domain.AuditActorSystem
		} else {
			entry.ActorType = domain.AuditActorUser
		}
	}
	if strings.TrimSpace(entry.MetadataJSON) == "" {
		entry.MetadataJSON = "{}"
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO security_audit_logs (
			id, category, action, result,
			actor_type, actor_id, actor_name,
			target_type, target_id,
			ip_address, request_id,
			summary, summary_key, summary_params_json, metadata_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.ID,
		string(entry.Category),
		string(entry.Action),
		string(entry.Result),
		string(entry.ActorType),
		entry.ActorID,
		entry.ActorName,
		entry.TargetType,
		entry.TargetID,
		entry.IPAddress,
		entry.RequestID,
		entry.Summary,
		entry.SummaryKey,
		domain.EncodeMessageParamsJSON(entry.SummaryParams),
		entry.MetadataJSON,
		formatTime(entry.CreatedAt),
	)
	return err
}

const securityAuditsSelectCols = `
	id, category, action, result,
	actor_type, actor_id, actor_name,
	target_type, target_id,
	ip_address, request_id,
	summary, summary_key, summary_params_json, metadata_json, created_at`

const securityAuditsWhereSQL = `
	WHERE (? = '' OR category = ?)
	  AND (? = '' OR action = ?)
	  AND (? = '' OR result = ?)
	  AND (? = '' OR actor_name COLLATE NOCASE = ?)
	  AND (? = '' OR target_type = ?)
	  AND (? = '' OR target_id = ?)
	  AND (? = '' OR (
	        instr(lower(summary), lower(?)) > 0
	        OR instr(lower(actor_name), lower(?)) > 0
	        OR instr(lower(target_id), lower(?)) > 0
	        OR instr(lower(action), lower(?)) > 0
	        OR instr(lower(request_id), lower(?)) > 0
	        OR instr(lower(ip_address), lower(?)) > 0
	  ))
	  AND (? = '' OR created_at >= ?)
	  AND (? = '' OR created_at <= ?)`

func securityAuditFilterArgs(filter domain.SecurityAuditFilter) []any {
	cat := strings.TrimSpace(filter.Category)
	act := strings.TrimSpace(filter.Action)
	res := strings.TrimSpace(filter.Result)
	actor := strings.TrimSpace(filter.Actor)
	targetType := strings.TrimSpace(filter.TargetType)
	targetID := strings.TrimSpace(filter.TargetID)
	q := strings.TrimSpace(filter.Query)
	sinceStr := ""
	if filter.Since != nil && !filter.Since.IsZero() {
		sinceStr = formatTime(filter.Since.UTC())
	}
	untilStr := ""
	if filter.Until != nil && !filter.Until.IsZero() {
		untilStr = formatTime(filter.Until.UTC())
	}
	return []any{
		cat, cat,
		act, act,
		res, res,
		actor, actor,
		targetType, targetType,
		targetID, targetID,
		q, q, q, q, q, q, q,
		sinceStr, sinceStr,
		untilStr, untilStr,
	}
}

// ListSecurityAudits returns paginated security/admin audit records matching filter with optional allowlisted sorting.
func (s *Store) ListSecurityAudits(ctx context.Context, filter domain.SecurityAuditFilter) ([]domain.SecurityAuditLog, int, error) {
	args := securityAuditFilterArgs(filter)

	var total int
	if err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM security_audit_logs `+securityAuditsWhereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	rows, err := s.querySecurityAuditsPage(ctx, args, filter)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	items, err := scanSecurityAudits(rows)
	return items, total, err
}

func (s *Store) querySecurityAuditsPage(ctx context.Context, baseArgs []any, filter domain.SecurityAuditFilter) (*sql.Rows, error) {
	fetchLimit := normalizePageLimit(filter.Limit, 50, 200, filter.FetchExtra)
	sortKey := domain.SecurityAuditSortKey(filter.SortBy, filter.SortDir)
	if filter.CursorCreatedAt != "" && filter.CursorID != "" && sortKey == "time:desc" {
		cursorTS := normalizeCursorTime(filter.CursorCreatedAt)
		pageArgs := append(append([]any(nil), baseArgs...), cursorTS, cursorTS, filter.CursorID, fetchLimit)
		return s.readDB.QueryContext(ctx, `
			SELECT `+securityAuditsSelectCols+`
			FROM security_audit_logs `+securityAuditsWhereSQL+`
			  AND (created_at < ? OR (created_at = ? AND id < ?))
			ORDER BY created_at DESC, id DESC
			LIMIT ?`, pageArgs...)
	}

	orderBy := "created_at DESC, id DESC"
	switch sortKey {
	case "time:asc":
		orderBy = "created_at ASC, id DESC"
	case "category:asc":
		orderBy = "lower(category) ASC, id DESC"
	case "category:desc":
		orderBy = "lower(category) DESC, id DESC"
	case "action:asc":
		orderBy = "lower(action) ASC, id DESC"
	case "action:desc":
		orderBy = "lower(action) DESC, id DESC"
	case "outcome:asc":
		orderBy = "lower(result) ASC, id DESC"
	case "outcome:desc":
		orderBy = "lower(result) DESC, id DESC"
	case "actor:asc":
		orderBy = "lower(COALESCE(NULLIF(actor_name, ''), actor_type)) ASC, id DESC"
	case "actor:desc":
		orderBy = "lower(COALESCE(NULLIF(actor_name, ''), actor_type)) DESC, id DESC"
	case "target:asc":
		orderBy = "lower(target_type) ASC, lower(target_id) ASC, id DESC"
	case "target:desc":
		orderBy = "lower(target_type) DESC, lower(target_id) DESC, id DESC"
	}
	queryArgs := append(append([]any(nil), baseArgs...), fetchLimit, max(filter.Offset, 0))
	//nolint:gosec // G202: ORDER BY selected strictly from static allowlist switch
	return s.readDB.QueryContext(ctx, `
		SELECT `+securityAuditsSelectCols+`
		FROM security_audit_logs `+securityAuditsWhereSQL+`
		ORDER BY `+orderBy+`
		LIMIT ? OFFSET ?`, queryArgs...)
}

func scanSecurityAudits(rows *sql.Rows) ([]domain.SecurityAuditLog, error) {
	items := make([]domain.SecurityAuditLog, 0)
	for rows.Next() {
		var rec domain.SecurityAuditLog
		var category, action, result, actorType, paramsRaw, createdAt string
		if err := rows.Scan(
			&rec.ID,
			&category,
			&action,
			&result,
			&actorType,
			&rec.ActorID,
			&rec.ActorName,
			&rec.TargetType,
			&rec.TargetID,
			&rec.IPAddress,
			&rec.RequestID,
			&rec.Summary,
			&rec.SummaryKey,
			&paramsRaw,
			&rec.MetadataJSON,
			&createdAt,
		); err != nil {
			return nil, err
		}
		rec.SummaryParams = domain.DecodeMessageParamsJSON(paramsRaw)
		rec.Category = domain.SecurityAuditCategory(category)
		rec.Action = domain.SecurityAuditAction(action)
		rec.Result = domain.SecurityAuditResult(result)
		rec.ActorType = domain.SecurityAuditActorType(actorType)
		rec.CreatedAt = parseTime(createdAt)
		items = append(items, rec)
	}
	return items, rows.Err()
}

// PruneSecurityAudits deletes security audit records older than before according to retention policy.
func (s *Store) PruneSecurityAudits(ctx context.Context, before time.Time) error {
	_, err := s.writeDB.ExecContext(ctx, `DELETE FROM security_audit_logs WHERE created_at < ?`, formatTime(before.UTC()))
	return err
}

// CountEjectedByCategory aggregates ejected queue items by root-cause category using SQL GROUP BY.
func (s *Store) CountEjectedByCategory(ctx context.Context) (map[domain.EjectCategory]int, error) {
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT eject_category, CASE WHEN eject_category = '' THEN last_error ELSE '' END, COUNT(1)
		FROM queue_items
		WHERE state = 'EJECTED'
		GROUP BY eject_category, CASE WHEN eject_category = '' THEN last_error ELSE '' END`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	counts := make(map[domain.EjectCategory]int)
	for rows.Next() {
		var rawCat, lastErr string
		var cnt int
		if err := rows.Scan(&rawCat, &lastErr, &cnt); err != nil {
			return nil, err
		}
		cat := domain.EjectCategory(rawCat)
		if cat == "" {
			cat = domain.ClassifyEjectReason(lastErr)
		}
		counts[cat] += cnt
	}
	return counts, rows.Err()
}
