package webhook

import (
	"container/list"
	"math"
	"strings"
	"sync"
	"time"
)

const (
	defaultWebhookRatePerSec   = 10.0
	defaultWebhookRateBurst    = 60
	webhookRateMaxBuckets      = 4096
	defaultSigAlertDedupWindow = 5 * time.Minute
	maxSigAlertKeys            = 512
)

type tokenBucket struct {
	key        string
	tokens     float64
	lastRefill time.Time
}

// ipRateLimiter implements a bounded per-IP token-bucket rate limiter with LRU eviction.
type ipRateLimiter struct {
	mu         sync.Mutex
	rate       float64
	burst      int
	maxBuckets int
	buckets    map[string]*list.Element
	order      *list.List
}

func newIPRateLimiter(ratePerSec float64, burst int) *ipRateLimiter {
	if ratePerSec <= 0 || burst <= 0 {
		return nil
	}
	return &ipRateLimiter{
		rate:       ratePerSec,
		burst:      burst,
		maxBuckets: webhookRateMaxBuckets,
		buckets:    make(map[string]*list.Element),
		order:      list.New(),
	}
}

func (rl *ipRateLimiter) Allow(ip string, now time.Time) (bool, int) {
	if rl == nil || rl.rate <= 0 || rl.burst <= 0 {
		return true, 0
	}
	key := strings.TrimSpace(ip)
	if key == "" {
		key = "unknown"
	}

	rl.mu.Lock()
	defer rl.mu.Unlock()

	if rl.buckets == nil {
		rl.buckets = make(map[string]*list.Element)
	}
	if rl.order == nil {
		rl.order = list.New()
	}

	if elem, exists := rl.buckets[key]; exists {
		bucket := elem.Value.(*tokenBucket)
		if elapsed := now.Sub(bucket.lastRefill).Seconds(); elapsed > 0 {
			bucket.tokens = math.Min(float64(rl.burst), bucket.tokens+elapsed*rl.rate)
			bucket.lastRefill = now
		}
		rl.order.MoveToFront(elem)
		if bucket.tokens >= 1.0 {
			bucket.tokens -= 1.0
			return true, 0
		}
		retrySec := int(math.Ceil((1.0 - bucket.tokens) / rl.rate))
		if retrySec < 1 {
			retrySec = 1
		}
		return false, retrySec
	}

	maxBuckets := rl.maxBuckets
	if maxBuckets <= 0 {
		maxBuckets = webhookRateMaxBuckets
	}
	for len(rl.buckets) >= maxBuckets {
		oldest := rl.order.Back()
		if oldest == nil {
			break
		}
		b := oldest.Value.(*tokenBucket)
		delete(rl.buckets, b.key)
		rl.order.Remove(oldest)
	}

	bucket := &tokenBucket{
		key:        key,
		tokens:     float64(rl.burst) - 1.0,
		lastRefill: now,
	}
	rl.buckets[key] = rl.order.PushFront(bucket)
	return true, 0
}

func (h *Handler) allowRequest(ip string) (bool, int) {
	if h.rateLimiter == nil {
		return true, 0
	}
	return h.rateLimiter.Allow(ip, h.currentTime())
}

func (h *Handler) currentTime() time.Time {
	if h.now != nil {
		return h.now()
	}
	return time.Now().UTC()
}

func (h *Handler) shouldNotifySignatureError(ip string) bool {
	window := h.sigAlertWindow
	if window <= 0 {
		return true
	}
	key := strings.TrimSpace(ip)
	if key == "" {
		key = "unknown"
	}
	now := h.currentTime()

	h.sigAlertMu.Lock()
	defer h.sigAlertMu.Unlock()
	if h.sigAlertLast == nil {
		h.sigAlertLast = make(map[string]time.Time)
	}
	if last, ok := h.sigAlertLast[key]; ok && now.Sub(last) < window {
		return false
	}
	if len(h.sigAlertLast) >= maxSigAlertKeys {
		for k, ts := range h.sigAlertLast {
			if now.Sub(ts) >= window {
				delete(h.sigAlertLast, k)
			}
		}
		if len(h.sigAlertLast) >= maxSigAlertKeys {
			clear(h.sigAlertLast)
		}
	}
	h.sigAlertLast[key] = now
	return true
}
