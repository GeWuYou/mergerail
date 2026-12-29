package telemetry

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	// HeaderTraceparent is the W3C Trace Context traceparent HTTP header name.
	HeaderTraceparent = "Traceparent"
	// HeaderTracestate is the W3C Trace Context tracestate HTTP header name.
	HeaderTracestate = "Tracestate"
)

// ExtractHTTP extracts a W3C SpanContext from HTTP headers into ctx.
func ExtractHTTP(ctx *http.Request) SpanContext {
	if ctx == nil {
		return SpanContext{}
	}
	sc, ok := ParseTraceparent(ctx.Header.Get(HeaderTraceparent))
	if !ok {
		return SpanContext{}
	}
	sc.TraceState = strings.TrimSpace(ctx.Header.Get(HeaderTracestate))
	return sc
}

// InjectHTTP writes W3C traceparent / tracestate headers onto an outbound HTTP request.
func InjectHTTP(req *http.Request, sc SpanContext) {
	if req == nil || !sc.IsValid() {
		return
	}
	req.Header.Set(HeaderTraceparent, sc.FormatTraceparent())
	if sc.TraceState != "" {
		req.Header.Set(HeaderTracestate, sc.TraceState)
	}
}

// GinMiddleware instruments incoming HTTP requests with W3C trace context extraction,
// server spans, and traceparent response header propagation.
func GinMiddleware(tracer *Tracer) gin.HandlerFunc {
	if !tracer.Enabled() {
		return func(c *gin.Context) { c.Next() }
	}
	return func(c *gin.Context) {
		baseCtx := c.Request.Context()
		if parent := ExtractHTTP(c.Request); parent.IsValid() {
			baseCtx = ContextWithSpanContext(baseCtx, parent)
		}
		route := c.FullPath()
		if route == "" {
			route = c.Request.URL.Path
		}
		spanName := c.Request.Method + " " + route
		ctx, span := tracer.Start(baseCtx, spanName, SpanKindServer,
			StringAttr("http.method", c.Request.Method),
			StringAttr("http.route", route),
		)
		c.Request = c.Request.WithContext(ctx)
		if span != nil {
			if tp := span.SpanContext().FormatTraceparent(); tp != "" {
				c.Writer.Header().Set(HeaderTraceparent, tp)
			}
		}
		c.Next()
		if span != nil {
			status := c.Writer.Status()
			span.SetAttributes(IntAttr("http.status_code", status))
			if status >= http.StatusInternalServerError {
				span.RecordError(fmt.Errorf("http %d", status))
			} else {
				span.SetOK()
			}
			span.End()
		}
	}
}

// TracingRoundTripper wraps an http.RoundTripper to create client spans and propagate W3C trace headers.
type TracingRoundTripper struct {
	Tracer *Tracer
	Base   http.RoundTripper
	Peer   string
}

// RoundTrip implements http.RoundTripper.
func (t *TracingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	if t == nil || !t.Tracer.Enabled() {
		return base.RoundTrip(req)
	}
	clone := req.Clone(req.Context())
	peer := t.Peer
	if peer == "" {
		peer = "forge"
	}
	ctx, span := t.Tracer.Start(clone.Context(), peer+" "+clone.Method+" "+clone.URL.Path, SpanKindClient,
		StringAttr("http.method", clone.Method),
		StringAttr("http.host", clone.URL.Host),
		StringAttr("peer.service", peer),
	)
	clone = clone.WithContext(ctx)
	if span != nil {
		InjectHTTP(clone, span.SpanContext())
	}
	resp, err := base.RoundTrip(clone)
	finishClientSpan(span, resp, err)
	return resp, err
}

func finishClientSpan(span *Span, resp *http.Response, err error) {
	if span == nil {
		return
	}
	defer span.End()
	if err != nil {
		span.RecordError(err)
		return
	}
	if resp == nil {
		return
	}
	span.SetAttributes(IntAttr("http.status_code", resp.StatusCode))
	if resp.StatusCode >= http.StatusInternalServerError {
		span.RecordError(fmt.Errorf("upstream http %d", resp.StatusCode))
		return
	}
	span.SetOK()
}

// WrapHTTPClient returns an HTTP client whose transport creates client spans and propagates W3C traceparent.
func WrapHTTPClient(base *http.Client, tracer *Tracer, peer string) *http.Client {
	if !tracer.Enabled() {
		return base
	}
	if base == nil {
		return &http.Client{
			Timeout:   30 * time.Second,
			Transport: &TracingRoundTripper{Tracer: tracer, Base: http.DefaultTransport, Peer: peer},
		}
	}
	cp := *base
	cp.Transport = &TracingRoundTripper{Tracer: tracer, Base: base.Transport, Peer: peer}
	return &cp
}
