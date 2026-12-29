package metrics

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/store"
)

var (
	queueWaitBuckets  = []float64{5, 15, 30, 60, 120, 300, 600, 1200, 1800, 3600}
	ciDurationBuckets = []float64{10, 30, 60, 120, 300, 600, 1200, 1800, 3600}
	timeToMergeBucket = []float64{15, 60, 120, 300, 600, 1200, 1800, 3600, 7200}
	webhookBuckets    = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
)

type histogramSnapshot struct {
	buckets []float64
	counts  []uint64
	sum     float64
	count   uint64
}

func newHistogramSnapshot(bounds []float64) histogramSnapshot {
	return histogramSnapshot{
		buckets: bounds,
		counts:  make([]uint64, len(bounds)),
	}
}

func (h *histogramSnapshot) observe(v float64) {
	if v < 0 {
		v = 0
	}
	for i, bound := range h.buckets {
		if v <= bound {
			h.counts[i]++
		}
	}
	h.sum += v
	h.count++
}

// SLORecorder collects in-process Prometheus histogram observations for webhook processing
// and optional live queue/CI/merge SLO durations.
type SLORecorder struct {
	mu                sync.Mutex
	webhookProcessing histogramSnapshot
}

// NewSLORecorder creates a thread-safe recorder for SLO Prometheus histograms.
func NewSLORecorder() *SLORecorder {
	return &SLORecorder{
		webhookProcessing: newHistogramSnapshot(webhookBuckets),
	}
}

// ObserveWebhookProcessing records the processing duration of one inbound webhook HTTP request.
func (r *SLORecorder) ObserveWebhookProcessing(d time.Duration) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.webhookProcessing.observe(d.Seconds())
	r.mu.Unlock()
}

func (r *SLORecorder) snapshotWebhook() histogramSnapshot {
	if r == nil {
		return newHistogramSnapshot(webhookBuckets)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := newHistogramSnapshot(r.webhookProcessing.buckets)
	copy(cp.counts, r.webhookProcessing.counts)
	cp.sum = r.webhookProcessing.sum
	cp.count = r.webhookProcessing.count
	return cp
}

func writeSLOHistograms(b *strings.Builder, completed30d []store.CompletedDurationSample, slo *SLORecorder) {
	queueWait := newHistogramSnapshot(queueWaitBuckets)
	ciDuration := newHistogramSnapshot(ciDurationBuckets)
	timeToMerge := newHistogramSnapshot(timeToMergeBucket)

	for _, it := range completed30d {
		if it.State != "MERGED" || !it.MergedByQueue {
			continue
		}
		if sec := it.WaitTimeSec(); sec != nil {
			queueWait.observe(float64(*sec))
		}
		if sec := it.CITimeSec(); sec != nil {
			ciDuration.observe(float64(*sec))
		}
		if sec := it.LeadTimeSec(); sec != nil {
			timeToMerge.observe(float64(*sec))
		}
	}

	writePrometheusHistogram(b,
		"mergerail_queue_wait_seconds",
		"SLO histogram of pull request queue wait time before promotion in seconds (30d).",
		queueWait,
	)
	writePrometheusHistogram(b,
		"mergerail_ci_duration_seconds",
		"SLO histogram of pull request CI verification duration in seconds (30d).",
		ciDuration,
	)
	writePrometheusHistogram(b,
		"mergerail_time_to_merge_seconds",
		"SLO histogram of end-to-end pull request time to merge in seconds (30d).",
		timeToMerge,
	)
	writePrometheusHistogram(b,
		"mergerail_webhook_processing_seconds",
		"SLO histogram of inbound webhook HTTP processing duration in seconds.",
		slo.snapshotWebhook(),
	)
}

func writePrometheusHistogram(b *strings.Builder, name, help string, h histogramSnapshot) {
	fmt.Fprintf(b, "# HELP %s %s\n", name, help)
	fmt.Fprintf(b, "# TYPE %s histogram\n", name)
	for i, bound := range h.buckets {
		fmt.Fprintf(b, "%s_bucket{le=\"%s\"} %d\n", name, strconv.FormatFloat(bound, 'f', -1, 64), h.counts[i])
	}
	fmt.Fprintf(b, "%s_bucket{le=\"+Inf\"} %d\n", name, h.count)
	fmt.Fprintf(b, "%s_sum %s\n", name, strconv.FormatFloat(h.sum, 'f', -1, 64))
	fmt.Fprintf(b, "%s_count %d\n", name, h.count)
}
