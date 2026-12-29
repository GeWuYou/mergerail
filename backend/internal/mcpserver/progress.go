package mcpserver

import (
	"context"
	"encoding/json"
)

// ProgressEvent represents an MCP notifications/progress heartbeat emitted during long-running tools.
type ProgressEvent struct {
	Token    any    `json:"progressToken"`
	Progress int    `json:"progress"`
	Total    *int   `json:"total,omitempty"`
	Message  string `json:"message,omitempty"`
}

// NotificationSink receives asynchronous JSON-RPC 2.0 notifications emitted during request execution.
type NotificationSink func(notificationJSON []byte)

type notifSinkCtxKey struct{}
type progressTokenCtxKey struct{}

// WithNotificationSink attaches a transport-level notification callback (stdio writer or SSE stream) to ctx.
func WithNotificationSink(ctx context.Context, sink NotificationSink) context.Context {
	if sink == nil {
		return ctx
	}
	return context.WithValue(ctx, notifSinkCtxKey{}, sink)
}

func withProgressToken(ctx context.Context, token any) context.Context {
	if token == nil {
		return ctx
	}
	return context.WithValue(ctx, progressTokenCtxKey{}, token)
}

// ReportProgress emits a JSON-RPC 2.0 `notifications/progress` message if a NotificationSink is attached.
func ReportProgress(ctx context.Context, progress int, message string) {
	sink, _ := ctx.Value(notifSinkCtxKey{}).(NotificationSink)
	if sink == nil {
		return
	}
	progressTok := ctx.Value(progressTokenCtxKey{})
	if progressTok == nil {
		progressTok = "mergerail-progress" //nolint:gosec // G101: default MCP progress label, not a credential
	}
	notif := map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/progress",
		"params": ProgressEvent{
			Token:    progressTok,
			Progress: progress,
			Message:  message,
		},
	}
	raw, err := marshalNoEscape(notif)
	if err != nil {
		return
	}
	sink(raw)
}

func extractProgressToken(rawParams json.RawMessage) any {
	if len(rawParams) == 0 {
		return nil
	}
	var env struct {
		Meta struct {
			ProgressToken any `json:"progressToken"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(rawParams, &env); err != nil {
		return nil
	}
	return env.Meta.ProgressToken
}
