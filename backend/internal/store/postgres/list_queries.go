package postgres

import (
	"context"
	"database/sql"
	"strings"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

const pgDurationExpr = `CASE WHEN completed_at = '' OR enqueued_at = '' OR completed_at::timestamptz < enqueued_at::timestamptz THEN NULL ELSE EXTRACT(EPOCH FROM (completed_at::timestamptz - enqueued_at::timestamptz)) END`

func (s *Store) queryEventsPage(
	ctx context.Context,
	repo string,
	repoExact bool,
	sinceStr, untilStr string,
	unrestricted bool,
	scopeJSON string,
	filter store.EventFilter,
) (*sql.Rows, error) {
	fetchLimit := normalizePageLimit(filter.Limit, 50, 200, filter.FetchExtra)
	sortKey := domain.EventSortKey(filter.SortBy, filter.SortDir)
	if filter.CursorCreatedAt != "" && filter.CursorID != "" && sortKey == "time:desc" {
		cursorTS := normalizeCursorTime(filter.CursorCreatedAt)
		return s.db.QueryContext(ctx, `
			SELECT `+auditEventCols+`
			FROM audit_events `+auditEventsFilterWhereSQL+`
			  AND (created_at < $9 OR (created_at = $9 AND id < $10))
			ORDER BY created_at DESC, id DESC
			LIMIT $11`,
			repo, repoExact, filter.PRNumber, strings.TrimSpace(filter.Kind),
			sinceStr, untilStr, unrestricted, scopeJSON,
			cursorTS, filter.CursorID, fetchLimit,
		)
	}

	orderBy := "created_at DESC, id DESC"
	switch sortKey {
	case "time:asc":
		orderBy = "created_at ASC, id DESC"
	case "repo:asc":
		orderBy = "lower(repo_full_name) ASC, id DESC"
	case "repo:desc":
		orderBy = "lower(repo_full_name) DESC, id DESC"
	case "kind:asc":
		orderBy = "lower(kind) ASC, id DESC"
	case "kind:desc":
		orderBy = "lower(kind) DESC, id DESC"
	case "actor:asc":
		orderBy = "lower(actor) ASC, id DESC"
	case "actor:desc":
		orderBy = "lower(actor) DESC, id DESC"
	}
	//nolint:gosec // G202: ORDER BY selected strictly from static allowlist switch
	return s.db.QueryContext(ctx, `
		SELECT `+auditEventCols+`
		FROM audit_events `+auditEventsFilterWhereSQL+`
		ORDER BY `+orderBy+`
		LIMIT $9 OFFSET $10`,
		repo, repoExact, filter.PRNumber, strings.TrimSpace(filter.Kind),
		sinceStr, untilStr, unrestricted, scopeJSON,
		fetchLimit, max(filter.Offset, 0),
	)
}

func (s *Store) querySecurityAuditsPage(
	ctx context.Context,
	cat, act, res, actor, targetType, targetID, q, sinceStr, untilStr string,
	filter domain.SecurityAuditFilter,
) (*sql.Rows, error) {
	fetchLimit := normalizePageLimit(filter.Limit, 50, 200, filter.FetchExtra)
	sortKey := domain.SecurityAuditSortKey(filter.SortBy, filter.SortDir)
	if filter.CursorCreatedAt != "" && filter.CursorID != "" && sortKey == "time:desc" {
		cursorTS := normalizeCursorTime(filter.CursorCreatedAt)
		return s.db.QueryContext(ctx, `
			SELECT `+securityAuditCols+`
			FROM security_audit_logs `+securityAuditsFilterWhereSQL+`
			  AND (created_at < $10 OR (created_at = $10 AND id < $11))
			ORDER BY created_at DESC, id DESC
			LIMIT $12`,
			cat, act, res, actor, targetType, targetID, q, sinceStr, untilStr,
			cursorTS, filter.CursorID, fetchLimit,
		)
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
	//nolint:gosec // G202: ORDER BY selected strictly from static allowlist switch
	return s.db.QueryContext(ctx, `
		SELECT `+securityAuditCols+`
		FROM security_audit_logs `+securityAuditsFilterWhereSQL+`
		ORDER BY `+orderBy+`
		LIMIT $10 OFFSET $11`,
		cat, act, res, actor, targetType, targetID, q, sinceStr, untilStr,
		fetchLimit, max(filter.Offset, 0),
	)
}

func (s *Store) queryTerminalQueueItemsPage(
	ctx context.Context,
	repo, state, ejectCategory string,
	unrestricted bool,
	scopeJSON string,
	filter store.HistoryFilter,
) (*sql.Rows, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	offset := max(filter.Offset, 0)

	orderBy := "COALESCE(NULLIF(completed_at, ''), updated_at) DESC, id DESC"
	switch domain.HistorySortKey(filter.SortBy, filter.SortDir) {
	case "completed:asc":
		orderBy = "COALESCE(NULLIF(completed_at, ''), updated_at) ASC, id DESC"
	case "pr:asc":
		orderBy = "pr_number ASC, id DESC"
	case "pr:desc":
		orderBy = "pr_number DESC, id DESC"
	case "state:asc":
		orderBy = "state ASC, id DESC"
	case "state:desc":
		orderBy = "state DESC, id DESC"
	case "duration:asc":
		orderBy = pgDurationExpr + " ASC NULLS LAST, id DESC"
	case "duration:desc":
		orderBy = pgDurationExpr + " DESC NULLS LAST, id DESC"
	}
	//nolint:gosec // G202: ORDER BY selected strictly from static allowlist switch
	return s.db.QueryContext(ctx, `
		SELECT `+queueItemCols+`
		FROM queue_items `+terminalHistoryWhereSQL+`
		ORDER BY `+orderBy+`
		LIMIT $6 OFFSET $7`,
		repo, state, ejectCategory, unrestricted, scopeJSON, limit, offset,
	)
}
