package mcphttp

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/auth"
	"github.com/GeWuYou/mergerail/internal/realtime"
	"github.com/gin-gonic/gin"
)

const (
	mcpSSEHeartbeatInterval = 20 * time.Second
	mcpSSENotifBuffer       = 32
)

type mcpTopicCapability struct {
	topic realtime.Topic
	cap   auth.Capability
}

var mcpStreamTopicCapabilities = []mcpTopicCapability{
	{topic: realtime.TopicOverview, cap: auth.CapDashboardRead},
	{topic: realtime.TopicQueues, cap: auth.CapQueuesRead},
	{topic: realtime.TopicPolicies, cap: auth.CapPoliciesRead},
}

func allowedMCPTopicsForActor(actor *auth.Actor) map[realtime.Topic]bool {
	allowed := make(map[realtime.Topic]bool, len(mcpStreamTopicCapabilities))
	for _, entry := range mcpStreamTopicCapabilities {
		if auth.Authorize(actor, entry.cap) == nil {
			allowed[entry.topic] = true
		}
	}
	return allowed
}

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

// WithSSEHeartbeat overrides the GET /mcp SSE heartbeat and revalidation interval (primarily for tests).
func (h *Handler) WithSSEHeartbeat(d time.Duration) *Handler {
	if d > 0 {
		h.sseHeartbeat = d
	}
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
	actor, sid, ok := h.validateMCPSSERequest(c)
	if !ok {
		return
	}
	allowedTopics := allowedMCPTopicsForActor(actor)
	if len(allowedTopics) == 0 && sid == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": "forbidden", "message": "at least one streamable read capability required"})
		return
	}

	rc := http.NewResponseController(c.Writer)
	_ = rc.SetWriteDeadline(time.Time{})

	sessionCh, unreg := h.sseHub.register(sid)
	defer unreg()

	brokerEvents, unsubBroker := h.subscribeMCPBroker(actor, allowedTopics)
	defer unsubBroker()

	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("Cache-Control", "no-store")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	if !writeMCPSSEFrame(c, rc, []byte(": connected\n\n")) {
		return
	}

	h.streamMCPSSELoop(c, rc, sid, actor, allowedTopics, sessionCh, brokerEvents)
}

func (h *Handler) validateMCPSSERequest(c *gin.Context) (*auth.Actor, string, bool) {
	if !h.applyOriginGuard(c) {
		return nil, "", false
	}
	actor, ok := h.authenticateMCP(c)
	if !ok {
		return nil, "", false
	}
	if !validateProtocolVersionHeader(c) {
		return nil, "", false
	}
	if !acceptsSSE(c.GetHeader("Accept")) {
		c.Header("Allow", "POST, GET, DELETE, OPTIONS")
		c.JSON(http.StatusNotAcceptable, gin.H{
			"error":   "not_acceptable",
			"message": "GET /mcp requires Accept: text/event-stream",
		})
		return nil, "", false
	}
	sid := strings.TrimSpace(c.GetHeader("Mcp-Session-Id"))
	if sid == "" {
		return actor, "", true
	}
	sess, valid := h.sessions.validateAndTouch(sid, actor, h.now())
	if !valid {
		c.JSON(http.StatusNotFound, gin.H{"error": "session_not_found", "message": "unknown or expired MCP session"})
		return nil, "", false
	}
	c.Header("Mcp-Session-Id", sess.id)
	if sess.protocolVersion != "" {
		c.Header("MCP-Protocol-Version", sess.protocolVersion)
	}
	return actor, sid, true
}

const mcpSSEWriteTimeout = 10 * time.Second

func writeMCPSSEFrame(c *gin.Context, rc *http.ResponseController, frame []byte) bool {
	if rc != nil {
		_ = rc.SetWriteDeadline(time.Now().Add(mcpSSEWriteTimeout))
		defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
	}
	if _, err := c.Writer.Write(frame); err != nil {
		return false
	}
	if rc != nil {
		if err := rc.Flush(); err != nil {
			return false
		}
	}
	return true
}

func writeMCPSSEEvent(c *gin.Context, rc *http.ResponseController, data []byte) bool {
	if rc != nil {
		_ = rc.SetWriteDeadline(time.Now().Add(mcpSSEWriteTimeout))
		defer func() { _ = rc.SetWriteDeadline(time.Time{}) }()
	}
	if _, err := c.Writer.Write([]byte("event: message\ndata: ")); err != nil {
		return false
	}
	if _, err := c.Writer.Write(data); err != nil {
		return false
	}
	if _, err := c.Writer.Write([]byte("\n\n")); err != nil {
		return false
	}
	if rc != nil {
		if err := rc.Flush(); err != nil {
			return false
		}
	}
	return true
}

func (h *Handler) subscribeMCPBroker(actor *auth.Actor, allowed map[realtime.Topic]bool) (<-chan []realtime.Topic, func()) {
	if h.broker == nil || len(allowed) == 0 {
		return nil, func() {}
	}
	var (
		sub *realtime.Subscriber
		err error
	)
	if actor != nil && actor.UserID != "" {
		sub, err = h.broker.SubscribeForUser(actor.UserID, allowed)
	} else {
		sub, err = h.broker.Subscribe(allowed)
	}
	if err != nil {
		return nil, func() {}
	}
	return sub.Events(), func() { h.broker.Unsubscribe(sub) }
}

func (h *Handler) revalidateMCPSSEActor(c *gin.Context, sid string, initial *auth.Actor, initialTopics map[realtime.Topic]bool) bool {
	if h.authSvc == nil || !h.authSvc.AuthRequired() {
		return true
	}
	canonical := h.authSvc.CanonicalMCPResourceURL(c.Request)
	fresh, err := h.authSvc.RevalidateMCPRequest(c, canonical)
	if err != nil || fresh == nil {
		return false
	}
	if sid != "" {
		if _, valid := h.sessions.validateAndTouch(sid, fresh, h.now()); !valid {
			return false
		}
	}
	reqCtx := c.Request.Context()
	if initial != nil {
		if h.authSvc.RoleRank(reqCtx, fresh.Role) < h.authSvc.RoleRank(reqCtx, initial.Role) {
			return false
		}
		for _, capKey := range initial.Capabilities {
			if auth.Authorize(fresh, capKey) != nil {
				return false
			}
		}
	}
	freshAllowed := allowedMCPTopicsForActor(fresh)
	for topic := range initialTopics {
		if !freshAllowed[topic] {
			return false
		}
	}
	return true
}

func emitBrokerTopicsSSE(c *gin.Context, rc *http.ResponseController, topics []realtime.Topic, allowed map[realtime.Topic]bool) bool {
	filtered := make([]realtime.Topic, 0, len(topics))
	for _, t := range topics {
		if allowed[t] {
			filtered = append(filtered, t)
		}
	}
	for _, uri := range topicsToResourceURIs(filtered) {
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

func (h *Handler) streamMCPSSELoop(
	c *gin.Context,
	rc *http.ResponseController,
	sid string,
	initialActor *auth.Actor,
	allowedTopics map[realtime.Topic]bool,
	sessionCh <-chan []byte,
	brokerEvents <-chan []realtime.Topic,
) {
	interval := h.sseHeartbeat
	if interval <= 0 {
		interval = mcpSSEHeartbeatInterval
	}
	heartbeat := time.NewTicker(interval)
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
			if !open || !emitBrokerTopicsSSE(c, rc, topics, allowedTopics) {
				return
			}
		case <-heartbeat.C:
			if !h.revalidateMCPSSEActor(c, sid, initialActor, allowedTopics) {
				return
			}
			if !writeMCPSSEFrame(c, rc, []byte(": ping\n\n")) {
				return
			}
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
