// Package notify delivers asynchronous outbound operational notifications across webhooks and native channels.
package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store"
)

const (
	defaultQueueSize   = 64
	defaultHTTPTimeout = 5 * time.Second
	defaultMaxAttempts = 3
	defaultRetryBase   = 200 * time.Millisecond
	// SignatureHeader is the HTTP header carrying the HMAC-SHA256 payload signature.
	SignatureHeader = "X-MergeRail-Signature-256"
)

// Payload is the JSON body posted to the configured notification webhook endpoint.
type Payload struct {
	Event     string         `json:"event"`
	Timestamp time.Time      `json:"timestamp"`
	Summary   string         `json:"summary"`
	Details   map[string]any `json:"details,omitempty"`
}

// TestResult reports the outcome of a synchronous SendTest probe.
type TestResult struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code"`
	LatencyMs  int64  `json:"latency_ms"`
	Error      string `json:"error,omitempty"`
}

type deliveryJob struct {
	sendLegacy       bool
	dispatchChannels bool
	targetURL        string
	secret           string
	updateVersion    string
	payload          Payload
}

// WebhookNotifier delivers outbound operational notifications asynchronously
// over a bounded queue so scheduler and inbound webhook hot paths are never blocked.
type WebhookNotifier struct {
	customClient bool
	logger       *slog.Logger
	queue        chan deliveryJob

	mu                     sync.RWMutex
	client                 *http.Client
	allowlist              *hostAllowlist
	smtpTLSConfig          *tls.Config
	store                  store.Store
	url                    string
	secret                 string
	events                 map[string]bool
	sentUpdateVersions     map[string]bool
	inFlightUpdateVersions map[string]bool

	startOnce      sync.Once
	stopCh         chan struct{}
	stopOnce       sync.Once
	wg             sync.WaitGroup
	retryBaseDelay time.Duration
	controller     *deliveryController
}

// NewWebhookNotifier creates an async webhook notifier with a bounded queue and 5s HTTP timeout.
func NewWebhookNotifier(logger *slog.Logger, client *http.Client) *WebhookNotifier {
	return NewWebhookNotifierWithQueue(logger, client, defaultQueueSize)
}

// NewWebhookNotifierWithQueue creates an async webhook notifier with a custom queue size.
func NewWebhookNotifierWithQueue(logger *slog.Logger, client *http.Client, queueSize int) *WebhookNotifier {
	if logger == nil {
		logger = slog.Default()
	}
	hardened := hardenHTTPClient(client, nil)
	if queueSize <= 0 {
		queueSize = defaultQueueSize
	}
	return &WebhookNotifier{
		customClient:           client != nil,
		client:                 hardened,
		logger:                 logger,
		queue:                  make(chan deliveryJob, queueSize),
		events:                 make(map[string]bool),
		sentUpdateVersions:     make(map[string]bool),
		inFlightUpdateVersions: make(map[string]bool),
		stopCh:                 make(chan struct{}),
		retryBaseDelay:         defaultRetryBase,
		controller:             newDeliveryController(),
	}
}

// WithAllowedHosts configures an opt-in allowlist of hostnames, IPs, or CIDRs
// permitted to bypass default loopback/link-local/ULA SSRF blocking.
func (n *WebhookNotifier) WithAllowedHosts(hosts []string) *WebhookNotifier {
	if n == nil {
		return nil
	}
	al := parseHostAllowlist(hosts)
	n.mu.Lock()
	n.allowlist = al
	if !n.customClient {
		n.client = hardenHTTPClient(nil, al)
	}
	n.mu.Unlock()
	return n
}

func (n *WebhookNotifier) getClient() *http.Client {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.client
}

func (n *WebhookNotifier) getAllowlist() *hostAllowlist {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.allowlist
}

func (n *WebhookNotifier) getSMTPTLSConfig() *tls.Config {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.smtpTLSConfig
}

// WithStore attaches a persistence store so Notify also fans out to configured
// multi-channel destinations and records delivery outcomes in notification_deliveries.
func (n *WebhookNotifier) WithStore(st store.Store) *WebhookNotifier {
	if n == nil {
		return nil
	}
	n.mu.Lock()
	n.store = st
	n.mu.Unlock()
	return n
}

func (n *WebhookNotifier) getStore() store.Store {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.store
}

// NewHardenedHTTPClient constructs an SSRF-hardened *http.Client that blocks
// loopback, RFC1918 private, CGNAT, link-local, and ULA destinations (unless permitted
// by allowedHosts) and disables automatic HTTP redirects.
func NewHardenedHTTPClient(timeout time.Duration, allowedHosts []string) *http.Client {
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	cli := hardenHTTPClient(nil, parseHostAllowlist(allowedHosts))
	cli.Timeout = timeout
	return cli
}

func hardenHTTPClient(client *http.Client, allowlist *hostAllowlist) *http.Client {
	noRedirect := func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	if client != nil {
		cp := *client
		cp.CheckRedirect = noRedirect
		return &cp
	}
	dialer := &net.Dialer{
		Timeout:   3 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = safeDialContext(dialer, allowlist)
	return &http.Client{
		Timeout:       defaultHTTPTimeout,
		Transport:     tr,
		CheckRedirect: noRedirect,
	}
}

// Start launches the background delivery goroutine bound to ctx.
func (n *WebhookNotifier) Start(ctx context.Context) {
	n.startOnce.Do(func() {
		n.wg.Add(1)
		go func() {
			defer n.wg.Done()
			n.worker(ctx)
		}()
	})
}

// Close signals the background worker to stop.
func (n *WebhookNotifier) Close() {
	n.stopOnce.Do(func() {
		close(n.stopCh)
	})
}

// Wait signals the background worker to stop and waits for any in-flight delivery
// to finish cleanly until ctx expires.
func (n *WebhookNotifier) Wait(ctx context.Context) error {
	n.Close()
	done := make(chan struct{})
	go func() {
		n.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ApplySettings updates the active webhook URL, secret, and subscribed events live.
func (n *WebhookNotifier) ApplySettings(s domain.SystemSettings) {
	norm := s.Normalized()
	evMap := make(map[string]bool, len(norm.NotifyEvents))
	for _, ev := range norm.NotifyEvents {
		evMap[ev] = true
	}
	n.mu.Lock()
	n.url = norm.NotifyWebhookURL
	n.secret = norm.NotifyWebhookSecret
	n.events = evMap
	n.mu.Unlock()
}

// Notify enqueues a notification if the legacy webhook URL or a multi-channel store is configured.
// It never blocks; if the queue is full it drops the event and logs a warning.
func (n *WebhookNotifier) Notify(event, summary string, details map[string]any) {
	if n == nil {
		return
	}
	ev := strings.ToLower(strings.TrimSpace(event))
	n.mu.Lock()
	targetURL := n.url
	secret := n.secret
	sendLegacy := targetURL != "" && n.events[ev]
	hasStore := n.store != nil
	updateVersion, skip := n.reserveUpdateVersionLocked(sendLegacy || hasStore, ev, details)
	n.mu.Unlock()
	if skip || (!sendLegacy && !hasStore) {
		return
	}

	detailsCopy := make(map[string]any, len(details))
	maps.Copy(detailsCopy, details)

	job := deliveryJob{
		sendLegacy:       sendLegacy,
		dispatchChannels: hasStore,
		targetURL:        targetURL,
		secret:           secret,
		updateVersion:    updateVersion,
		payload: Payload{
			Event:     ev,
			Timestamp: time.Now().UTC(),
			Summary:   summary,
			Details:   detailsCopy,
		},
	}

	select {
	case n.queue <- job:
	default:
		if updateVersion != "" {
			n.mu.Lock()
			delete(n.inFlightUpdateVersions, updateVersion)
			n.mu.Unlock()
		}
		n.logger.Warn("notification webhook queue full; dropping event", "event", ev)
	}
}

func (n *WebhookNotifier) reserveUpdateVersionLocked(hasTarget bool, ev string, details map[string]any) (string, bool) {
	if !hasTarget || ev != domain.NotifyEventUpdateAvailable || details == nil {
		return "", false
	}
	v, ok := details["version"].(string)
	if !ok {
		return "", false
	}
	trimmed := strings.TrimSpace(v)
	if trimmed == "" {
		return "", false
	}
	if n.sentUpdateVersions[trimmed] || n.inFlightUpdateVersions[trimmed] {
		return "", true
	}
	n.inFlightUpdateVersions[trimmed] = true
	return trimmed, false
}

// SendTest synchronously posts a test notification using the current saved legacy settings.
func (n *WebhookNotifier) SendTest(ctx context.Context) (TestResult, error) {
	if n == nil {
		return TestResult{}, fmt.Errorf("%w: notifier unavailable", domain.ErrInvalidPolicy)
	}
	n.mu.RLock()
	targetURL := n.url
	secret := n.secret
	n.mu.RUnlock()

	if strings.TrimSpace(targetURL) == "" {
		return TestResult{}, fmt.Errorf("%w: notify_webhook_url is not configured", domain.ErrInvalidPolicy)
	}

	job := deliveryJob{
		sendLegacy: true,
		targetURL:  targetURL,
		secret:     secret,
		payload: Payload{
			Event:     "test",
			Timestamp: time.Now().UTC(),
			Summary:   "MergeRail test notification",
			Details: map[string]any{
				"source": "system_settings",
			},
		},
	}
	res := n.deliverLegacy(ctx, job)
	return res.toTestResult(), nil
}

// SignBody returns "sha256=<hex>" HMAC-SHA256 signature for body and secret.
func SignBody(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func (n *WebhookNotifier) worker(ctx context.Context) {
	digestTicker := time.NewTicker(5 * time.Second)
	defer digestTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			n.FlushDueDigests(context.Background(), true)
			return
		case <-n.stopCh:
			n.FlushDueDigests(context.Background(), true)
			return
		default:
		}
		select {
		case <-ctx.Done():
			n.FlushDueDigests(context.Background(), true)
			return
		case <-n.stopCh:
			n.FlushDueDigests(context.Background(), true)
			return
		case <-digestTicker.C:
			n.FlushDueDigests(ctx, false)
		case job := <-n.queue:
			n.processJob(ctx, job)
		}
	}
}

func (n *WebhookNotifier) processJob(ctx context.Context, job deliveryJob) {
	succeeded := 0
	defer func() {
		if job.updateVersion != "" {
			n.mu.Lock()
			delete(n.inFlightUpdateVersions, job.updateVersion)
			if succeeded > 0 {
				n.sentUpdateVersions[job.updateVersion] = true
			}
			n.mu.Unlock()
		}
	}()
	if job.sendLegacy {
		res := n.deliverLegacy(ctx, job)
		if res.OK {
			succeeded++
		} else {
			n.logger.Warn("notification webhook delivery failed",
				"event", job.payload.Event,
				"status_code", res.StatusCode,
				"latency_ms", res.LatencyMs,
				"error", res.Error,
			)
		}
		if n.getStore() != nil {
			legacyCh := domain.NotificationChannel{
				Name: "legacy_webhook",
				Kind: domain.NotifyKindGenericWebhook,
			}
			n.recordDelivery(ctx, legacyCh, job.payload, res)
		}
	}
	if job.dispatchChannels {
		succeeded += n.dispatchDBChannels(ctx, job.payload)
	}
}
