package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func TestP2ChannelFormattersPagerDutyMSTeamsWeComAndInteractive(t *testing.T) {
	now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	payload := Payload{
		Event:     domain.NotifyEventPREjected,
		Timestamp: now,
		Summary:   "PR #17 ejected due to CI failure",
		Details: map[string]any{
			"repo":      "acme/core",
			"pr_number": 17,
		},
	}

	// PagerDuty Events v2
	pdReq, err := formatChannelHTTPRequest(domain.NotificationChannel{
		Name:   "pd-oncall",
		Kind:   domain.NotifyKindPagerDuty,
		Secret: "routing-key-xyz",
	}, payload, now)
	if err != nil {
		t.Fatalf("formatPagerDuty: %v", err)
	}
	if pdReq.TargetURL != defaultPagerDutyEnqueueURL {
		t.Fatalf("unexpected PD URL: %s", pdReq.TargetURL)
	}
	var pdBody map[string]any
	if err := json.Unmarshal(pdReq.Body, &pdBody); err != nil {
		t.Fatalf("invalid PD json: %v", err)
	}
	if pdBody["routing_key"] != "routing-key-xyz" || pdBody["event_action"] != "trigger" || pdBody["dedup_key"] == "" {
		t.Fatalf("unexpected PD body: %+v", pdBody)
	}

	// MS Teams Adaptive Card
	teamsReq, err := formatChannelHTTPRequest(domain.NotificationChannel{
		Name:      "teams-eng",
		Kind:      domain.NotifyKindMSTeams,
		TargetURL: "https://teams.example.com/webhook",
	}, payload, now)
	if err != nil {
		t.Fatalf("formatMSTeams: %v", err)
	}
	if !strings.Contains(string(teamsReq.Body), "AdaptiveCard") {
		t.Fatalf("expected AdaptiveCard payload, got %s", string(teamsReq.Body))
	}

	// WeCom Markdown
	wecomReq, err := formatChannelHTTPRequest(domain.NotificationChannel{
		Name:      "wecom-ops",
		Kind:      domain.NotifyKindWeCom,
		TargetURL: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc",
	}, payload, now)
	if err != nil {
		t.Fatalf("formatWeCom: %v", err)
	}
	if !strings.Contains(string(wecomReq.Body), `"msgtype":"markdown"`) {
		t.Fatalf("expected wecom markdown payload, got %s", string(wecomReq.Body))
	}

	// Slack interactive buttons when chatops_interactive=true
	slackReq, err := formatChannelHTTPRequest(domain.NotificationChannel{
		Name:      "slack-ops",
		Kind:      domain.NotifyKindSlack,
		TargetURL: "https://hooks.slack.com/services/T/B/X",
		Config:    map[string]any{"chatops_interactive": true},
	}, payload, now)
	if err != nil {
		t.Fatalf("formatSlack interactive: %v", err)
	}
	if !strings.Contains(string(slackReq.Body), `"action_id":"hold"`) || !strings.Contains(string(slackReq.Body), `"action_id":"dequeue"`) {
		t.Fatalf("expected interactive slack buttons, got %s", string(slackReq.Body))
	}
}

func TestDedupCooldownAndDigestDelivery(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()

	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, string(raw))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// Channel 1: dedup_window_sec=60
	_, err = st.CreateNotificationChannel(ctx, domain.NotificationChannel{
		Name:      "dedup-ch",
		Kind:      domain.NotifyKindWeCom,
		Enabled:   true,
		TargetURL: srv.URL + "/dedup",
		Config:    map[string]any{"dedup_window_sec": 60},
		Events:    []string{domain.NotifyEventPREjected},
	})
	if err != nil {
		t.Fatalf("create dedup channel: %v", err)
	}

	// Channel 2: digest_interval_sec=30
	_, err = st.CreateNotificationChannel(ctx, domain.NotificationChannel{
		Name:      "digest-ch",
		Kind:      domain.NotifyKindMSTeams,
		Enabled:   true,
		TargetURL: srv.URL + "/digest",
		Config:    map[string]any{"digest_interval_sec": 30},
		Events:    []string{domain.NotifyEventPREjected},
	})
	if err != nil {
		t.Fatalf("create digest channel: %v", err)
	}

	notifier := NewWebhookNotifier(nil, srv.Client()).
		WithAllowedHosts([]string{"127.0.0.1"}).
		WithStore(st)

	p := Payload{
		Event:     domain.NotifyEventPREjected,
		Timestamp: time.Now().UTC(),
		Summary:   "PR #99 ejected",
		Details:   map[string]any{"repo": "acme/web", "pr_number": 99},
	}

	// Dispatch twice immediately: dedup-ch sends once + skips once; digest-ch buffers both.
	notifier.dispatchDBChannels(ctx, p)
	notifier.dispatchDBChannels(ctx, p)

	mu.Lock()
	afterImmediate := len(bodies)
	mu.Unlock()
	if afterImmediate != 1 {
		t.Fatalf("expected 1 immediate delivery (deduped 2nd, digest buffered), got %d", afterImmediate)
	}

	// Force-flush digest bucket: should emit 1 batched digest message combining both events.
	flushed := notifier.FlushDueDigests(ctx, true)
	if flushed != 1 {
		t.Fatalf("expected 1 flushed digest delivery, got %d", flushed)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 || !strings.Contains(bodies[1], "Digest of 2 MergeRail notifications") {
		t.Fatalf("expected batched digest body, got %+v", bodies)
	}

	deliveries, _, err := st.ListNotificationDeliveries(ctx, domain.NotificationDeliveryFilter{Status: string(domain.NotifyDeliveryStatusSkipped), Limit: 10})
	if err != nil || len(deliveries) != 1 {
		t.Fatalf("expected 1 skipped delivery recorded for dedup suppression, got %d err=%v", len(deliveries), err)
	}
}

func TestCooldownPerRepoAndDoesNotPoisonDedup(t *testing.T) {
	ch := domain.NotificationChannel{
		ID:     "ch-1",
		Name:   "cooldown-ch",
		Config: map[string]any{"dedup_window_sec": 300, "cooldown_sec": 60},
	}
	ctrl := newDeliveryController()
	t0 := time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC)

	pA1 := Payload{Event: domain.NotifyEventPREjected, Timestamp: t0, Details: map[string]any{"repo": "acme/a", "pr_number": 1}}
	pB1 := Payload{Event: domain.NotifyEventPREjected, Timestamp: t0.Add(5 * time.Second), Details: map[string]any{"repo": "acme/b", "pr_number": 1}}
	pA2 := Payload{Event: domain.NotifyEventPREjected, Timestamp: t0.Add(10 * time.Second), Details: map[string]any{"repo": "acme/a", "pr_number": 2}}

	// First event for acme/a passes.
	if allow, reason := ctrl.evaluateGate(ch, pA1, t0); !allow {
		t.Fatalf("expected pA1 to pass, suppressed=%q", reason)
	}
	// Event for different repo acme/b within 60s MUST NOT be suppressed by acme/a's cooldown.
	if allow, reason := ctrl.evaluateGate(ch, pB1, t0.Add(5*time.Second)); !allow {
		t.Fatalf("expected different repo pB1 to bypass acme/a cooldown, suppressed=%q", reason)
	}
	// Second PR on acme/a within 60s IS suppressed by cooldown (not dedup).
	if allow, reason := ctrl.evaluateGate(ch, pA2, t0.Add(10*time.Second)); allow || !strings.Contains(reason, "cooldown") {
		t.Fatalf("expected pA2 cooldown suppression, got allow=%v reason=%q", allow, reason)
	}
	// After cooldown elapses (at t0+65s, still within 300s dedup window), pA2 MUST succeed
	// because the earlier cooldown rejection must NOT have recorded pA2 in dedupSeen!
	if allow, reason := ctrl.evaluateGate(ch, pA2, t0.Add(65*time.Second)); !allow {
		t.Fatalf("expected pA2 to pass after cooldown elapsed (dedup must not be poisoned), got suppressed=%q", reason)
	}
}
