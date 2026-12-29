package scheduler

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/businessid"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/telemetry"
)

const (
	defaultSchedulerLeaseKey = "scheduler:leader"
	defaultSchedulerLeaseTTL = 30 * time.Second
)

// LeaderStatus describes this instance's single-writer HA lease state.
type LeaderStatus struct {
	InstanceID   string
	LeaseKey     string
	IsLeader     bool
	FencingToken int64
	HolderID     string
	ExpiresAt    time.Time
}

type leaseCoordinator struct {
	mu           sync.RWMutex
	enabled      bool
	leaseKey     string
	instanceID   string
	ttl          time.Duration
	isLeader     bool
	fencingToken int64
	holderID     string
	expiresAt    time.Time
}

func newLeaseCoordinator() *leaseCoordinator {
	host, _ := os.Hostname()
	id, err := businessid.New()
	if err != nil {
		id = "instance-local"
	}
	instanceID := id
	if strings.TrimSpace(host) != "" {
		instanceID = strings.TrimSpace(host) + "-" + id
	}
	return &leaseCoordinator{
		enabled:    false,
		leaseKey:   defaultSchedulerLeaseKey,
		instanceID: instanceID,
		ttl:        defaultSchedulerLeaseTTL,
	}
}

// WithLeaderLease configures single-writer HA leader lease identity and TTL for the scheduler engine.
func (e *Engine) WithLeaderLease(instanceID string, ttl time.Duration) *Engine {
	if e.lease == nil {
		e.lease = newLeaseCoordinator()
	}
	e.lease.mu.Lock()
	if strings.TrimSpace(instanceID) != "" {
		e.lease.instanceID = strings.TrimSpace(instanceID)
	}
	if ttl > 0 {
		e.lease.ttl = ttl
	}
	e.lease.enabled = true
	e.lease.mu.Unlock()
	return e
}

// WithTracer attaches an optional OpenTelemetry tracer to instrument scheduler tick/batch/merge spans.
func (e *Engine) WithTracer(t *telemetry.Tracer) *Engine {
	e.tracer = t
	return e
}

// LeaderStatus returns the current leader lease ownership and fencing token state.
func (e *Engine) LeaderStatus() LeaderStatus {
	if e == nil || e.lease == nil {
		return LeaderStatus{IsLeader: true}
	}
	e.lease.mu.RLock()
	defer e.lease.mu.RUnlock()
	if !e.lease.enabled {
		return LeaderStatus{
			InstanceID: e.lease.instanceID,
			LeaseKey:   e.lease.leaseKey,
			IsLeader:   true,
			HolderID:   e.lease.instanceID,
		}
	}
	return LeaderStatus{
		InstanceID:   e.lease.instanceID,
		LeaseKey:     e.lease.leaseKey,
		IsLeader:     e.lease.isLeader,
		FencingToken: e.lease.fencingToken,
		HolderID:     e.lease.holderID,
		ExpiresAt:    e.lease.expiresAt,
	}
}

// EnsureLeaderLease acquires or renews the single-writer scheduler lease and returns true
// only when this instance currently holds a valid fenced leadership lease.
// When the store does not implement store.LeaseStore (e.g. legacy mock), returns true.
func (e *Engine) EnsureLeaderLease(ctx context.Context) bool {
	ls, ok := e.store.(store.LeaseStore)
	if !ok || e.lease == nil {
		return true
	}
	e.lease.mu.RLock()
	enabled := e.lease.enabled
	key := e.lease.leaseKey
	holder := e.lease.instanceID
	ttl := e.lease.ttl
	wasLeader := e.lease.isLeader
	e.lease.mu.RUnlock()
	if !enabled {
		return true
	}

	lease, acquired, err := ls.AcquireOrRenewLease(ctx, key, holder, ttl, e.now())
	if err != nil {
		e.logger.Warn("scheduler leader lease acquire/renew failed", "lease_key", key, "holder_id", holder, "error", err)
		e.lease.mu.Lock()
		e.lease.isLeader = false
		e.lease.mu.Unlock()
		return false
	}
	e.lease.mu.Lock()
	e.lease.isLeader = acquired
	e.lease.fencingToken = lease.FencingToken
	e.lease.holderID = lease.HolderID
	e.lease.expiresAt = lease.ExpiresAt
	e.lease.mu.Unlock()

	if acquired && !wasLeader {
		e.logger.Info("acquired scheduler leader lease",
			"lease_key", key, "holder_id", holder, "fencing_token", lease.FencingToken, "expires_at", lease.ExpiresAt)
	} else if !acquired && wasLeader {
		e.logger.Warn("lost scheduler leader lease to peer replica",
			"lease_key", key, "holder_id", holder, "current_holder", lease.HolderID, "fencing_token", lease.FencingToken)
	}
	return acquired
}

// CheckFencingToken verifies against persistent storage that this instance still holds its
// recorded fencing token before committing sensitive scheduler mutations.
func (e *Engine) CheckFencingToken(ctx context.Context) bool {
	ls, ok := e.store.(store.LeaseStore)
	if !ok || e.lease == nil {
		return true
	}
	e.lease.mu.RLock()
	enabled := e.lease.enabled
	key := e.lease.leaseKey
	holder := e.lease.instanceID
	token := e.lease.fencingToken
	isLeader := e.lease.isLeader
	e.lease.mu.RUnlock()
	if !enabled {
		return true
	}
	if !isLeader || token <= 0 {
		return e.EnsureLeaderLease(ctx)
	}
	valid, err := ls.CheckLeaseFencing(ctx, key, holder, token, e.now())
	if err != nil {
		e.logger.Warn("check scheduler lease fencing failed", "lease_key", key, "error", err)
		return false
	}
	if !valid {
		return e.EnsureLeaderLease(ctx)
	}
	return true
}

func (e *Engine) leaseHeartbeatLoop(ctx context.Context) {
	if _, ok := e.store.(store.LeaseStore); !ok || e.lease == nil {
		return
	}
	e.lease.mu.RLock()
	ttl := e.lease.ttl
	e.lease.mu.RUnlock()
	interval := max(ttl/3, time.Second)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = e.EnsureLeaderLease(ctx)
		}
	}
}

func (e *Engine) releaseLeaderLease() {
	ls, ok := e.store.(store.LeaseStore)
	if !ok || e.lease == nil {
		return
	}
	e.lease.mu.RLock()
	key := e.lease.leaseKey
	holder := e.lease.instanceID
	wasLeader := e.lease.isLeader
	e.lease.mu.RUnlock()
	if !wasLeader {
		return
	}
	relCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := ls.ReleaseLease(relCtx, key, holder); err != nil {
		e.logger.Warn("release scheduler leader lease failed", "lease_key", key, "error", err)
	}
	e.lease.mu.Lock()
	e.lease.isLeader = false
	e.lease.mu.Unlock()
}

func (e *Engine) startSpan(ctx context.Context, name string, attrs ...telemetry.Attribute) (context.Context, *telemetry.Span) {
	if e == nil || !e.tracer.Enabled() {
		return ctx, nil
	}
	return e.tracer.Start(ctx, name, telemetry.SpanKindInternal, attrs...)
}
