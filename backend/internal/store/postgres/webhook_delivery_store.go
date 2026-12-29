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

func matchesWebhookDeliveryFilter(d domain.WebhookDelivery, repoFilter string, allowedRepos []string) bool {
	if repoFilter != "" {
		if strings.Contains(repoFilter, "/") {
			if !strings.EqualFold(d.RepoFullName, repoFilter) {
				return false
			}
		} else if !strings.Contains(strings.ToLower(d.RepoFullName), strings.ToLower(repoFilter)) {
			return false
		}
	}
	if len(allowedRepos) > 0 && (d.RepoFullName == "" || !repoAllowed(d.RepoFullName, allowedRepos)) {
		return false
	}
	return true
}

// ListWebhookDeliveries returns paginated inbound webhook deliveries ordered newest-first.
func (s *Store) ListWebhookDeliveries(ctx context.Context, filter domain.WebhookDeliveryFilter) ([]domain.WebhookDelivery, int, error) {
	ev := strings.ToLower(strings.TrimSpace(filter.Event))
	outcome := strings.ToLower(strings.TrimSpace(filter.Outcome))
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+webhookDeliveryCols+`
		FROM webhook_deliveries
		WHERE ($1 = '' OR lower(event) = $2)
		  AND ($3 = '' OR lower(outcome) = $4)
		ORDER BY id DESC`, ev, ev, outcome, outcome)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	repoFilter := strings.TrimSpace(filter.Repo)
	matched := make([]domain.WebhookDelivery, 0)
	for rows.Next() {
		d, scanErr := scanWebhookDelivery(rows)
		if scanErr != nil {
			return nil, 0, scanErr
		}
		if matchesWebhookDeliveryFilter(d, repoFilter, filter.AllowedRepos) {
			matched = append(matched, d)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	total := len(matched)
	start := min(max(filter.Offset, 0), total)
	end := min(start+limit, total)
	return matched[start:end], total, nil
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
