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
		INSERT INTO audit_events (id, repo_full_name, pr_number, kind, from_state, to_state, head_sha, actor, message, message_key, message_params_json, details_json, created_at)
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

// ListEvents returns filtered, paginated queue events (supporting keyset cursor and offset modes).
func (s *Store) ListEvents(ctx context.Context, filter store.EventFilter) ([]domain.AuditEvent, int, error) {
	sinceStr := formatOptionalTimePtr(filter.Since)
	untilStr := formatOptionalTimePtr(filter.Until)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, repo_full_name, pr_number, kind, from_state, to_state, head_sha, actor, message, message_key, message_params_json, details_json, created_at
		FROM audit_events
		WHERE ($1 = '' OR lower(repo_full_name) = lower($2))
		  AND ($3 = 0 OR pr_number = $4)
		  AND ($5 = '' OR kind = $6)
		  AND ($7 = '' OR created_at >= $8)
		  AND ($9 = '' OR created_at <= $10)
		ORDER BY created_at DESC, id DESC`,
		filter.RepoFullName, filter.RepoFullName,
		filter.PRNumber, filter.PRNumber,
		filter.Kind, filter.Kind,
		sinceStr, sinceStr,
		untilStr, untilStr,
	)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	matched := make([]domain.AuditEvent, 0)
	for rows.Next() {
		ev, err := scanAuditEvent(rows)
		if err != nil {
			return nil, 0, err
		}
		if !repoAllowed(ev.RepoFullName, filter.AllowedRepos) {
			continue
		}
		matched = append(matched, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	page := paginateByKeysetOrOffset(matched, filter.Limit, filter.Offset, filter.FetchExtra, filter.CursorCreatedAt, filter.CursorID, func(ev domain.AuditEvent) (string, string) {
		return formatTime(ev.CreatedAt), ev.ID
	})
	return page, len(matched), nil
}

func paginateByKeysetOrOffset[T any](items []T, limit, offset int, fetchExtra bool, cursorTS, cursorID string, keyFn func(T) (string, string)) []T {
	if limit <= 0 {
		limit = 50
	}
	want := limit
	if fetchExtra {
		want++
	}
	if cursorTS != "" && cursorID != "" {
		out := make([]T, 0, want)
		for _, item := range items {
			ts, id := keyFn(item)
			if ts < cursorTS || (ts == cursorTS && id < cursorID) {
				out = append(out, item)
				if len(out) >= want {
					break
				}
			}
		}
		return out
	}
	total := len(items)
	start := min(max(offset, 0), total)
	end := min(start+want, total)
	return items[start:end]
}

// ListAnalyticsEvents returns queue events for analytics aggregation.
func (s *Store) ListAnalyticsEvents(ctx context.Context, since *time.Time, repoFullName string) ([]domain.AuditEvent, error) {
	return s.ListAnalyticsEventsScoped(ctx, since, repoFullName, nil)
}

// ListAnalyticsEventsScoped returns queue events since timestamp filtered by repo and allowedRepos.
func (s *Store) ListAnalyticsEventsScoped(ctx context.Context, since *time.Time, repoFullName string, allowedRepos []string) ([]domain.AuditEvent, error) {
	sinceStr := formatOptionalTimePtr(since)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, repo_full_name, pr_number, kind, from_state, to_state, head_sha, actor, message, message_key, message_params_json, details_json, created_at
		FROM audit_events
		WHERE ($1 = '' OR created_at >= $2)
		  AND ($3 = '' OR lower(repo_full_name) = lower($4))
		ORDER BY created_at ASC`, sinceStr, sinceStr, repoFullName, repoFullName)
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
		if repoAllowed(ev.RepoFullName, allowedRepos) {
			out = append(out, ev)
		}
	}
	return out, rows.Err()
}

// FirstEventTime returns the earliest queue event timestamp.
func (s *Store) FirstEventTime(ctx context.Context) (*time.Time, error) {
	return s.FirstEventTimeScoped(ctx, nil)
}

// FirstEventTimeScoped returns the earliest queue event timestamp within allowedRepos.
func (s *Store) FirstEventTimeScoped(ctx context.Context, allowedRepos []string) (*time.Time, error) {
	if len(allowedRepos) == 0 {
		var raw sql.NullString
		err := s.db.QueryRowContext(ctx, `SELECT MIN(created_at) FROM audit_events`).Scan(&raw)
		if err != nil || !raw.Valid || raw.String == "" {
			return nil, err
		}
		t := parseTime(raw.String)
		return &t, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT repo_full_name, created_at FROM audit_events ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var repo, createdStr string
		if err := rows.Scan(&repo, &createdStr); err != nil {
			return nil, err
		}
		if repoAllowed(repo, allowedRepos) {
			t := parseTime(createdStr)
			return &t, nil
		}
	}
	return nil, rows.Err()
}

// CountEventsSince counts queue events of kind created since timestamp.
func (s *Store) CountEventsSince(ctx context.Context, kind string, since time.Time) (int, error) {
	return s.CountEventsSinceScoped(ctx, kind, since, nil)
}

// CountEventsSinceScoped counts queue events of kind since timestamp scoped to allowedRepos.
func (s *Store) CountEventsSinceScoped(ctx context.Context, kind string, since time.Time, allowedRepos []string) (int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT repo_full_name FROM audit_events WHERE kind = $1 AND created_at >= $2`, kind, formatTime(since))
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	cnt := 0
	for rows.Next() {
		var repo string
		if err := rows.Scan(&repo); err != nil {
			return 0, err
		}
		if repoAllowed(repo, allowedRepos) {
			cnt++
		}
	}
	return cnt, rows.Err()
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
	rows, err := s.db.QueryContext(ctx, `SELECT repo_full_name, kind, COUNT(1) FROM audit_events GROUP BY repo_full_name, kind ORDER BY repo_full_name ASC, kind ASC`)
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
	if strings.TrimSpace(entry.MetadataJSON) == "" {
		entry.MetadataJSON = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO security_audit_logs (id, category, action, result, actor_type, actor_id, actor_name, target_type, target_id, ip_address, request_id, summary, summary_key, summary_params_json, metadata_json, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		entry.ID, string(entry.Category), string(entry.Action), string(entry.Result), string(entry.ActorType),
		entry.ActorID, entry.ActorName, entry.TargetType, entry.TargetID, entry.IPAddress, entry.RequestID,
		entry.Summary, entry.SummaryKey, marshalJSONString(entry.SummaryParams, "{}"), entry.MetadataJSON, formatTime(entry.CreatedAt))
	return err
}

// ListSecurityAudits returns filtered, paginated security audit log entries.
func (s *Store) ListSecurityAudits(ctx context.Context, filter domain.SecurityAuditFilter) ([]domain.SecurityAuditLog, int, error) {
	sinceStr := formatOptionalTimePtr(filter.Since)
	untilStr := formatOptionalTimePtr(filter.Until)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, category, action, result, actor_type, actor_id, actor_name, target_type, target_id, ip_address, request_id, summary, summary_key, summary_params_json, metadata_json, created_at
		FROM security_audit_logs
		WHERE ($1 = '' OR category = $2)
		  AND ($3 = '' OR action = $4)
		  AND ($5 = '' OR result = $6)
		  AND ($7 = '' OR created_at >= $8)
		  AND ($9 = '' OR created_at <= $10)
		ORDER BY created_at DESC, id DESC`,
		filter.Category, filter.Category,
		filter.Action, filter.Action,
		filter.Result, filter.Result,
		sinceStr, sinceStr,
		untilStr, untilStr,
	)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	actorQ := strings.ToLower(strings.TrimSpace(filter.Actor))
	matched := make([]domain.SecurityAuditLog, 0)
	for rows.Next() {
		rec, err := scanSecurityAudit(rows)
		if err != nil {
			return nil, 0, err
		}
		if !matchesSecurityAuditFilter(rec, filter, actorQ, q) {
			continue
		}
		matched = append(matched, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	page := paginateByKeysetOrOffset(matched, filter.Limit, filter.Offset, filter.FetchExtra, filter.CursorCreatedAt, filter.CursorID, func(rec domain.SecurityAuditLog) (string, string) {
		return formatTime(rec.CreatedAt), rec.ID
	})
	return page, len(matched), nil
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

func matchesSecurityAuditFilter(rec domain.SecurityAuditLog, filter domain.SecurityAuditFilter, actorQ, q string) bool {
	if actorQ != "" && !strings.Contains(strings.ToLower(rec.ActorName+" "+rec.ActorID), actorQ) {
		return false
	}
	if filter.TargetType != "" && !strings.EqualFold(rec.TargetType, filter.TargetType) {
		return false
	}
	if filter.TargetID != "" && !strings.EqualFold(rec.TargetID, filter.TargetID) {
		return false
	}
	if q != "" && !strings.Contains(strings.ToLower(rec.Summary+" "+rec.ActorName+" "+rec.TargetID+" "+string(rec.Action)), q) {
		return false
	}
	return true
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
