package sqlite

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

// CountEventsSince returns the count of audit events of the given kind recorded on or after since.
func (s *Store) CountEventsSince(ctx context.Context, kind string, since time.Time) (int, error) {
	return s.CountEventsSinceScoped(ctx, kind, since, nil)
}

// CountEventsSinceScoped returns the count of audit events filtered by kind, since, and allowedRepos in SQL.
func (s *Store) CountEventsSinceScoped(ctx context.Context, kind string, since time.Time, allowedRepos []string) (int, error) {
	scopeParam := encodeAllowedReposSQLParam(allowedRepos)
	var cnt int
	err := s.readDB.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM audit_events WHERE kind = ? AND created_at >= ? AND `+allowedRepoFullNameSQL,
		kind, formatTime(since.UTC()), scopeParam, scopeParam).Scan(&cnt)
	return cnt, err
}

// AppendEvent records a new queue lifecycle audit event.
func (s *Store) AppendEvent(ctx context.Context, ev domain.AuditEvent) error {
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	if ev.DetailsJSON == "" {
		ev.DetailsJSON = "{}"
	}
	if strings.TrimSpace(ev.ID) == "" {
		newID, err := businessid.New()
		if err != nil {
			return err
		}
		ev.ID = newID
	}
	_, err := s.writeDB.ExecContext(ctx, `
		INSERT INTO audit_events (id, repo_full_name, pr_number, kind, from_state, to_state, head_sha, actor, message, message_key, message_params_json, details_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.RepoFullName, ev.PRNumber, ev.Kind, ev.FromState, ev.ToState, ev.HeadSHA, ev.Actor, ev.Message, ev.MessageKey, domain.EncodeMessageParamsJSON(ev.MessageParams), ev.DetailsJSON, formatTime(ev.CreatedAt))
	return err
}

const auditEventsSelectCols = `id, repo_full_name, pr_number, kind, from_state, to_state, head_sha, actor, message, message_key, message_params_json, details_json, created_at`

const auditEventsWhereSQL = `
	WHERE (? = '' OR (? = 1 AND repo_full_name = ? COLLATE NOCASE) OR (? = 0 AND instr(lower(repo_full_name), lower(?)) > 0))
	  AND (? = 0 OR pr_number = ?)
	  AND (? = '' OR kind = ?)
	  AND (? = '' OR created_at >= ?)
	  AND (? = '' OR created_at <= ?)
	  AND ` + allowedRepoFullNameSQL

func eventFilterArgs(filter store.EventFilter) []any {
	repo := strings.TrimSpace(filter.RepoFullName)
	repoExact := 0
	if strings.Contains(repo, "/") {
		repoExact = 1
	}
	kind := strings.TrimSpace(filter.Kind)
	sinceStr := ""
	if filter.Since != nil && !filter.Since.IsZero() {
		sinceStr = formatTime(filter.Since.UTC())
	}
	untilStr := ""
	if filter.Until != nil && !filter.Until.IsZero() {
		untilStr = formatTime(filter.Until.UTC())
	}
	scopeParam := encodeAllowedReposSQLParam(filter.AllowedRepos)
	return []any{
		repo, repoExact, repo, repoExact, repo,
		filter.PRNumber, filter.PRNumber,
		kind, kind,
		sinceStr, sinceStr,
		untilStr, untilStr,
		scopeParam, scopeParam,
	}
}

// ListEvents returns paginated queue audit events matching filter with optional allowlisted sorting.
func (s *Store) ListEvents(ctx context.Context, filter store.EventFilter) ([]domain.AuditEvent, int, error) {
	args := eventFilterArgs(filter)
	var total int
	if err := s.readDB.QueryRowContext(ctx, `SELECT COUNT(1) FROM audit_events `+auditEventsWhereSQL, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.queryEventsPage(ctx, args, filter)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	events, err := scanAuditEvents(rows)
	return events, total, err
}

func (s *Store) queryEventsPage(ctx context.Context, baseArgs []any, filter store.EventFilter) (*sql.Rows, error) {
	fetchLimit := normalizePageLimit(filter.Limit, 50, 200, filter.FetchExtra)
	sortKey := domain.EventSortKey(filter.SortBy, filter.SortDir)
	if filter.CursorCreatedAt != "" && filter.CursorID != "" && sortKey == "time:desc" {
		cursorTS := normalizeCursorTime(filter.CursorCreatedAt)
		pageArgs := append(append([]any(nil), baseArgs...), cursorTS, cursorTS, filter.CursorID, fetchLimit)
		return s.readDB.QueryContext(ctx, `
			SELECT `+auditEventsSelectCols+`
			FROM audit_events `+auditEventsWhereSQL+`
			  AND (created_at < ? OR (created_at = ? AND id < ?))
			ORDER BY created_at DESC, id DESC
			LIMIT ?`, pageArgs...)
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
	pageArgs := append(append([]any(nil), baseArgs...), fetchLimit, max(filter.Offset, 0))
	//nolint:gosec // G202: ORDER BY selected strictly from static allowlist switch
	return s.readDB.QueryContext(ctx, `
		SELECT `+auditEventsSelectCols+`
		FROM audit_events `+auditEventsWhereSQL+`
		ORDER BY `+orderBy+`
		LIMIT ? OFFSET ?`, pageArgs...)
}

func normalizePageLimit(limit, def, maxLimit int, fetchExtra bool) int {
	if limit <= 0 || limit > maxLimit {
		limit = def
	}
	if fetchExtra {
		limit++
	}
	return limit
}

func scanAuditEvents(rows *sql.Rows) ([]domain.AuditEvent, error) {
	events := make([]domain.AuditEvent, 0)
	for rows.Next() {
		var ev domain.AuditEvent
		var paramsRaw, createdAt string
		if err := rows.Scan(&ev.ID, &ev.RepoFullName, &ev.PRNumber, &ev.Kind, &ev.FromState, &ev.ToState, &ev.HeadSHA, &ev.Actor, &ev.Message, &ev.MessageKey, &paramsRaw, &ev.DetailsJSON, &createdAt); err != nil {
			return nil, err
		}
		ev.MessageParams = domain.DecodeMessageParamsJSON(paramsRaw)
		ev.CreatedAt = parseTime(createdAt)
		events = append(events, ev)
	}
	return events, rows.Err()
}

// ListAnalyticsEvents returns lightweight queue audit events in chronological order for analytics aggregation.
func (s *Store) ListAnalyticsEvents(ctx context.Context, since *time.Time, repoFullName string) ([]domain.AuditEvent, error) {
	return s.ListAnalyticsEventsScoped(ctx, since, repoFullName, nil)
}

// ListAnalyticsEventsScoped returns lightweight queue audit events filtered by allowedRepos in SQL.
func (s *Store) ListAnalyticsEventsScoped(ctx context.Context, since *time.Time, repoFullName string, allowedRepos []string) ([]domain.AuditEvent, error) {
	var conds []string
	var args []any
	if since != nil {
		conds = append(conds, "created_at >= ?")
		args = append(args, formatTime(since.UTC()))
	}
	if strings.TrimSpace(repoFullName) != "" {
		conds = append(conds, "repo_full_name = ? COLLATE NOCASE")
		args = append(args, strings.TrimSpace(repoFullName))
	}
	if scopeParam := encodeAllowedReposSQLParam(allowedRepos); scopeParam != "" {
		conds = append(conds, allowedRepoFullNameSQL)
		args = append(args, scopeParam, scopeParam)
	}
	where := ""
	if len(conds) > 0 {
		where = "WHERE " + strings.Join(conds, " AND ")
	}
	rows, err := s.readDB.QueryContext(ctx, `
		SELECT id, repo_full_name, pr_number, kind, message, created_at
		FROM audit_events `+where+`
		ORDER BY created_at ASC, id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]domain.AuditEvent, 0)
	for rows.Next() {
		var ev domain.AuditEvent
		var createdAt string
		if err := rows.Scan(&ev.ID, &ev.RepoFullName, &ev.PRNumber, &ev.Kind, &ev.Message, &createdAt); err != nil {
			return nil, err
		}
		ev.CreatedAt = parseTime(createdAt)
		out = append(out, ev)
	}
	return out, rows.Err()
}

// FirstEventTime returns the timestamp of the earliest recorded audit event, or nil if none exist.
func (s *Store) FirstEventTime(ctx context.Context) (*time.Time, error) {
	return s.FirstEventTimeScoped(ctx, nil)
}

// FirstEventTimeScoped returns the earliest audit event timestamp matching allowedRepos in SQL.
func (s *Store) FirstEventTimeScoped(ctx context.Context, allowedRepos []string) (*time.Time, error) {
	scopeParam := encodeAllowedReposSQLParam(allowedRepos)
	var raw sql.NullString
	err := s.readDB.QueryRowContext(ctx, `SELECT MIN(created_at) FROM audit_events WHERE `+allowedRepoFullNameSQL, scopeParam, scopeParam).Scan(&raw)
	if err != nil || !raw.Valid || raw.String == "" {
		return nil, err
	}
	t := parseTime(raw.String)
	if t.IsZero() {
		return nil, nil
	}
	return &t, nil
}

// CountAllEventsByKind returns total audit event counts grouped by event kind.
func (s *Store) CountAllEventsByKind(ctx context.Context) (map[string]int, error) {
	rows, err := s.readDB.QueryContext(ctx, `SELECT kind, COUNT(1) FROM audit_events GROUP BY kind`)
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

// CountRepoEventsByKind returns per-repository event counts for tracked lifecycle kinds.
func (s *Store) CountRepoEventsByKind(ctx context.Context) ([]domain.RepoKindCount, error) {
	rows, err := s.readDB.QueryContext(ctx, `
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
