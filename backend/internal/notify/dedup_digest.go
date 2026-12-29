package notify

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

type digestBucket struct {
	channel  domain.NotificationChannel
	items    []Payload
	flushAt  time.Time
	interval time.Duration
}

type deliveryController struct {
	mu           sync.Mutex
	dedupSeen    map[string]time.Time
	cooldownLast map[string]time.Time
	digests      map[string]*digestBucket
}

func newDeliveryController() *deliveryController {
	return &deliveryController{
		dedupSeen:    make(map[string]time.Time),
		cooldownLast: make(map[string]time.Time),
		digests:      make(map[string]*digestBucket),
	}
}

// ComputeDedupKey derives a deterministic deduplication key for a notification payload.
func ComputeDedupKey(payload Payload) string {
	if payload.Details != nil {
		if raw, ok := payload.Details["dedup_key"].(string); ok && strings.TrimSpace(raw) != "" {
			return strings.TrimSpace(raw)
		}
	}
	parts := []string{strings.ToLower(strings.TrimSpace(payload.Event))}
	if repo := extractPayloadRepo(payload.Details); repo != "" {
		parts = append(parts, strings.ToLower(repo))
	}
	if _, prNum, ok := extractPayloadPRContext(payload.Details); ok {
		parts = append(parts, fmt.Sprintf("pr:%d", prNum))
	}
	if payload.Details != nil {
		if batchID, ok := payload.Details["batch_id"].(string); ok && strings.TrimSpace(batchID) != "" {
			parts = append(parts, "batch:"+strings.TrimSpace(batchID))
		}
	}
	return strings.Join(parts, "|")
}

func channelControlInt(ch domain.NotificationChannel, key string) int {
	v, ok, err := domain.ExtractConfigInt(ch.Config, key)
	if err != nil || !ok || v <= 0 {
		return 0
	}
	return v
}

// evaluateGate checks dedup and cooldown windows for (ch, payload).
// Cooldown is keyed per (channelID, event, repo), and dedupSeen is recorded only after
// both dedup and cooldown checks pass so a cooldown-suppressed event never poisons dedup state.
// Returns (allow, skipReason).
func (dc *deliveryController) evaluateGate(ch domain.NotificationChannel, payload Payload, now time.Time) (bool, string) {
	dedupSec := channelControlInt(ch, "dedup_window_sec")
	cooldownSec := channelControlInt(ch, "cooldown_sec")
	if dedupSec <= 0 && cooldownSec <= 0 {
		return true, ""
	}
	dc.mu.Lock()
	defer dc.mu.Unlock()

	var dedupKey string
	if dedupSec > 0 {
		dedupKey = ch.ID + "|" + ComputeDedupKey(payload)
		if last, ok := dc.dedupSeen[dedupKey]; ok && now.Sub(last) < time.Duration(dedupSec)*time.Second {
			return false, fmt.Sprintf("suppressed by dedup window (%ds)", dedupSec)
		}
	}

	var coolKey string
	if cooldownSec > 0 {
		coolKey = ch.ID + "|" + strings.ToLower(strings.TrimSpace(payload.Event)) + "|" + strings.ToLower(extractPayloadRepo(payload.Details))
		if last, ok := dc.cooldownLast[coolKey]; ok && now.Sub(last) < time.Duration(cooldownSec)*time.Second {
			return false, fmt.Sprintf("suppressed by cooldown window (%ds)", cooldownSec)
		}
	}

	if dedupSec > 0 {
		recordWindowTimestamp(dc.dedupSeen, dedupKey, now)
	}
	if cooldownSec > 0 {
		recordWindowTimestamp(dc.cooldownLast, coolKey, now)
	}
	return true, ""
}

func recordWindowTimestamp(entries map[string]time.Time, key string, now time.Time) {
	entries[key] = now
	if len(entries) <= 2048 {
		return
	}
	cutoff := now.Add(-24 * time.Hour)
	for k, ts := range entries {
		if ts.Before(cutoff) {
			delete(entries, k)
		}
	}
}

// bufferDigest enqueues payload into a per-channel digest bucket if digest_interval_sec > 0.
// Returns true if buffered for digest delivery (caller must not send immediately).
func (dc *deliveryController) bufferDigest(ch domain.NotificationChannel, payload Payload, now time.Time) bool {
	digestSec := channelControlInt(ch, "digest_interval_sec")
	if digestSec <= 0 {
		return false
	}
	interval := time.Duration(digestSec) * time.Second
	dc.mu.Lock()
	defer dc.mu.Unlock()
	bucket, exists := dc.digests[ch.ID]
	if !exists {
		bucket = &digestBucket{
			channel:  ch.Clone(),
			flushAt:  now.Add(interval),
			interval: interval,
		}
		dc.digests[ch.ID] = bucket
	} else {
		bucket.channel = ch.Clone()
	}
	bucket.items = append(bucket.items, payload)
	return true
}

type readyDigest struct {
	channel domain.NotificationChannel
	payload Payload
}

func (dc *deliveryController) popDueDigests(now time.Time, forceAll bool) []readyDigest {
	dc.mu.Lock()
	defer dc.mu.Unlock()
	var due []readyDigest
	for id, bucket := range dc.digests {
		if len(bucket.items) == 0 {
			delete(dc.digests, id)
			continue
		}
		if !forceAll && now.Before(bucket.flushAt) {
			continue
		}
		due = append(due, readyDigest{
			channel: bucket.channel,
			payload: buildDigestPayload(bucket.items, now),
		})
		delete(dc.digests, id)
	}
	return due
}

func buildDigestPayload(items []Payload, now time.Time) Payload {
	if len(items) == 1 {
		return items[0]
	}
	eventCounts := make(map[string]int)
	lines := make([]string, 0, min(len(items), 15))
	for i, it := range items {
		eventCounts[it.Event]++
		if i < 15 {
			repo := extractPayloadRepo(it.Details)
			if repo != "" {
				lines = append(lines, fmt.Sprintf("[%s] %s: %s", it.Event, repo, it.Summary))
			} else {
				lines = append(lines, fmt.Sprintf("[%s] %s", it.Event, it.Summary))
			}
		}
	}
	if len(items) > 15 {
		lines = append(lines, fmt.Sprintf("... and %d more events", len(items)-15))
	}
	details := map[string]any{
		"digest_count": len(items),
		"items":        strings.Join(lines, "\n"),
	}
	for ev, cnt := range eventCounts {
		details["count_"+ev] = cnt
	}
	return Payload{
		Event:     items[0].Event,
		Timestamp: now.UTC(),
		Summary:   fmt.Sprintf("Digest of %d MergeRail notifications", len(items)),
		Details:   details,
	}
}

// FlushDueDigests delivers any buffered channel digests whose flush deadline has arrived
// (or all buffered digests when forceAll is true).
func (n *WebhookNotifier) FlushDueDigests(ctx context.Context, forceAll bool) int {
	if n == nil || n.controller == nil {
		return 0
	}
	due := n.controller.popDueDigests(time.Now().UTC(), forceAll)
	sent := 0
	for _, item := range due {
		res := n.deliverChannel(ctx, item.channel, item.payload)
		if res.OK {
			sent++
		}
		n.recordDelivery(ctx, item.channel, item.payload, res)
	}
	return sent
}

func (n *WebhookNotifier) recordSkippedDelivery(ctx context.Context, ch domain.NotificationChannel, payload Payload, reason string) {
	st := n.getStore()
	if st == nil {
		return
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = st.AppendNotificationDelivery(writeCtx, domain.NotificationDelivery{
		ChannelID:    ch.ID,
		ChannelName:  ch.Name,
		ChannelKind:  ch.Kind,
		Event:        payload.Event,
		RepoFullName: extractPayloadRepo(payload.Details),
		Status:       domain.NotifyDeliveryStatusSkipped,
		HTTPStatus:   0,
		Attempts:     0,
		ErrorMessage: reason,
		CreatedAt:    time.Now().UTC(),
	})
}
