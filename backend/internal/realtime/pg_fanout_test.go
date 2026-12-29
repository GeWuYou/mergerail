package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeListenEvent struct {
	payload string
	err     error
}

type fakeListenConn struct {
	events       chan fakeListenEvent
	listenedChan string
	closed       atomic.Bool
}

func newFakeListenConn() *fakeListenConn {
	return &fakeListenConn{events: make(chan fakeListenEvent, 16)}
}

func (c *fakeListenConn) Listen(_ context.Context, channel string) error {
	c.listenedChan = channel
	return nil
}

func (c *fakeListenConn) WaitForNotification(ctx context.Context) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case ev := <-c.events:
		return ev.payload, ev.err
	}
}

func (c *fakeListenConn) Close(_ context.Context) error {
	c.closed.Store(true)
	return nil
}

type fakeNotifyConn struct {
	mu       sync.Mutex
	notified []struct{ channel, payload string }
	notifyCh chan string
	failOnce bool
}

func newFakeNotifyConn() *fakeNotifyConn {
	return &fakeNotifyConn{notifyCh: make(chan string, 16)}
}

func (c *fakeNotifyConn) Notify(_ context.Context, channel, payload string) error {
	c.mu.Lock()
	if c.failOnce {
		c.failOnce = false
		c.mu.Unlock()
		return errors.New("broken pipe")
	}
	c.notified = append(c.notified, struct{ channel, payload string }{channel: channel, payload: payload})
	c.mu.Unlock()
	select {
	case c.notifyCh <- payload:
	default:
	}
	return nil
}

func (c *fakeNotifyConn) Close(_ context.Context) error { return nil }

func TestNewPGFanoutValidationAndDefaults(t *testing.T) {
	broker := NewBroker()
	defer broker.Close()

	if _, err := NewPGFanout(PGFanoutConfig{DSN: "postgres://u:p@localhost/db"}, nil); err == nil {
		t.Fatal("expected error for nil broker")
	}
	if _, err := NewPGFanout(PGFanoutConfig{}, broker); err == nil {
		t.Fatal("expected error for empty DSN")
	}
	for _, badChan := range []string{"1invalid", "BadCase", "semi;colon", "has-dash", "a space"} {
		if _, err := NewPGFanout(PGFanoutConfig{DSN: "postgres://u:p@localhost/db", Channel: badChan}, broker); err == nil {
			t.Fatalf("expected invalid channel %q rejected", badChan)
		}
	}

	fanout, err := NewPGFanout(PGFanoutConfig{DSN: "postgres://u:p@localhost/db"}, broker)
	if err != nil {
		t.Fatalf("NewPGFanout default config failed: %v", err)
	}
	if fanout.channel != DefaultPGFanoutChannel || fanout.instanceID == "" {
		t.Fatalf("unexpected defaults: channel=%q instanceID=%q", fanout.channel, fanout.instanceID)
	}
}

func TestPGFanoutLoopSuppressionRemoteDeliveryAndMalformedPayload(t *testing.T) {
	broker := NewBroker(WithCoalesceWindow(0))
	defer broker.Close()

	sub, err := broker.Subscribe(map[Topic]bool{
		TopicQueues:   true,
		TopicOverview: true,
		TopicEvents:   true,
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer broker.Unsubscribe(sub)

	fanout, err := NewPGFanout(PGFanoutConfig{
		DSN:        "postgres://u:p@localhost/db",
		InstanceID: "replica-a",
	}, broker)
	if err != nil {
		t.Fatalf("NewPGFanout: %v", err)
	}

	listenConn := newFakeListenConn()
	notifyConn := newFakeNotifyConn()
	fanout.initialBackoff = 5 * time.Millisecond
	fanout.maxBackoff = 20 * time.Millisecond
	fanout.dialListener = func(_ context.Context, _ string) (pgListenConn, error) { return listenConn, nil }
	fanout.dialPublisher = func(_ context.Context, _ string) (pgNotifyConn, error) { return notifyConn, nil }

	ctx, cancel := context.WithCancel(context.Background())
	fanout.Start(ctx)
	defer func() {
		cancel()
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer waitCancel()
		if wErr := fanout.Wait(waitCtx); wErr != nil {
			t.Errorf("Wait failed: %v", wErr)
		}
	}()

	// 1. Same-origin message must be suppressed (no local delivery).
	listenConn.events <- fakeListenEvent{payload: `{"origin":"replica-a","topics":["queues"]}`}
	// 2. Malformed JSON and unknown topics must be ignored safely.
	listenConn.events <- fakeListenEvent{payload: `{not-json`}
	listenConn.events <- fakeListenEvent{payload: `{"origin":"replica-b","topics":["unknown_topic"]}`}

	select {
	case got := <-sub.Events():
		t.Fatalf("expected suppressed/invalid messages not to emit events, got %v", got)
	case <-time.After(50 * time.Millisecond):
	}

	// 3. Remote-origin message with mix of valid and unknown topics delivers only valid known topics.
	listenConn.events <- fakeListenEvent{payload: `{"origin":"replica-b","topics":["queues","invalid","overview","queues"]}`}
	select {
	case got := <-sub.Events():
		want := []Topic{TopicOverview, TopicQueues}
		if !slices.Equal(got, want) {
			t.Fatalf("remote fanout delivered %v, want %v", got, want)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for remote fanout delivery")
	}

	// 4. Local Broker.Publish triggers pg_notify even with zero local subscribers.
	broker.Unsubscribe(sub)
	broker.Publish(TopicEvents, TopicQueues)
	select {
	case raw := <-notifyConn.notifyCh:
		var sent pgFanoutPayload
		if err := json.Unmarshal([]byte(raw), &sent); err != nil {
			t.Fatalf("unmarshal sent payload: %v", err)
		}
		if sent.Origin != "replica-a" || !slices.Equal(sent.Topics, []string{"events", "queues"}) {
			t.Fatalf("unexpected pg_notify payload: %+v", sent)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for pg_notify after local publish with 0 subscribers")
	}
}

func TestPGFanoutReconnectsAfterListenerDropAndPublisherError(t *testing.T) {
	broker := NewBroker(WithCoalesceWindow(0))
	defer broker.Close()

	sub, err := broker.Subscribe(map[Topic]bool{TopicQueues: true})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer broker.Unsubscribe(sub)

	fanout, err := NewPGFanout(PGFanoutConfig{
		DSN:        "postgres://u:p@localhost/db",
		InstanceID: "replica-a",
	}, broker)
	if err != nil {
		t.Fatalf("NewPGFanout: %v", err)
	}
	fanout.initialBackoff = 5 * time.Millisecond
	fanout.maxBackoff = 20 * time.Millisecond

	conn1 := newFakeListenConn()
	conn2 := newFakeListenConn()
	var listenDials atomic.Int32
	fanout.dialListener = func(_ context.Context, _ string) (pgListenConn, error) {
		n := listenDials.Add(1)
		if n == 1 {
			return conn1, nil
		}
		if n == 2 {
			return nil, errors.New("temporary dial error")
		}
		return conn2, nil
	}

	pub1 := newFakeNotifyConn()
	pub1.failOnce = true
	pub2 := newFakeNotifyConn()
	var pubDials atomic.Int32
	fanout.dialPublisher = func(_ context.Context, _ string) (pgNotifyConn, error) {
		if pubDials.Add(1) == 1 {
			return pub1, nil
		}
		return pub2, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	fanout.Start(ctx)

	// Drop first listener connection; listener must reconnect through temporary dial failure to conn2.
	conn1.events <- fakeListenEvent{err: errors.New("connection reset by peer")}
	conn2.events <- fakeListenEvent{payload: `{"origin":"replica-c","topics":["queues"]}`}

	select {
	case got := <-sub.Events():
		if !slices.Equal(got, []Topic{TopicQueues}) {
			t.Fatalf("expected [queues] after reconnect, got %v", got)
		}
	case <-time.After(1 * time.Second):
		t.Fatalf("timed out waiting for listener reconnect (dials=%d)", listenDials.Load())
	}
	if !conn1.closed.Load() {
		t.Fatal("expected dropped listener connection to be closed")
	}

	// Publisher fails on first connection and automatically retries on fresh connection pub2.
	broker.Publish(TopicQueues)
	select {
	case raw := <-pub2.notifyCh:
		if raw == "" {
			t.Fatal("expected non-empty notify payload on reconnected publisher")
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("timed out waiting for publisher reconnect notify")
	}

	cancel()
	waitCtx, waitCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer waitCancel()
	if err := fanout.Wait(waitCtx); err != nil {
		t.Fatalf("Wait returned error: %v", err)
	}
}

func TestPGFanoutLivePostgresCrossReplicaDeliveryAndLoopSuppression(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("MERGERAIL_TEST_POSTGRES_DSN"))
	if dsn == "" {
		t.Skip("MERGERAIL_TEST_POSTGRES_DSN not set; skipping live PostgreSQL LISTEN/NOTIFY test")
	}

	brokerA := NewBroker(WithCoalesceWindow(0))
	defer brokerA.Close()
	brokerB := NewBroker(WithCoalesceWindow(0))
	defer brokerB.Close()

	subA, err := brokerA.Subscribe(map[Topic]bool{TopicQueues: true, TopicEvents: true})
	if err != nil {
		t.Fatalf("Subscribe A: %v", err)
	}
	defer brokerA.Unsubscribe(subA)
	subB, err := brokerB.Subscribe(map[Topic]bool{TopicQueues: true, TopicEvents: true})
	if err != nil {
		t.Fatalf("Subscribe B: %v", err)
	}
	defer brokerB.Unsubscribe(subB)

	channel := "mergerail_test_fanout"
	fanA, err := NewPGFanout(PGFanoutConfig{DSN: dsn, Channel: channel, InstanceID: "live-replica-a"}, brokerA)
	if err != nil {
		t.Fatalf("NewPGFanout A: %v", err)
	}
	fanB, err := NewPGFanout(PGFanoutConfig{DSN: dsn, Channel: channel, InstanceID: "live-replica-b"}, brokerB)
	if err != nil {
		t.Fatalf("NewPGFanout B: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	fanA.Start(ctx)
	fanB.Start(ctx)
	defer func() {
		cancel()
		waitCtx, waitCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer waitCancel()
		if wErr := fanA.Wait(waitCtx); wErr != nil {
			t.Errorf("Wait A: %v", wErr)
		}
		if wErr := fanB.Wait(waitCtx); wErr != nil {
			t.Errorf("Wait B: %v", wErr)
		}
	}()

	if !waitForLivePGCrossReplicaDelivery(t, brokerA, subA, subB) {
		t.Fatal("timed out waiting for live PostgreSQL LISTEN/NOTIFY cross-replica delivery")
	}
	// Verify loop suppression: A must not receive a duplicate echo from its own NOTIFY.
	select {
	case dup := <-subA.Events():
		t.Fatalf("replica A received echoed self-notification: %v", dup)
	case <-time.After(150 * time.Millisecond):
	}
}

func waitForLivePGCrossReplicaDelivery(t *testing.T, brokerA *Broker, subA, subB *Subscriber) bool {
	t.Helper()
	want := []Topic{TopicEvents, TopicQueues}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		brokerA.Publish(TopicQueues, TopicEvents)
		select {
		case gotA := <-subA.Events():
			if !slices.Equal(gotA, want) {
				t.Fatalf("replica A unexpected local topics: %v", gotA)
			}
		case <-time.After(200 * time.Millisecond):
		}
		select {
		case gotB := <-subB.Events():
			if !slices.Equal(gotB, want) {
				t.Fatalf("replica B unexpected remote topics: %v", gotB)
			}
			return true
		case <-time.After(150 * time.Millisecond):
		}
	}
	return false
}
