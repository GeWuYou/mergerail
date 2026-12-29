package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

const webhookDeliveryCols = `id, delivery_id, event, event_type, action, repo_full_name, outcome, http_status, duration_ms, message, payload_json, replayed_at, replayed_by, created_at`

const webhookDeliveryWhereSQL = `
	WHERE ($1 = '' OR lower(event) = $1)
	  AND ($2 = '' OR lower(outcome) = $2)
	  AND ($3 = '' OR ($4 AND lower(repo_full_name) = lower($3)) OR (NOT $4 AND strpos(lower(repo_full_name), lower($3)) > 0))
	  AND ($5 OR EXISTS (
	        SELECT 1 FROM jsonb_array_elements_text($6::jsonb) AS pat
	        WHERE repo_full_name != '' AND lower(repo_full_name) ~ pat
	  ))`

func scanWebhookDelivery(scanner interface{ Scan(...any) error }) (domain.WebhookDelivery, error) {
	var d domain.WebhookDelivery
	var replayedAtStr, createdStr string
	err := scanner.Scan(
		&d.ID, &d.DeliveryID, &d.Event, &d.EventType, &d.Action,
		&d.RepoFullName, &d.Outcome, &d.HTTPStatus, &d.DurationMS,
		&d.Message, &d.PayloadJSON, &replayedAtStr, &d.ReplayedBy, &createdStr,
	)
	if err != nil {
		return domain.WebhookDelivery{}, err
	}
	d.ReplayedAt = parseOptionalTimePtr(replayedAtStr)
	d.CreatedAt = parseTime(createdStr)
	return d, nil
}

// ListWebhookDeliveries returns paginated inbound webhook deliveries ordered newest-first using SQL COUNT(1) and LIMIT/OFFSET.
func (s *Store) ListWebhookDeliveries(ctx context.Context, filter domain.WebhookDeliveryFilter) ([]domain.WebhookDelivery, int, error) {
	ev := strings.ToLower(strings.TrimSpace(filter.Event))
	outcome := strings.ToLower(strings.TrimSpace(filter.Outcome))
	repoFilter := strings.TrimSpace(filter.Repo)
	repoExact := strings.Contains(repoFilter, "/")
	unrestricted, scopeJSON := encodeAllowedReposPGParam(filter.AllowedRepos)

	var total int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM webhook_deliveries `+webhookDeliveryWhereSQL,
		ev, outcome, repoFilter, repoExact, unrestricted, scopeJSON,
	).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := normalizePageLimit(filter.Limit, 50, 200, false)
	offset := max(filter.Offset, 0)
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+webhookDeliveryCols+`
		FROM webhook_deliveries `+webhookDeliveryWhereSQL+`
		ORDER BY id DESC
		LIMIT $7 OFFSET $8`,
		ev, outcome, repoFilter, repoExact, unrestricted, scopeJSON, limit, offset,
	)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]domain.WebhookDelivery, 0)
	for rows.Next() {
		d, scanErr := scanWebhookDelivery(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// GetWebhookDelivery returns one recorded webhook delivery by ID, or nil when not found.
func (s *Store) GetWebhookDelivery(ctx context.Context, id int64) (*domain.WebhookDelivery, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT `+webhookDeliveryCols+`
		FROM webhook_deliveries
		WHERE id = $1
		LIMIT 1`, id)
	d, err := scanWebhookDelivery(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// MarkWebhookDeliveryReplayed records operator replay metadata on an existing webhook delivery.
func (s *Store) MarkWebhookDeliveryReplayed(ctx context.Context, id int64, actor string, at time.Time) error {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE webhook_deliveries
		SET replayed_at = $1, replayed_by = $2
		WHERE id = $3`,
		formatTime(at.UTC()), strings.TrimSpace(actor), id)
	if err != nil {
		return err
	}
	if aff, _ := res.RowsAffected(); aff == 0 {
		return domain.ErrNotFound
	}
	return nil
}
