package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
)

type otlpExportRequest struct {
	ResourceSpans []otlpResourceSpans `json:"resourceSpans"`
}

type otlpResourceSpans struct {
	Resource   otlpResource     `json:"resource"`
	ScopeSpans []otlpScopeSpans `json:"scopeSpans"`
}

type otlpResource struct {
	Attributes []otlpKeyValue `json:"attributes"`
}

type otlpScopeSpans struct {
	Scope otlpScope  `json:"scope"`
	Spans []otlpSpan `json:"spans"`
}

type otlpScope struct {
	Name string `json:"name"`
}

type otlpSpan struct {
	TraceID           string         `json:"traceId"`
	SpanID            string         `json:"spanId"`
	ParentSpanID      string         `json:"parentSpanId,omitempty"`
	Name              string         `json:"name"`
	Kind              int            `json:"kind"`
	StartTimeUnixNano string         `json:"startTimeUnixNano"`
	EndTimeUnixNano   string         `json:"endTimeUnixNano"`
	Attributes        []otlpKeyValue `json:"attributes,omitempty"`
	Status            otlpStatus     `json:"status"`
}

type otlpStatus struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

type otlpKeyValue struct {
	Key   string       `json:"key"`
	Value otlpAnyValue `json:"value"`
}

type otlpAnyValue struct {
	StringValue *string `json:"stringValue,omitempty"`
	IntValue    *string `json:"intValue,omitempty"`
	BoolValue   *bool   `json:"boolValue,omitempty"`
}

func buildOTLPPayload(serviceName string, spans []SpanRecord) ([]byte, error) {
	outSpans := make([]otlpSpan, 0, len(spans))
	for _, s := range spans {
		attrs := make([]otlpKeyValue, 0, len(s.Attributes))
		for _, a := range s.Attributes {
			attrs = append(attrs, toOTLPAttr(a))
		}
		outSpans = append(outSpans, otlpSpan{
			TraceID:           s.TraceID,
			SpanID:            s.SpanID,
			ParentSpanID:      s.ParentSpanID,
			Name:              s.Name,
			Kind:              int(s.Kind),
			StartTimeUnixNano: strconv.FormatInt(s.StartTime.UnixNano(), 10),
			EndTimeUnixNano:   strconv.FormatInt(s.EndTime.UnixNano(), 10),
			Attributes:        attrs,
			Status: otlpStatus{
				Code:    s.StatusCode,
				Message: s.StatusMsg,
			},
		})
	}
	req := otlpExportRequest{
		ResourceSpans: []otlpResourceSpans{
			{
				Resource: otlpResource{
					Attributes: []otlpKeyValue{toOTLPAttr(StringAttr("service.name", serviceName))},
				},
				ScopeSpans: []otlpScopeSpans{
					{
						Scope: otlpScope{Name: "github.com/GeWuYou/mergerail"},
						Spans: outSpans,
					},
				},
			},
		},
	}
	return json.Marshal(req)
}

func toOTLPAttr(a Attribute) otlpKeyValue {
	kv := otlpKeyValue{Key: a.Key}
	switch v := a.Value.(type) {
	case string:
		kv.Value.StringValue = &v
	case int:
		s := strconv.Itoa(v)
		kv.Value.IntValue = &s
	case int64:
		s := strconv.FormatInt(v, 10)
		kv.Value.IntValue = &s
	case bool:
		b := v
		kv.Value.BoolValue = &b
	default:
		s := fmt.Sprint(v)
		kv.Value.StringValue = &s
	}
	return kv
}

type otlpHTTPExporter struct {
	endpoint string
	client   *http.Client
}

func (e *otlpHTTPExporter) Export(ctx context.Context, serviceName string, spans []SpanRecord) error {
	if e.endpoint == "" {
		return nil
	}
	body, err := buildOTLPPayload(serviceName, spans)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(body)) //nolint:gosec // G704: operator-configured OTLP collector endpoint validated in config
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.client.Do(req) //nolint:gosec // G704: operator-configured OTLP collector endpoint validated in config
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("otlp endpoint returned HTTP %d", resp.StatusCode)
	}
	return nil
}

type stdoutExporter struct {
	mu sync.Mutex
	w  io.Writer
}

func (e *stdoutExporter) Export(_ context.Context, serviceName string, spans []SpanRecord) error {
	body, err := buildOTLPPayload(serviceName, spans)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err = fmt.Fprintln(e.w, string(body))
	return err
}
