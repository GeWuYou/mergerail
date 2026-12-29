package mcphttp

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/realtime"
	"github.com/gin-gonic/gin"
)

const (
	mcpSSEHeartbeatInterval = 20 * time.Second
	mcpSSENotifBuffer       = 32
)

type sseHub struct {
	mu          sync.Mutex
	bySessionID map[string]map[chan []byte]struct{}
}

func newSSEHub() *sseHub {
	return &sseHub{
		bySessionID: make(map[string]map[chan []byte]struct{}),
	}
}

func (hub *sseHub) register(sessionID string) (chan []byte, func()) {
	ch := make(chan []byte, mcpSSENotifBuffer)
	if sessionID == "" {
		return ch, func() {}
	}
	hub.mu.Lock()
	if hub.bySessionID[sessionID] == nil {
		hub.bySessionID[sessionID] = make(map[chan []byte]struct{})
	}
	hub.bySessionID[sessionID][ch] = struct{}{}
	hub.mu.Unlock()
	return ch, func() {
		hub.mu.Lock()
		if subs := hub.bySessionID[sessionID]; subs != nil {
			delete(subs, ch)
			if len(subs) == 0 {
				delete(hub.bySessionID, sessionID)
			}
		}
		hub.mu.Unlock()
	}
}

func (hub *sseHub) publish(sessionID string, payload []byte) {
	if hub == nil || sessionID == "" || len(payload) == 0 {
		return
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	for ch := range hub.bySessionID[sessionID] {
		select {
		case ch <- append([]byte(nil), payload...):
		default:
		}
	}
}

// WithRealtimeBroker attaches the realtime SSE invalidation broker so GET /mcp SSE streams
// push live notifications/resources/updated events when queue/policy state changes.
func (h *Handler) WithRealtimeBroker(broker *realtime.Broker) *Handler {
	h.broker = broker
	return h
}

func acceptsSSE(accept string) bool {
	if strings.TrimSpace(accept) == "" {
		return false
	}
	for _, part := range strings.Split(accept, ",") {
		media := strings.TrimSpace(part)
		if idx := strings.Index(media, ";"); idx >= 0 {
			media = strings.TrimSpace(media[:idx])
		}
		if strings.EqualFold(media, "text/event-stream") {
			return true
		}
	}
	return false
}

func (h *Handler) handleMCPGet(c *gin.Context) {
	sid, ok := h.validateMCPSSERequest(c)
	if !ok {
		return
	}
	rc := http.NewResponseController(c.Writer)
	_ = rc.SetWriteDeadline(time.Time{})

	sessionCh, unreg := h.sseHub.register(sid)
	defer unreg()

	brokerEvents, unsubBroker := h.subscribeMCPBroker()
	defer unsubBroker()

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	_, _ = c.Writer.Write([]byte(": connected\n\n"))
	_ = rc.Flush()

	h.streamMCPSSELoop(c, rc, sessionCh, brokerEvents)
}

func (h *Handler) validateMCPSSERequest(c *gin.Context) (string, bool) {
	if !h.applyOriginGuard(c) {
		return "", false
	}
	actor, ok := h.authenticateMCP(c)
	if !ok {
		return "", false
	}
	if !validateProtocolVersionHeader(c) {
		return "", false
	}
	if !acceptsSSE(c.GetHeader("Accept")) {
		c.Header("Allow", "POST, GET, DELETE, OPTIONS")
		c.JSON(http.StatusNotAcceptable, gin.H{
			"error":   "not_acceptable",
			"message": "GET /mcp requires Accept: text/event-stream",
		})
		return "", false
	}
	sid := strings.TrimSpace(c.GetHeader("Mcp-Session-Id"))
	if sid == "" {
		return "", true
	}
	sess, valid := h.sessions.validateAndTouch(sid, actor, h.now())
	if !valid {
		c.JSON(http.StatusNotFound, gin.H{"error": "session_not_found", "message": "unknown or expired MCP session"})
		return "", false
	}
	c.Header("Mcp-Session-Id", sess.id)
	if sess.protocolVersion != "" {
		c.Header("MCP-Protocol-Version", sess.protocolVersion)
	}
	return sid, true
}

func writeMCPSSEEvent(c *gin.Context, rc *http.ResponseController, data []byte) bool {
	if _, err := c.Writer.Write([]byte("event: message\ndata: ")); err != nil {
		return false
	}
	if _, err := c.Writer.Write(data); err != nil {
		return false
	}
	if _, err := c.Writer.Write([]byte("\n\n")); err != nil {
		return false
	}
	_ = rc.Flush()
	return true
}

func (h *Handler) subscribeMCPBroker() (<-chan []realtime.Topic, func()) {
	if h.broker == nil {
		return nil, func() {}
	}
	sub, err := h.broker.Subscribe(map[realtime.Topic]bool{
		realtime.TopicOverview: true,
		realtime.TopicQueues:   true,
		realtime.TopicPolicies: true,
	})
	if err != nil {
		return nil, func() {}
	}
	return sub.Events(), func() { h.broker.Unsubscribe(sub) }
}

func emitBrokerTopicsSSE(c *gin.Context, rc *http.ResponseController, topics []realtime.Topic) bool {
	for _, uri := range topicsToResourceURIs(topics) {
		notif, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"method":  "notifications/resources/updated",
			"params":  map[string]string{"uri": uri},
		})
		if err == nil && !writeMCPSSEEvent(c, rc, notif) {
			return false
		}
	}
	return true
}

func (h *Handler) streamMCPSSELoop(c *gin.Context, rc *http.ResponseController, sessionCh <-chan []byte, brokerEvents <-chan []realtime.Topic) {
	heartbeat := time.NewTicker(mcpSSEHeartbeatInterval)
	defer heartbeat.Stop()

	reqCtx := c.Request.Context()
	for {
		select {
		case <-reqCtx.Done():
			return
		case payload := <-sessionCh:
			if !writeMCPSSEEvent(c, rc, payload) {
				return
			}
		case topics, open := <-brokerEvents:
			if !open || !emitBrokerTopicsSSE(c, rc, topics) {
				return
			}
		case <-heartbeat.C:
			if _, err := c.Writer.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			_ = rc.Flush()
		}
	}
}

func topicsToResourceURIs(topics []realtime.Topic) []string {
	out := make([]string, 0, len(topics))
	for _, t := range topics {
		switch t {
		case realtime.TopicOverview:
			out = append(out, "mergerail://overview")
		case realtime.TopicQueues:
			out = append(out, "mergerail://queues")
		case realtime.TopicPolicies:
			out = append(out, "mergerail://policy/global")
		}
	}
	return out
}
