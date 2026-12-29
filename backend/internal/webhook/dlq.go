package webhook

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/gin-gonic/gin"
)

const (
	maxStoredPayloadBytes   = 256 << 10 // 256 KiB
	compressedPayloadPrefix = "gz:"
)

type deliveryRecordMeta struct {
	deliveryID  string
	event       string
	eventType   string
	action      string
	repo        string
	outcome     string
	httpStatus  int
	startedAt   time.Time
	message     string
	payloadJSON string
}

func (h *Handler) recordDelivery(m deliveryRecordMeta) {
	if h.recorder == nil {
		return
	}
	ev := m.event
	if ev == "" {
		ev = "unknown"
	}
	var durationMS int64
	if !m.startedAt.IsZero() {
		if d := time.Since(m.startedAt).Milliseconds(); d >= 0 {
			durationMS = d
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := h.recorder.AppendWebhookDelivery(ctx, domain.WebhookDelivery{
		DeliveryID:   m.deliveryID,
		Event:        ev,
		EventType:    m.eventType,
		Action:       m.action,
		RepoFullName: m.repo,
		Outcome:      m.outcome,
		HTTPStatus:   m.httpStatus,
		DurationMS:   durationMS,
		Message:      m.message,
		PayloadJSON:  m.payloadJSON,
		CreatedAt:    time.Now().UTC(),
	}); err != nil {
		h.logger.Debug("record webhook delivery failed", "outcome", m.outcome, "error", err)
	}
}

// ReplayDelivery re-processes a stored webhook delivery payload without HMAC verification
// (intended for operator-authenticated dead-letter replay).
func (h *Handler) ReplayDelivery(ctx context.Context, delivery domain.WebhookDelivery) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	raw, err := DecodeStoredPayload(delivery.PayloadJSON)
	if err != nil {
		return fmt.Errorf("decode stored webhook payload: %w", err)
	}
	if raw == "" {
		return errors.New("webhook delivery has no stored payload to replay")
	}

	var envelope struct {
		Truncated bool `json:"_truncated"`
	}
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return fmt.Errorf("invalid stored webhook payload JSON: %w", err)
	}
	if envelope.Truncated {
		return errors.New("stored webhook payload was truncated and cannot be replayed")
	}

	event := strings.ToLower(strings.TrimSpace(delivery.Event))
	eventType := strings.ToLower(strings.TrimSpace(delivery.EventType))
	parsed, err := h.activeParser().Parse("", event, eventType, []byte(raw))
	if err != nil {
		return fmt.Errorf("parse stored webhook payload: %w", err)
	}

	if parsed.Owner == "" || parsed.Repo == "" {
		return errors.New("stored webhook payload is missing repository information")
	}
	if h.repoFilter != nil && !h.repoFilter(parsed.RepoName) {
		return fmt.Errorf("repository %s is not managed", parsed.RepoName)
	}
	if h.isBotSelfEvent(parsed) {
		return nil
	}

	if parsed.PRComment != nil {
		if !isMergeRailCommand(parsed.PRComment.Body) {
			return nil
		}
		if h.commandHandler != nil {
			h.startCommand(*parsed.PRComment)
		}
	} else if parsed.NonCreatedPRComment {
		return nil
	}

	if h.notifier != nil {
		h.notifier.NotifyRepo(parsed.Owner, parsed.Repo)
	}
	h.logger.Info("webhook delivery replayed",
		"delivery_record_id", delivery.ID,
		"delivery_id", delivery.DeliveryID,
		"provider", parsed.Provider,
		"event", event,
		"event_type", eventType,
		"repo", parsed.RepoName,
	)
	return nil
}

func (h *Handler) acceptAndNotifyWebhook(
	c *gin.Context,
	deliveryID, event string,
	parsed ParsedWebhook,
	body []byte,
	startedAt time.Time,
) {
	if h.notifier != nil {
		h.notifier.NotifyRepo(parsed.Owner, parsed.Repo)
	}
	h.logger.Info("webhook accepted",
		"provider", parsed.Provider, "event", event, "event_type", parsed.EventType,
		"action", parsed.Action, "repo", parsed.RepoName,
	)
	storedPayload := ""
	if shouldPersistAcceptedPayload(event, parsed.EventType) {
		storedPayload = redactAndBoundPayload(body)
	}
	h.recordDelivery(deliveryRecordMeta{
		deliveryID: deliveryID, event: event, eventType: parsed.EventType, action: parsed.Action, repo: parsed.RepoName,
		outcome: "accepted", httpStatus: http.StatusAccepted, startedAt: startedAt,
		message: "reconciliation queued", payloadJSON: storedPayload,
	})
	c.JSON(http.StatusAccepted, gin.H{"ok": true, "message": "reconciliation queued"})
}

func shouldPersistAcceptedPayload(event, eventType string) bool {
	switch strings.ToLower(strings.TrimSpace(event)) {
	case "status", "check_run", "check_suite", "workflow_run", "pipeline", "push":
		return false
	}
	switch strings.ToLower(strings.TrimSpace(eventType)) {
	case "status", "check_run", "check_suite", "workflow_run", "pipeline", "push":
		return false
	}
	return true
}

func redactAndBoundPayload(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	if len(raw) > maxStoredPayloadBytes {
		return marshalTruncatedPayload(len(raw))
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ""
	}
	redacted := redactSensitiveJSON(parsed)
	out, err := json.Marshal(redacted)
	if err != nil {
		return ""
	}
	if len(out) > maxStoredPayloadBytes {
		return marshalTruncatedPayload(len(raw))
	}
	compressed, err := compressStoredPayload(out)
	if err != nil {
		return string(out)
	}
	return compressed
}

func compressStoredPayload(plain []byte) (string, error) {
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(plain); err != nil {
		_ = gw.Close()
		return "", err
	}
	if err := gw.Close(); err != nil {
		return "", err
	}
	return compressedPayloadPrefix + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// DecodeStoredPayload transparently decompresses gzip-encoded DLQ payloads while
// remaining backward-compatible with existing uncompressed JSON rows in SQLite.
func DecodeStoredPayload(stored string) (string, error) {
	trimmed := strings.TrimSpace(stored)
	if trimmed == "" {
		return "", nil
	}
	if !strings.HasPrefix(trimmed, compressedPayloadPrefix) {
		return trimmed, nil
	}
	encoded := strings.TrimPrefix(trimmed, compressedPayloadPrefix)
	gzBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("decode base64 webhook payload: %w", err)
	}
	gr, err := gzip.NewReader(bytes.NewReader(gzBytes))
	if err != nil {
		return "", fmt.Errorf("open gzip webhook payload: %w", err)
	}
	defer func() { _ = gr.Close() }()

	decoded, err := io.ReadAll(io.LimitReader(gr, maxStoredPayloadBytes+1))
	if err != nil {
		return "", fmt.Errorf("decompress webhook payload: %w", err)
	}
	if len(decoded) > maxStoredPayloadBytes {
		return "", fmt.Errorf("decompressed webhook payload exceeds %d byte limit", maxStoredPayloadBytes)
	}
	return strings.TrimSpace(string(decoded)), nil
}

func marshalTruncatedPayload(size int) string {
	b, _ := json.Marshal(struct {
		Truncated bool `json:"_truncated"`
		Bytes     int  `json:"bytes"`
	}{
		Truncated: true,
		Bytes:     size,
	})
	return string(b)
}

func redactSensitiveJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if isSensitiveJSONKey(k) {
				out[k] = "[REDACTED]"
			} else {
				out[k] = redactSensitiveJSON(val)
			}
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = redactSensitiveJSON(item)
		}
		return out
	default:
		return v
	}
}

func isSensitiveJSONKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	return strings.Contains(k, "secret") ||
		strings.Contains(k, "token") ||
		strings.Contains(k, "password") ||
		strings.Contains(k, "authorization") ||
		strings.Contains(k, "private_key")
}
