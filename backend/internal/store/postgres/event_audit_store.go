package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

const auditEventCols = `id, repo_full_name, pr_number, kind, from_state, to_state, head_sha, actor, message, message_key, message_params_json, details_json, created_at`

const securityAuditCols = `id, category, action, result, actor_type, actor_id, actor_name, target_type, target_id, ip_address, request_id, summary, summary_key, summary_params_json, metadata_json, created_at`

const auditEventsFilterWhereSQL = `
	WHERE ($1 = '' OR ($2 AND lower(repo_full_name) = lower($1)) OR (NOT $2 AND strpos(lower(repo_full_name), lower($1)) > 0))
	  AND ($3 = 0 OR pr_number = $3)
	  AND ($4 = '' OR kind = $4)
	  AND ($5 = '' OR created_at >= $5)
	  AND ($6 = '' OR created_at <= $6)
	  AND ($7 OR EXISTS (
	        SELECT 1 FROM jsonb_array_elements_text($8::jsonb) AS pat
	        WHERE repo_full_name != '' AND lower(repo_full_name) ~ pat
	  ))`

const securityAuditsFilterWhereSQL = `
	WHERE ($1 = '' OR category = $1)
	  AND ($2 = '' OR action = $2)
	  AND ($3 = '' OR result = $3)
	  AND ($4 = '' OR lower(actor_name) = lower($4))
	  AND ($5 = '' OR target_type = $5)
	  AND ($6 = '' OR target_id = $6)
	  AND ($7 = '' OR (
	        strpos(lower(summary), lower($7)) > 0
	        OR strpos(lower(actor_name), lower($7)) > 0
	        OR strpos(lower(target_id), lower($7)) > 0
	        OR strpos(lower(action), lower($7)) > 0
	        OR strpos(lower(request_id), lower($7)) > 0
	        OR strpos(lower(ip_address), lower($7)) > 0
	  ))
	  AND ($8 = '' OR created_at >= $8)
	  AND ($9 = '' OR created_at <= $9)`

func normalizePageLimit(limit, def, maxLimit int, fetchExtra bool) int {
	if limit <= 0 || limit > maxLimit {
		limit = def
	}
	if fetchExtra {
		limit++
	}
	return limit
}

// AppendEvent inserts one immutable queue state transition event.
func (s *Store) AppendEvent(ctx context.Context, ev domain.AuditEvent) error {
	if strings.TrimSpace(ev.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return err
		}
		ev.ID = id
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	if strings.TrimSpace(ev.DetailsJSON) == "" {
		ev.DetailsJSON = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_events (`+auditEventCols+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
		ev.ID, ev.RepoFullName, ev.PRNumber, ev.Kind, ev.FromState, ev.ToState, ev.HeadSHA, ev.Actor,
		ev.Message, ev.MessageKey, marshalJSONString(ev.MessageParams, "{}"), ev.DetailsJSON, formatTime(ev.CreatedAt))
	return err
}

func scanAuditEvent(scanner interface{ Scan(...any) error }) (domain.AuditEvent, error) {
	var ev domain.AuditEvent
	var paramsRaw, createdStr string
	err := scanner.Scan(
		&ev.ID, &ev.RepoFullName, &ev.PRNumber, &ev.Kind, &ev.FromState, &ev.ToState, &ev.HeadSHA,
		&ev.Actor, &ev.Message, &ev.MessageKey, &paramsRaw, &ev.DetailsJSON, &createdStr,
	)
	if err != nil {
		return domain.AuditEvent{}, err
	}
	ev.MessageParams = unmarshalStringMap(paramsRaw)
	ev.CreatedAt = parseTime(createdStr)
	return ev, nil
}

// ListEvents returns filtered, paginated queue events using SQL COUNT(1), WHERE pushdown,
// and keyset (created_at, id) or LIMIT/OFFSET pagination.
func (s *Store) ListEvents(ctx context.Context, filter store.EventFilter) ([]domain.AuditEvent, int, error) {
	repo := strings.TrimSpace(filter.RepoFullName)
	repoExact := strings.Contains(repo, "/")
	sinceStr := formatOptionalTimePtr(filter.Since)
	untilStr := formatOptionalTimePtr(filter.Until)
	unrestricted, scopeJSON := encodeAllowedReposPGParam(filter.AllowedRepos)

	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM audit_events `+auditEventsFilterWhereSQL,
		repo, repoExact, filter.PRNumber, strings.TrimSpace(filter.Kind),
		sinceStr, untilStr, unrestricted, scopeJSON,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	fetchLimit := normalizePageLimit(filter.Limit, 50, 200, filter.FetchExtra)
	var rows *sql.Rows
	var err error
	if filter.CursorCreatedAt != "" && filter.CursorID != "" {
		cursorTS := normalizeCursorTime(filter.CursorCreatedAt)
		rows, err = s.db.QueryContext(ctx, `
			SELECT `+auditEventCols+`
			FROM audit_events `+auditEventsFilterWhereSQL+`
			  AND (created_at < $9 OR (created_at = $9 AND id < $10))
			ORDER BY created_at DESC, id DESC
			LIMIT $11`,
			repo, repoExact, filter.PRNumber, strings.TrimSpace(filter.Kind),
			sinceStr, untilStr, unrestricted, scopeJSON,
			cursorTS, filter.CursorID, fetchLimit,
		)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT `+auditEventCols+`
			FROM audit_events `+auditEventsFilterWhereSQL+`
			ORDER BY created_at DESC, id DESC
			LIMIT $9 OFFSET $10`,
			repo, repoExact, filter.PRNumber, strings.TrimSpace(filter.Kind),
			sinceStr, untilStr, unrestricted, scopeJSON,
			fetchLimit, max(filter.Offset, 0),
		)
	}
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.AuditEvent, 0)
	for rows.Next() {
		ev, scanErr := scanAuditEvent(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, ev)
	}
	return out, total, rows.Err()
}

// ListAnalyticsEvents returns queue events for analytics aggregation.
func (s *Store) ListAnalyticsEvents(ctx context.Context, since *time.Time, repoFullName string) ([]domain.AuditEvent, error) {
	return s.ListAnalyticsEventsScoped(ctx, since, repoFullName, nil)
}

// ListAnalyticsEventsScoped returns queue events since timestamp filtered by repo and allowedRepos in SQL.
func (s *Store) ListAnalyticsEventsScoped(ctx context.Context, since *time.Time, repoFullName string, allowedRepos []string) ([]domain.AuditEvent, error) {
	sinceStr := formatOptionalTimePtr(since)
	repo := strings.TrimSpace(repoFullName)
	unrestricted, scopeJSON := encodeAllowedReposPGParam(allowedRepos)
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+auditEventCols+`
		FROM audit_events
		WHERE ($1 = '' OR created_at >= $1)
		  AND ($2 = '' OR lower(repo_full_name) = lower($2))
		  AND ($3 OR EXISTS (
		        SELECT 1 FROM jsonb_array_elements_text($4::jsonb) AS pat
		        WHERE repo_full_name != '' AND lower(repo_full_name) ~ pat
		  ))
		ORDER BY created_at ASC, id ASC`, sinceStr, repo, unrestricted, scopeJSON)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.AuditEvent, 0)
	for rows.Next() {
		ev, err := scanAuditEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// FirstEventTime returns the earliest queue event timestamp.
func (s *Store) FirstEventTime(ctx context.Context) (*time.Time, error) {
	return s.FirstEventTimeScoped(ctx, nil)
}

// FirstEventTimeScoped returns the earliest queue event timestamp within allowedRepos in SQL.
func (s *Store) FirstEventTimeScoped(ctx context.Context, allowedRepos []string) (*time.Time, error) {
	unrestricted, scopeJSON := encodeAllowedReposPGParam(allowedRepos)
	var raw sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT MIN(created_at)
		FROM audit_events
		WHERE ($1 OR EXISTS (
			SELECT 1 FROM jsonb_array_elements_text($2::jsonb) AS pat
			WHERE repo_full_name != '' AND lower(repo_full_name) ~ pat
		))`, unrestricted, scopeJSON).Scan(&raw)
	if err != nil || !raw.Valid || raw.String == "" {
		return nil, err
	}
	t := parseTime(raw.String)
	if t.IsZero() {
		return nil, nil
	}
	return &t, nil
}

// CountEventsSince counts queue events of kind created since timestamp.
func (s *Store) CountEventsSince(ctx context.Context, kind string, since time.Time) (int, error) {
	return s.CountEventsSinceScoped(ctx, kind, since, nil)
}

// CountEventsSinceScoped counts queue events of kind since timestamp scoped to allowedRepos in SQL.
func (s *Store) CountEventsSinceScoped(ctx context.Context, kind string, since time.Time, allowedRepos []string) (int, error) {
	unrestricted, scopeJSON := encodeAllowedReposPGParam(allowedRepos)
	var cnt int
	err := s.db.QueryRowContext(ctx, `
		SELECT COUNT(1)
		FROM audit_events
		WHERE kind = $1
		  AND created_at >= $2
		  AND ($3 OR EXISTS (
			SELECT 1 FROM jsonb_array_elements_text($4::jsonb) AS pat
			WHERE repo_full_name != '' AND lower(repo_full_name) ~ pat
		  ))`, kind, formatTime(since), unrestricted, scopeJSON).Scan(&cnt)
	return cnt, err
}

// CountAllEventsByKind counts all retained queue events grouped by kind.
func (s *Store) CountAllEventsByKind(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT kind, COUNT(1) FROM audit_events GROUP BY kind`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make(map[string]int)
	for rows.Next() {
		var kind string
		var cnt int
		if err := rows.Scan(&kind, &cnt); err != nil {
			return nil, err
		}
		out[kind] = cnt
	}
	return out, rows.Err()
}

// CountRepoEventsByKind counts retained queue events grouped by (repo_full_name, kind).
func (s *Store) CountRepoEventsByKind(ctx context.Context) ([]domain.RepoKindCount, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT repo_full_name, kind, COUNT(1)
		FROM audit_events
		WHERE kind IN ('merged', 'merge_reconciled', 'merged_externally', 'ejected', 'branch_updated', 'superseded_main_ci_cancelled', 'queued_pr_ci_cancelled', 'candidate_ci_cancelled', 'batch_merged')
		GROUP BY repo_full_name, kind
		ORDER BY repo_full_name ASC, kind ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.RepoKindCount, 0)
	for rows.Next() {
		var rc domain.RepoKindCount
		if err := rows.Scan(&rc.RepoFullName, &rc.Kind, &rc.Count); err != nil {
			return nil, err
		}
		out = append(out, rc)
	}
	return out, rows.Err()
}

// PruneAuditEvents deletes queue events older than before.
func (s *Store) PruneAuditEvents(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM audit_events WHERE created_at < $1`, formatTime(before))
	return err
}

// AppendSecurityAudit inserts an append-only security/admin audit log entry.
func (s *Store) AppendSecurityAudit(ctx context.Context, entry domain.SecurityAuditLog) error {
	if strings.TrimSpace(entry.ID) == "" {
		id, err := businessid.New()
		if err != nil {
			return err
		}
		entry.ID = id
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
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
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO security_audit_logs (`+securityAuditCols+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		entry.ID, string(entry.Category), string(entry.Action), string(entry.Result), string(entry.ActorType),
		entry.ActorID, entry.ActorName, entry.TargetType, entry.TargetID, entry.IPAddress, entry.RequestID,
		entry.Summary, entry.SummaryKey, marshalJSONString(entry.SummaryParams, "{}"), entry.MetadataJSON, formatTime(entry.CreatedAt))
	return err
}

// ListSecurityAudits returns filtered, paginated security audit log entries using SQL COUNT(1),
// WHERE pushdown, and keyset (created_at, id) or LIMIT/OFFSET pagination.
func (s *Store) ListSecurityAudits(ctx context.Context, filter domain.SecurityAuditFilter) ([]domain.SecurityAuditLog, int, error) {
	cat := strings.TrimSpace(filter.Category)
	act := strings.TrimSpace(filter.Action)
	res := strings.TrimSpace(filter.Result)
	actor := strings.TrimSpace(filter.Actor)
	targetType := strings.TrimSpace(filter.TargetType)
	targetID := strings.TrimSpace(filter.TargetID)
	q := strings.TrimSpace(filter.Query)
	sinceStr := formatOptionalTimePtr(filter.Since)
	untilStr := formatOptionalTimePtr(filter.Until)

	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM security_audit_logs `+securityAuditsFilterWhereSQL,
		cat, act, res, actor, targetType, targetID, q, sinceStr, untilStr,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	fetchLimit := normalizePageLimit(filter.Limit, 50, 200, filter.FetchExtra)
	var rows *sql.Rows
	var err error
	if filter.CursorCreatedAt != "" && filter.CursorID != "" {
		cursorTS := normalizeCursorTime(filter.CursorCreatedAt)
		rows, err = s.db.QueryContext(ctx, `
			SELECT `+securityAuditCols+`
			FROM security_audit_logs `+securityAuditsFilterWhereSQL+`
			  AND (created_at < $10 OR (created_at = $10 AND id < $11))
			ORDER BY created_at DESC, id DESC
			LIMIT $12`,
			cat, act, res, actor, targetType, targetID, q, sinceStr, untilStr,
			cursorTS, filter.CursorID, fetchLimit,
		)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT `+securityAuditCols+`
			FROM security_audit_logs `+securityAuditsFilterWhereSQL+`
			ORDER BY created_at DESC, id DESC
			LIMIT $10 OFFSET $11`,
			cat, act, res, actor, targetType, targetID, q, sinceStr, untilStr,
			fetchLimit, max(filter.Offset, 0),
		)
	}
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.SecurityAuditLog, 0)
	for rows.Next() {
		rec, scanErr := scanSecurityAudit(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, rec)
	}
	return out, total, rows.Err()
}

func scanSecurityAudit(scanner interface{ Scan(...any) error }) (domain.SecurityAuditLog, error) {
	var rec domain.SecurityAuditLog
	var cat, act, res, actorType, paramsRaw, createdStr string
	if err := scanner.Scan(
		&rec.ID, &cat, &act, &res, &actorType, &rec.ActorID, &rec.ActorName,
		&rec.TargetType, &rec.TargetID, &rec.IPAddress, &rec.RequestID,
		&rec.Summary, &rec.SummaryKey, &paramsRaw, &rec.MetadataJSON, &createdStr,
	); err != nil {
		return domain.SecurityAuditLog{}, err
	}
	rec.Category = domain.SecurityAuditCategory(cat)
	rec.Action = domain.SecurityAuditAction(act)
	rec.Result = domain.SecurityAuditResult(res)
	rec.ActorType = domain.SecurityAuditActorType(actorType)
	rec.SummaryParams = unmarshalStringMap(paramsRaw)
	rec.CreatedAt = parseTime(createdStr)
	return rec, nil
}

// PruneSecurityAudits deletes security audit records older than before.
func (s *Store) PruneSecurityAudits(ctx context.Context, before time.Time) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM security_audit_logs WHERE created_at < $1`, formatTime(before))
	return err
}

// PruneTerminalQueueHistory deletes aged terminal queue items and batches.
func (s *Store) PruneTerminalQueueHistory(ctx context.Context, before time.Time) (int64, int64, error) {
	cutoff := formatTime(before)
	res1, err := s.db.ExecContext(ctx, `DELETE FROM queue_items WHERE state IN ('MERGED','EJECTED','REMOVED') AND updated_at < $1`, cutoff)
	if err != nil {
		return 0, 0, err
	}
	res2, err := s.db.ExecContext(ctx, `DELETE FROM queue_batches WHERE state IN ('MERGED','FALLBACK','ABORTED') AND updated_at < $1`, cutoff)
	if err != nil {
		return 0, 0, err
	}
	n1, _ := res1.RowsAffected()
	n2, _ := res2.RowsAffected()
	return n1, n2, nil
}

// EnforceDBSizeCap is a no-op size guard on PostgreSQL (storage ceilings are managed at the cluster layer).
func (s *Store) EnforceDBSizeCap(_ context.Context, _ int64, _ time.Time) (store.DBSizeCapResult, error) {
	return store.DBSizeCapResult{}, nil
}

// Optimize runs ANALYZE on PostgreSQL tables to keep planner statistics fresh.
func (s *Store) Optimize(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `ANALYZE`)
	if errors.Is(err, sql.ErrConnDone) {
		return err
	}
	return nil
}
