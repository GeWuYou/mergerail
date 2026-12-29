// Package telemetry implements opt-in, zero-dependency OpenTelemetry tracing with W3C TraceContext
// propagation and OTLP/HTTP JSON or stdout span export.
package telemetry

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/identifier"
)

// SpanKind represents an OpenTelemetry span kind enum value.
type SpanKind int

// Standard OTLP SpanKind enum values.
const (
	SpanKindInternal SpanKind = 1
	SpanKindServer   SpanKind = 2
	SpanKindClient   SpanKind = 3
)

// Config configures the opt-in MergeRail OpenTelemetry tracer.
type Config struct {
	Enabled     bool
	Endpoint    string
	ServiceName string
	SampleRate  float64
	Protocol    string // "otlphttp" | "stdout"
	HTTPClient  *http.Client
	Stdout      io.Writer
	Logger      *slog.Logger
}

// Attribute represents one typed key-value span attribute.
type Attribute struct {
	Key   string
	Value any
}

// StringAttr builds a string span attribute.
func StringAttr(k, v string) Attribute { return Attribute{Key: k, Value: v} }

// IntAttr builds an integer span attribute.
func IntAttr(k string, v int) Attribute { return Attribute{Key: k, Value: int64(v)} }

// Int64Attr builds an int64 span attribute.
func Int64Attr(k string, v int64) Attribute { return Attribute{Key: k, Value: v} }

// BoolAttr builds a boolean span attribute.
func BoolAttr(k string, v bool) Attribute { return Attribute{Key: k, Value: v} }

// SpanContext holds W3C TraceContext identity for propagation across process boundaries.
type SpanContext struct {
	TraceID    string // 32 lowercase hex chars
	SpanID     string // 16 lowercase hex chars
	TraceFlags byte   // bit 0 = sampled
	TraceState string
}

// IsValid reports whether TraceID and SpanID are non-empty valid hex identifiers.
func (sc SpanContext) IsValid() bool {
	return len(sc.TraceID) == 32 && len(sc.SpanID) == 16 &&
		sc.TraceID != "00000000000000000000000000000000" &&
		sc.SpanID != "0000000000000000"
}

// IsSampled reports whether the W3C sampled bit is set.
func (sc SpanContext) IsSampled() bool {
	return sc.TraceFlags&0x01 == 0x01
}

// FormatTraceparent formats a W3C traceparent header value.
func (sc SpanContext) FormatTraceparent() string {
	if !sc.IsValid() {
		return ""
	}
	flags := "00"
	if sc.IsSampled() {
		flags = "01"
	}
	return "00-" + sc.TraceID + "-" + sc.SpanID + "-" + flags
}

// ParseTraceparent parses a W3C traceparent header (`00-<traceid>-<spanid>-<flags>`).
func ParseTraceparent(header string) (SpanContext, bool) {
	parts := strings.Split(strings.TrimSpace(header), "-")
	if len(parts) < 4 || parts[0] != "00" {
		return SpanContext{}, false
	}
	traceID := strings.ToLower(parts[1])
	spanID := strings.ToLower(parts[2])
	flagsHex := strings.ToLower(parts[3])
	if len(traceID) != 32 || len(spanID) != 16 || len(flagsHex) != 2 {
		return SpanContext{}, false
	}
	if _, err := hex.DecodeString(traceID); err != nil {
		return SpanContext{}, false
	}
	if _, err := hex.DecodeString(spanID); err != nil {
		return SpanContext{}, false
	}
	flagBytes, err := hex.DecodeString(flagsHex)
	if err != nil || len(flagBytes) != 1 {
		return SpanContext{}, false
	}
	sc := SpanContext{
		TraceID:    traceID,
		SpanID:     spanID,
		TraceFlags: flagBytes[0],
	}
	return sc, sc.IsValid()
}

// SpanRecord is an immutable completed span exported to OTLP/HTTP or stdout.
type SpanRecord struct {
	TraceID      string
	SpanID       string
	ParentSpanID string
	Name         string
	Kind         SpanKind
	StartTime    time.Time
	EndTime      time.Time
	Attributes   []Attribute
	StatusCode   int // 0=unset, 1=ok, 2=error
	StatusMsg    string
}

// Span represents an active tracing span. Methods are nil-safe.
type Span struct {
	tracer       *Tracer
	ctx          SpanContext
	parentSpanID string
	name         string
	kind         SpanKind
	startTime    time.Time

	mu         sync.Mutex
	attrs      []Attribute
	statusCode int
	statusMsg  string
	ended      bool
}

// SpanContext returns the span's W3C context.
func (s *Span) SpanContext() SpanContext {
	if s == nil {
		return SpanContext{}
	}
	return s.ctx
}

// SetAttributes appends attributes to an active span.
func (s *Span) SetAttributes(attrs ...Attribute) {
	if s == nil || len(attrs) == 0 {
		return
	}
	s.mu.Lock()
	if !s.ended {
		s.attrs = append(s.attrs, attrs...)
	}
	s.mu.Unlock()
}

// RecordError marks the span status as error with the error message.
func (s *Span) RecordError(err error) {
	if s == nil || err == nil {
		return
	}
	s.mu.Lock()
	if !s.ended {
		s.statusCode = 2
		s.statusMsg = err.Error()
		s.attrs = append(s.attrs, StringAttr("exception.message", err.Error()))
	}
	s.mu.Unlock()
}

// SetOK marks the span status as OK if no error was recorded.
func (s *Span) SetOK() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if !s.ended && s.statusCode == 0 {
		s.statusCode = 1
	}
	s.mu.Unlock()
}

// End finalizes the span and enqueues it for export when sampled.
func (s *Span) End() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		return
	}
	s.ended = true
	rec := SpanRecord{
		TraceID:      s.ctx.TraceID,
		SpanID:       s.ctx.SpanID,
		ParentSpanID: s.parentSpanID,
		Name:         s.name,
		Kind:         s.kind,
		StartTime:    s.startTime,
		EndTime:      time.Now().UTC(),
		Attributes:   append([]Attribute(nil), s.attrs...),
		StatusCode:   s.statusCode,
		StatusMsg:    s.statusMsg,
	}
	sampled := s.ctx.IsSampled()
	tracer := s.tracer
	s.mu.Unlock()

	if tracer != nil && sampled {
		tracer.enqueue(rec)
	}
}

type spanCtxKey struct{}

// SpanContextFromContext returns the active W3C SpanContext stored in ctx, if any.
func SpanContextFromContext(ctx context.Context) (SpanContext, bool) {
	if ctx == nil {
		return SpanContext{}, false
	}
	sc, ok := ctx.Value(spanCtxKey{}).(SpanContext)
	return sc, ok && sc.IsValid()
}

// ContextWithSpanContext stores a W3C SpanContext in ctx.
func ContextWithSpanContext(ctx context.Context, sc SpanContext) context.Context {
	if !sc.IsValid() {
		return ctx
	}
	return context.WithValue(ctx, spanCtxKey{}, sc)
}

// Tracer creates and exports OpenTelemetry spans asynchronously.
type Tracer struct {
	enabled     bool
	serviceName string
	sampleRate  float64
	exporter    spanExporter
	logger      *slog.Logger

	mu        sync.RWMutex
	closed    bool
	ch        chan SpanRecord
	closeOnce sync.Once
	done      chan struct{}
}

type spanExporter interface {
	Export(ctx context.Context, serviceName string, spans []SpanRecord) error
}

// NewTracer constructs an opt-in Tracer. When cfg.Enabled is false, Start returns nil no-op spans.
func NewTracer(cfg Config) *Tracer {
	if !cfg.Enabled {
		return &Tracer{enabled: false}
	}
	svc := strings.TrimSpace(cfg.ServiceName)
	if svc == "" {
		svc = "mergerail"
	}
	rate := cfg.SampleRate
	if rate < 0 {
		rate = 0
	} else if rate > 1 {
		rate = 1
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	var exp spanExporter
	if strings.EqualFold(strings.TrimSpace(cfg.Protocol), "stdout") {
		out := cfg.Stdout
		if out == nil {
			out = os.Stdout
		}
		exp = &stdoutExporter{w: out}
	} else {
		client := cfg.HTTPClient
		if client == nil {
			client = &http.Client{Timeout: 5 * time.Second}
		}
		exp = &otlpHTTPExporter{
			endpoint: strings.TrimSpace(cfg.Endpoint),
			client:   client,
		}
	}
	t := &Tracer{
		enabled:     true,
		serviceName: svc,
		sampleRate:  rate,
		exporter:    exp,
		logger:      logger,
		ch:          make(chan SpanRecord, 1024),
		done:        make(chan struct{}),
	}
	go t.exportLoop()
	return t
}

// Enabled reports whether tracing is active.
func (t *Tracer) Enabled() bool {
	return t != nil && t.enabled
}

// Start begins a new span linked to any parent SpanContext in ctx.
func (t *Tracer) Start(ctx context.Context, name string, kind SpanKind, attrs ...Attribute) (context.Context, *Span) {
	if !t.Enabled() {
		return ctx, nil
	}
	parent, hasParent := SpanContextFromContext(ctx)
	traceID := newHexID(16)
	parentSpanID := ""
	var flags byte
	if hasParent {
		traceID = parent.TraceID
		parentSpanID = parent.SpanID
		flags = parent.TraceFlags
	} else if shouldSample(traceID, t.sampleRate) {
		flags = 0x01
	}
	sc := SpanContext{
		TraceID:    traceID,
		SpanID:     newHexID(8),
		TraceFlags: flags,
		TraceState: parent.TraceState,
	}
	sp := &Span{
		tracer:       t,
		ctx:          sc,
		parentSpanID: parentSpanID,
		name:         name,
		kind:         kind,
		startTime:    time.Now().UTC(),
		attrs:        append([]Attribute(nil), attrs...),
	}
	return ContextWithSpanContext(ctx, sc), sp
}

func (t *Tracer) enqueue(rec SpanRecord) {
	if !t.Enabled() {
		return
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if t.closed {
		return
	}
	select {
	case t.ch <- rec:
	default:
		// Never block hot paths when export buffer is saturated.
	}
}

// Shutdown flushes queued spans and stops the background export worker.
func (t *Tracer) Shutdown(ctx context.Context) error {
	if !t.Enabled() {
		return nil
	}
	t.closeOnce.Do(func() {
		t.mu.Lock()
		t.closed = true
		close(t.ch)
		t.mu.Unlock()
	})
	select {
	case <-t.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *Tracer) exportLoop() {
	defer close(t.done)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	batch := make([]SpanRecord, 0, 64)

	flush := func() {
		if len(batch) == 0 {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := t.exporter.Export(ctx, t.serviceName, batch)
		cancel()
		if err != nil {
			t.logger.Warn("otel span export failed", "count", len(batch), "error", err)
		}
		batch = batch[:0]
	}

	for {
		select {
		case rec, ok := <-t.ch:
			if !ok {
				flush()
				return
			}
			batch = append(batch, rec)
			if len(batch) >= 64 {
				flush()
			}
		case <-ticker.C:
			flush()
		}
	}
}

func newHexID(byteLen int) string {
	id, err := identifier.NewTraceHex(byteLen)
	if err != nil {
		return strings.Repeat("1", byteLen*2)
	}
	return id
}

func shouldSample(traceID string, rate float64) bool {
	if rate <= 0 {
		return false
	}
	if rate >= 1 {
		return true
	}
	raw, err := hex.DecodeString(traceID)
	if err != nil || len(raw) < 8 {
		return true
	}
	v := binary.BigEndian.Uint64(raw[len(raw)-8:])
	threshold := uint64(rate * float64(^uint64(0)))
	return v <= threshold
}
