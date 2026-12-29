package notify

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

const defaultPagerDutyEnqueueURL = "https://events.pagerduty.com/v2/enqueue"

func formatPagerDuty(ch domain.NotificationChannel, payload Payload, now time.Time) (preparedHTTPRequest, error) {
	routingKey := strings.TrimSpace(ch.Secret)
	if routingKey == "" {
		routingKey = domain.ExtractConfigString(ch.Config, "routing_key")
	}
	if routingKey == "" {
		return preparedHTTPRequest{}, fmt.Errorf("%w: pagerduty channel requires secret or config.routing_key", domain.ErrInvalidPolicy)
	}
	targetURL := strings.TrimSpace(ch.TargetURL)
	if targetURL == "" {
		targetURL = defaultPagerDutyEnqueueURL
	}
	source := domain.ExtractConfigString(ch.Config, "source")
	if source == "" {
		source = extractPayloadRepo(payload.Details)
	}
	if source == "" {
		source = "mergerail"
	}
	severity := strings.ToLower(domain.ExtractConfigString(ch.Config, "severity"))
	if severity == "" {
		severity = pagerDutySeverity(payload.Event)
	}
	ts := payload.Timestamp
	if ts.IsZero() {
		ts = now.UTC()
	}
	dedupKey := ComputeDedupKey(payload)
	doc := map[string]any{
		"routing_key":  routingKey,
		"event_action": "trigger",
		"dedup_key":    dedupKey,
		"payload": map[string]any{
			"summary":        fmt.Sprintf("[MergeRail] %s: %s", payload.Event, payload.Summary),
			"source":         source,
			"severity":       severity,
			"timestamp":      ts.UTC().Format(time.RFC3339),
			"component":      "merge-queue",
			"custom_details": payload.Details,
		},
	}
	return marshalJSONRequest(targetURL, doc)
}

func pagerDutySeverity(event string) string {
	switch event {
	case domain.NotifyEventTokenReplayDetected,
		domain.NotifyEventBreakGlassUsed,
		domain.NotifyEventWebhookSignatureError:
		return "critical"
	case domain.NotifyEventPREjected,
		domain.NotifyEventRunnerOffline,
		domain.NotifyEventQueueStuck,
		domain.NotifyEventCITimeoutSpike:
		return "error"
	case domain.NotifyEventBatchFallback,
		domain.NotifyEventQueuePaused,
		domain.NotifyEventStorageCapEnforced:
		return "warning"
	default:
		return "info"
	}
}

func formatMSTeams(ch domain.NotificationChannel, payload Payload) (preparedHTTPRequest, error) {
	facts := make([]map[string]any, 0, len(payload.Details)+1)
	facts = append(facts, map[string]any{
		"title": "Event",
		"value": payload.Event,
	})
	for _, k := range sortedDetailKeys(payload.Details) {
		facts = append(facts, map[string]any{
			"title": k,
			"value": fmt.Sprint(payload.Details[k]),
		})
	}
	body := []map[string]any{
		{
			"type":   "TextBlock",
			"size":   "Medium",
			"weight": "Bolder",
			"text":   fmt.Sprintf("MergeRail: %s", payload.Event),
		},
		{
			"type": "TextBlock",
			"wrap": true,
			"text": payload.Summary,
		},
		{
			"type":  "FactSet",
			"facts": facts,
		},
	}
	doc := map[string]any{
		"type": "message",
		"attachments": []map[string]any{
			{
				"contentType": "application/vnd.microsoft.card.adaptive",
				"contentUrl":  nil,
				"content": map[string]any{
					"$schema": "http://adaptivecards.io/schemas/adaptive-card.json",
					"type":    "AdaptiveCard",
					"version": "1.4",
					"body":    body,
				},
			},
		},
	}
	return marshalJSONRequest(ch.TargetURL, doc)
}

func formatWeCom(ch domain.NotificationChannel, payload Payload) (preparedHTTPRequest, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "### MergeRail: %s\n", payload.Event)
	fmt.Fprintf(&b, "> %s", payload.Summary)
	if detailLines := formatDetailsMarkdown(payload.Details); detailLines != "" {
		b.WriteString("\n\n")
		b.WriteString(detailLines)
	}
	doc := map[string]any{
		"msgtype": "markdown",
		"markdown": map[string]any{
			"content": b.String(),
		},
	}
	return marshalJSONRequest(ch.TargetURL, doc)
}

func extractPayloadPRContext(details map[string]any) (string, int, bool) {
	repo := extractPayloadRepo(details)
	if repo == "" || details == nil {
		return "", 0, false
	}
	for _, key := range []string{"pr_number", "pr"} {
		if n, ok := parsePositivePRNumber(details[key]); ok {
			return repo, n, true
		}
	}
	return "", 0, false
}

func parsePositivePRNumber(raw any) (int, bool) {
	switch v := raw.(type) {
	case int:
		return v, v > 0
	case int64:
		return int(v), v > 0
	case float64:
		return int(v), int(v) > 0
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		return n, err == nil && n > 0
	default:
		return 0, false
	}
}

func buildSlackInteractiveActionsBlock(ch domain.NotificationChannel, payload Payload) map[string]any {
	if !domain.ExtractConfigBool(ch.Config, "chatops_interactive") {
		return nil
	}
	repo, prNum, ok := extractPayloadPRContext(payload.Details)
	if !ok {
		return nil
	}
	valBytes, _ := json.Marshal(map[string]any{"repo": repo, "pr_number": prNum})
	val := string(valBytes)
	buttons := []struct {
		id    string
		label string
	}{
		{"hold", "Hold"},
		{"unhold", "Unhold"},
		{"retry", "Retry"},
		{"dequeue", "Dequeue"},
	}
	elements := make([]map[string]any, 0, len(buttons))
	for _, btn := range buttons {
		elements = append(elements, map[string]any{
			"type":      "button",
			"action_id": btn.id,
			"value":     val,
			"text": map[string]any{
				"type": "plain_text",
				"text": btn.label,
			},
		})
	}
	return map[string]any{
		"type":     "actions",
		"elements": elements,
	}
}

func buildFeishuInteractiveActionElement(ch domain.NotificationChannel, payload Payload) map[string]any {
	if !domain.ExtractConfigBool(ch.Config, "chatops_interactive") {
		return nil
	}
	repo, prNum, ok := extractPayloadPRContext(payload.Details)
	if !ok {
		return nil
	}
	buttons := []struct {
		action string
		label  string
	}{
		{"hold", "Hold"},
		{"unhold", "Unhold"},
		{"retry", "Retry"},
		{"dequeue", "Dequeue"},
	}
	actions := make([]map[string]any, 0, len(buttons))
	for _, btn := range buttons {
		actions = append(actions, map[string]any{
			"tag":  "button",
			"type": "default",
			"text": map[string]any{
				"tag":     "plain_text",
				"content": btn.label,
			},
			"value": map[string]any{
				"action":    btn.action,
				"repo":      repo,
				"pr_number": prNum,
			},
		})
	}
	return map[string]any{
		"tag":     "action",
		"actions": actions,
	}
}
