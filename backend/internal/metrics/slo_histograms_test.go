package metrics

import (
	"strings"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

func TestSLOPrometheusHistograms(t *testing.T) {
	slo := NewSLORecorder()
	slo.ObserveWebhookProcessing(12 * time.Millisecond)
	slo.ObserveWebhookProcessing(150 * time.Millisecond)

	base := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	samples := []store.CompletedDurationSample{
		{
			State:         domain.StateMerged,
			MergedByQueue: true,
			EnqueuedAt:    base,
			PromotedAt:    base.Add(20 * time.Second),
			CIStartedAt:   base.Add(25 * time.Second),
			CompletedAt:   base.Add(145 * time.Second),
		},
		{
			State:         domain.StateMerged,
			MergedByQueue: true,
			EnqueuedAt:    base,
			PromotedAt:    base.Add(90 * time.Second),
			CIStartedAt:   base.Add(100 * time.Second),
			CompletedAt:   base.Add(400 * time.Second),
		},
	}

	var b strings.Builder
	writeSLOHistograms(&b, samples, slo)
	out := b.String()

	for _, metric := range []string{
		"# TYPE mergerail_queue_wait_seconds histogram",
		"mergerail_queue_wait_seconds_count 2",
		"# TYPE mergerail_ci_duration_seconds histogram",
		"mergerail_ci_duration_seconds_count 2",
		"# TYPE mergerail_time_to_merge_seconds histogram",
		"mergerail_time_to_merge_seconds_count 2",
		"# TYPE mergerail_webhook_processing_seconds histogram",
		"mergerail_webhook_processing_seconds_count 2",
		`mergerail_webhook_processing_seconds_bucket{le="0.025"} 1`,
		`mergerail_webhook_processing_seconds_bucket{le="+Inf"} 2`,
	} {
		if !strings.Contains(out, metric) {
			t.Fatalf("expected metric line %q in output:\n%s", metric, out)
		}
	}
}
