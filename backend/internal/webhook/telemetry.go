package webhook

import (
	"time"

	"github.com/GeWuYou/mergerail/internal/telemetry"
)

// WithTracer attaches an optional OpenTelemetry tracer for webhook ingestion spans.
func (h *Handler) WithTracer(t *telemetry.Tracer) *Handler {
	h.tracer = t
	return h
}

// WithOnProcessed attaches an optional latency callback (e.g. Prometheus webhook SLO histogram).
func (h *Handler) WithOnProcessed(fn func(time.Duration)) *Handler {
	h.onProcessed = fn
	return h
}
