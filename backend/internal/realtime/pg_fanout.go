package realtime

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GeWuYou/mergerail/internal/identifier"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// DefaultPGFanoutChannel is the default PostgreSQL LISTEN/NOTIFY channel for cross-replica SSE fanout.
const DefaultPGFanoutChannel = "mergerail_realtime_topics"

const (
	pgFanoutOutboxCap    = 256
	pgFanoutMinBackoff   = 500 * time.Millisecond
	pgFanoutMaxBackoff   = 15 * time.Second
	pgFanoutCloseTimeout = 2 * time.Second
)

var validPGChannelRegex = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

var knownTopicsSet = func() map[Topic]struct{} {
	m := make(map[Topic]struct{}, len(allTopics))
	for _, t := range allTopics {
		m[t] = struct{}{}
	}
	return m
}()

// PGFanoutConfig configures PostgreSQL LISTEN/NOTIFY fanout between MergeRail HA replicas.
type PGFanoutConfig struct {
	DSN        string
	Channel    string
	InstanceID string
	Logger     *slog.Logger
}

type pgFanoutPayload struct {
	Origin string   `json:"origin"`
	Topics []string `json:"topics"`
}

type pgListenConn interface {
	Listen(ctx context.Context, channel string) error
	WaitForNotification(ctx context.Context) (string, error)
	Close(ctx context.Context) error
}

type pgNotifyConn interface {
	Notify(ctx context.Context, channel, payload string) error
	Close(ctx context.Context) error
}

type realPGListenConn struct {
	db   *sql.DB
	conn *sql.Conn
}

func (c *realPGListenConn) Listen(ctx context.Context, channel string) error {
	if _, err := c.conn.ExecContext(ctx, "SELECT set_config('mergerail.listen_channel', $1, false)", channel); err != nil {
		return err
	}
	_, err := c.conn.ExecContext(ctx, "DO $$ BEGIN EXECUTE format('LISTEN %I', current_setting('mergerail.listen_channel')); END $$")
	return err
}

func (c *realPGListenConn) WaitForNotification(ctx context.Context) (string, error) {
	var payload string
	err := c.conn.Raw(func(driverConn any) error {
		stdConn, ok := driverConn.(*stdlib.Conn)
		if !ok {
			return errors.New("unexpected pgx stdlib driver connection")
		}
		n, waitErr := stdConn.Conn().WaitForNotification(ctx)
		if waitErr != nil {
			return waitErr
		}
		if n != nil {
			payload = n.Payload
		}
		return nil
	})
	return payload, err
}

func (c *realPGListenConn) Close(_ context.Context) error {
	var firstErr error
	if c.conn != nil {
		if err := c.conn.Close(); err != nil {
			firstErr = err
		}
	}
	if c.db != nil {
		if err := c.db.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

type realPGNotifyConn struct {
	db   *sql.DB
	conn *sql.Conn
}

func (c *realPGNotifyConn) Notify(ctx context.Context, channel, payload string) error {
	_, err := c.conn.ExecContext(ctx, "SELECT pg_notify($1, $2)", channel, payload)
	return err
}

func (c *realPGNotifyConn) Close(_ context.Context) error {
	var firstErr error
	if c.conn != nil {
		if err := c.conn.Close(); err != nil {
			firstErr = err
		}
	}
	if c.db != nil {
		if err := c.db.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func openPinnedPGConn(ctx context.Context, dsn string) (*sql.DB, *sql.Conn, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, nil, err
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return db, conn, nil
}

func defaultDialListener(ctx context.Context, dsn string) (pgListenConn, error) {
	db, conn, err := openPinnedPGConn(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &realPGListenConn{db: db, conn: conn}, nil
}

func defaultDialPublisher(ctx context.Context, dsn string) (pgNotifyConn, error) {
	db, conn, err := openPinnedPGConn(ctx, dsn)
	if err != nil {
		return nil, err
	}
	return &realPGNotifyConn{db: db, conn: conn}, nil
}

// PGFanout bridges local Broker topic invalidations across replicas via PostgreSQL LISTEN/NOTIFY.
type PGFanout struct {
	dsn        string
	channel    string
	instanceID string
	logger     *slog.Logger
	broker     *Broker

	outbox         chan []Topic
	dialListener   func(ctx context.Context, dsn string) (pgListenConn, error)
	dialPublisher  func(ctx context.Context, dsn string) (pgNotifyConn, error)
	initialBackoff time.Duration
	maxBackoff     time.Duration

	started atomic.Bool
	wg      sync.WaitGroup
}

// NewPGFanout validates cfg, binds broker's onPublish hook, and prepares a PostgreSQL LISTEN/NOTIFY fanout worker.
func NewPGFanout(cfg PGFanoutConfig, broker *Broker) (*PGFanout, error) {
	if broker == nil {
		return nil, errors.New("pg fanout broker is required")
	}
	dsn := strings.TrimSpace(cfg.DSN)
	if dsn == "" {
		return nil, errors.New("pg fanout DSN is required")
	}
	channel := strings.TrimSpace(cfg.Channel)
	if channel == "" {
		channel = DefaultPGFanoutChannel
	}
	if !validPGChannelRegex.MatchString(channel) {
		return nil, fmt.Errorf("invalid pg fanout channel %q", cfg.Channel)
	}
	instanceID := strings.TrimSpace(cfg.InstanceID)
	if instanceID == "" {
		generated, err := identifier.NewV7()
		if err != nil {
			return nil, fmt.Errorf("generate pg fanout instance id: %w", err)
		}
		instanceID = generated
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	f := &PGFanout{
		dsn:            dsn,
		channel:        channel,
		instanceID:     instanceID,
		logger:         logger,
		broker:         broker,
		outbox:         make(chan []Topic, pgFanoutOutboxCap),
		dialListener:   defaultDialListener,
		dialPublisher:  defaultDialPublisher,
		initialBackoff: pgFanoutMinBackoff,
		maxBackoff:     pgFanoutMaxBackoff,
	}
	broker.SetOnPublish(f.enqueueTopics)
	return f, nil
}

// Start launches the background listener and publisher goroutines until ctx is cancelled.
func (f *PGFanout) Start(ctx context.Context) {
	if f == nil || !f.started.CompareAndSwap(false, true) {
		return
	}
	f.wg.Add(2)
	go f.runListener(ctx)
	go f.runPublisher(ctx)
}

// Wait blocks until both fanout goroutines exit or ctx expires.
func (f *PGFanout) Wait(ctx context.Context) error {
	if f == nil {
		return nil
	}
	done := make(chan struct{})
	go func() {
		f.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *PGFanout) enqueueTopics(topics []Topic) {
	if len(topics) == 0 {
		return
	}
	select {
	case f.outbox <- topics:
		return
	default:
	}
	// Outbox is full: coalesce with an existing queued batch so Broker.Publish never blocks.
	select {
	case prev := <-f.outbox:
		merged := mergeTopicSlices(prev, topics)
		select {
		case f.outbox <- merged:
		default:
		}
	default:
	}
}

func (f *PGFanout) runListener(ctx context.Context) {
	defer f.wg.Done()
	backoff := f.initialBackoff
	for {
		if ctx.Err() != nil {
			return
		}
		connected, err := f.listenOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if connected {
			backoff = f.initialBackoff
		}
		if err != nil {
			f.logger.Warn("pg realtime fanout listener disconnected; reconnecting",
				"channel", f.channel, "backoff", backoff.String(), "error", err)
		}
		if !sleepWithContext(ctx, backoff) {
			return
		}
		backoff = nextBackoff(backoff, f.maxBackoff)
	}
}

func (f *PGFanout) listenOnce(ctx context.Context) (bool, error) {
	conn, err := f.dialListener(ctx, f.dsn)
	if err != nil {
		return false, err
	}
	defer closeConnBestEffort(conn.Close)

	if err := conn.Listen(ctx, f.channel); err != nil {
		return false, err
	}
	for {
		payload, err := conn.WaitForNotification(ctx)
		if err != nil {
			return true, err
		}
		f.handlePayload(payload)
	}
}

func (f *PGFanout) handlePayload(raw string) {
	var msg pgFanoutPayload
	if err := json.Unmarshal([]byte(raw), &msg); err != nil {
		f.logger.Debug("ignoring malformed pg realtime fanout payload", "channel", f.channel, "error", err)
		return
	}
	if strings.TrimSpace(msg.Origin) == f.instanceID {
		return
	}
	valid := filterKnownTopics(msg.Topics)
	if len(valid) == 0 {
		return
	}
	f.broker.PublishLocal(valid...)
}

func (f *PGFanout) runPublisher(ctx context.Context) {
	defer f.wg.Done()
	var conn pgNotifyConn
	defer func() {
		if conn != nil {
			closeConnBestEffort(conn.Close)
		}
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case batch := <-f.outbox:
			topics := f.drainCoalescedOutbox(batch)
			payload, ok := f.encodePayload(topics)
			if !ok {
				continue
			}
			conn = f.sendNotification(ctx, conn, payload)
		}
	}
}

func (f *PGFanout) drainCoalescedOutbox(first []Topic) []Topic {
	merged := mergeTopicSlices(nil, first)
	for {
		select {
		case more := <-f.outbox:
			merged = mergeTopicSlices(merged, more)
		default:
			return merged
		}
	}
}

func (f *PGFanout) encodePayload(topics []Topic) (string, bool) {
	valid := make([]string, 0, len(topics))
	for _, t := range topics {
		if _, ok := knownTopicsSet[t]; ok {
			valid = append(valid, string(t))
		}
	}
	if len(valid) == 0 {
		return "", false
	}
	raw, err := json.Marshal(pgFanoutPayload{
		Origin: f.instanceID,
		Topics: valid,
	})
	if err != nil {
		return "", false
	}
	return string(raw), true
}

func (f *PGFanout) sendNotification(ctx context.Context, conn pgNotifyConn, payload string) pgNotifyConn {
	for attempt := 0; attempt < 2; attempt++ {
		if ctx.Err() != nil {
			return conn
		}
		if conn == nil {
			dialed, err := f.dialPublisher(ctx, f.dsn)
			if err != nil {
				f.logger.Warn("pg realtime fanout publisher connect failed", "channel", f.channel, "error", err)
				return nil
			}
			conn = dialed
		}
		err := conn.Notify(ctx, f.channel, payload)
		if err == nil {
			return conn
		}
		f.logger.Warn("pg realtime fanout notify failed", "channel", f.channel, "error", err)
		closeConnBestEffort(conn.Close)
		conn = nil
	}
	return nil
}

func filterKnownTopics(raw []string) []Topic {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[Topic]struct{}, len(raw))
	out := make([]Topic, 0, len(raw))
	for _, item := range raw {
		t := Topic(strings.TrimSpace(item))
		if _, known := knownTopicsSet[t]; !known {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func mergeTopicSlices(a, b []Topic) []Topic {
	seen := make(map[Topic]struct{}, len(a)+len(b))
	out := make([]Topic, 0, len(a)+len(b))
	for _, list := range [][]Topic{a, b} {
		for _, t := range list {
			if _, dup := seen[t]; dup {
				continue
			}
			seen[t] = struct{}{}
			out = append(out, t)
		}
	}
	return out
}

func nextBackoff(current, maxVal time.Duration) time.Duration {
	if current <= 0 {
		return pgFanoutMinBackoff
	}
	doubled := current * 2
	if doubled > maxVal {
		return maxVal
	}
	return doubled
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func closeConnBestEffort(closeFn func(context.Context) error) {
	closeCtx, cancel := context.WithTimeout(context.Background(), pgFanoutCloseTimeout)
	defer cancel()
	_ = closeFn(closeCtx)
}
