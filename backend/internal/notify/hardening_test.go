package notify

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func TestIsBlockedTargetAddrAndAllowlist(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"127.255.255.254",
		"::1",
		"::ffff:127.0.0.1",
		"0.0.0.0",
		"::",
		"224.0.0.1",
		"239.255.255.250",
		"ff02::1",
		"169.254.169.254",
		"::ffff:169.254.169.254",
		"fe80::1",
		"fc00::1",
		"fd00:ec2::254",
		"fd12:3456:789a::1",
		"10.0.0.1",
		"10.255.255.254",
		"172.16.0.1",
		"172.31.255.254",
		"192.168.1.10",
		"::ffff:10.0.0.1",
		"100.64.0.1",
		"100.127.255.254",
		"::ffff:100.64.0.1",
	}
	for _, raw := range blocked {
		ip := netip.MustParseAddr(raw)
		if !isBlockedTargetAddr(ip) {
			t.Fatalf("expected %s to be blocked by default", raw)
		}
	}

	allowedByDefault := []string{
		"93.184.216.34",
		"8.8.8.8",
		"2001:4860:4860::8888",
	}
	for _, raw := range allowedByDefault {
		ip := netip.MustParseAddr(raw)
		if isBlockedTargetAddr(ip) {
			t.Fatalf("expected public IP %s NOT to be blocked", raw)
		}
	}

	al := parseHostAllowlist([]string{"localhost", "127.0.0.0/8", "[::1]", "fd00:1234::/32"})
	if isBlockedTarget("127.0.0.1", netip.MustParseAddr("127.0.0.1"), al) {
		t.Fatal("expected 127.0.0.1 allowed via 127.0.0.0/8 allowlist")
	}
	if isBlockedTarget("localhost", netip.MustParseAddr("127.0.0.1"), al) {
		t.Fatal("expected localhost allowed via hostname allowlist")
	}
	if isBlockedTarget("::1", netip.MustParseAddr("::1"), al) {
		t.Fatal("expected ::1 allowed via IPv6 allowlist")
	}
	if isBlockedTarget("fd00:1234::5", netip.MustParseAddr("fd00:1234::5"), al) {
		t.Fatal("expected fd00:1234::5 allowed via ULA CIDR allowlist")
	}
	if !isBlockedTarget("169.254.169.254", netip.MustParseAddr("169.254.169.254"), al) {
		t.Fatal("non-allowlisted metadata IP 169.254.169.254 must remain blocked")
	}
	if !isBlockedTarget("fd00:ec2::254", netip.MustParseAddr("fd00:ec2::254"), al) {
		t.Fatal("non-allowlisted AWS IPv6 IMDS fd00:ec2::254 must remain blocked")
	}
}

func TestWebhookNotifierLoopbackBlockedByDefaultAndAllowedViaOptIn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := domain.DefaultSystemSettings()
	s.NotifyWebhookURL = srv.URL

	// Default notifier blocks loopback httptest target.
	nBlocked := NewWebhookNotifier(logger, nil)
	nBlocked.ApplySettings(s)
	res, err := nBlocked.SendTest(context.Background())
	if err != nil {
		t.Fatalf("SendTest err: %v", err)
	}
	if res.OK || !strings.Contains(strings.ToLower(res.Error), "blocked") {
		t.Fatalf("expected loopback blocked by default, got %+v", res)
	}

	// Opt-in allowlist permits loopback target cleanly.
	nAllowed := NewWebhookNotifier(logger, nil).WithAllowedHosts([]string{"127.0.0.0/8", "::1"})
	nAllowed.ApplySettings(s)
	res, err = nAllowed.SendTest(context.Background())
	if err != nil {
		t.Fatalf("SendTest allowed err: %v", err)
	}
	if !res.OK || res.StatusCode != http.StatusOK {
		t.Fatalf("expected allowlisted loopback delivery to succeed, got %+v", res)
	}
}

func TestSanitizeURLErrorStripsSecretsAndTelegramToken(t *testing.T) {
	cases := []struct {
		name     string
		rawURL   string
		mustHide []string
		mustKeep []string
	}{
		{
			name:     "userinfo and query params",
			rawURL:   "https://alice:super-secret-pw@hooks.example.com/notify?token=tok_xyz&sign=sig_abc",
			mustHide: []string{"alice", "super-secret-pw", "tok_xyz", "sig_abc", "?"},
			mustKeep: []string{"https://hooks.example.com/notify"},
		},
		{
			name:     "telegram bot token path",
			rawURL:   "https://api.telegram.org/bot123456789:AAH_SecretToken_999/sendMessage?chat_id=42",
			mustHide: []string{"123456789:AAH_SecretToken_999", "chat_id=42"},
			mustKeep: []string{"https://api.telegram.org/botREDACTED/sendMessage"},
		},
		{
			name:     "dingtalk signed query",
			rawURL:   "https://oapi.dingtalk.com/robot/send?access_token=ding_secret&timestamp=1700&sign=hmac_val",
			mustHide: []string{"ding_secret", "hmac_val"},
			mustKeep: []string{"https://oapi.dingtalk.com/robot/send"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orig := &url.Error{Op: "Post", URL: tc.rawURL, Err: errBlockedWebhookTarget}
			sanitized := sanitizeError(orig)
			if !errors.Is(sanitized, errBlockedWebhookTarget) {
				t.Fatalf("sanitized error lost wrapped target error: %v", sanitized)
			}
			assertSanitizedMessage(t, sanitized.Error(), tc.mustHide, tc.mustKeep)
		})
	}
}

func assertSanitizedMessage(t *testing.T, msg string, mustHide, mustKeep []string) {
	t.Helper()
	for _, secret := range mustHide {
		if strings.Contains(msg, secret) {
			t.Fatalf("sanitized error leaked %q: %s", secret, msg)
		}
	}
	for _, kept := range mustKeep {
		if !strings.Contains(msg, kept) {
			t.Fatalf("sanitized error missing %q: %s", kept, msg)
		}
	}
}

func TestSanitizeURLErrorInChannelTestAndLedger(t *testing.T) {
	// Verify SendChannelTest + SQLite ledger never leak Telegram bot token or query token on dial failure.
	ctx := context.Background()
	st := sqlite.OpenTest(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	// Closed port on allowlisted loopback triggers a real *url.Error from http.Client.Do.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closedAddr := ln.Addr().String()
	_ = ln.Close()

	n := NewWebhookNotifier(logger, nil).
		WithAllowedHosts([]string{"127.0.0.1"}).
		WithStore(st)
	n.retryBaseDelay = time.Millisecond

	ch, err := st.CreateNotificationChannel(ctx, domain.NotificationChannel{
		Name:      "tg-leak-check",
		Kind:      domain.NotifyKindTelegram,
		Enabled:   true,
		TargetURL: "http://" + closedAddr + "/bot987654:SECRET_TG_TOKEN/sendMessage?token=qs_secret",
		Config:    map[string]any{"chat_id": "1001"},
		Events:    []string{domain.NotifyEventPREjected},
	})
	if err != nil {
		t.Fatalf("create telegram channel: %v", err)
	}
	testErr := n.SendChannelTest(ctx, ch)
	if testErr == nil {
		t.Fatal("expected connection error against closed port")
	}
	secrets := []string{"987654:SECRET_TG_TOKEN", "qs_secret"}
	assertSanitizedMessage(t, testErr.Error(), secrets, []string{"/botREDACTED/sendMessage"})

	deliveries, _, err := st.ListNotificationDeliveries(ctx, domain.NotificationDeliveryFilter{ChannelID: ch.ID})
	if err != nil || len(deliveries) != 1 {
		t.Fatalf("expected 1 failed delivery record, got %v err=%v", deliveries, err)
	}
	assertSanitizedMessage(t, deliveries[0].ErrorMessage, secrets, []string{"/botREDACTED/sendMessage"})
}

func TestSentUpdateVersionsRecordedOnlyAfterSuccess(t *testing.T) {
	var failMode atomic.Bool
	failMode.Store(true)
	var hits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		if failMode.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	n := NewWebhookNotifier(logger, srv.Client()).WithAllowedHosts([]string{"127.0.0.1", "::1"})
	n.retryBaseDelay = time.Millisecond

	s := domain.DefaultSystemSettings()
	s.NotifyWebhookURL = srv.URL
	s.NotifyEvents = []string{domain.NotifyEventUpdateAvailable}
	n.ApplySettings(s)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n.Start(ctx)
	defer n.Close()

	// 1. Failing delivery (3 attempts -> all 502) must NOT mark v2.0.0 as sent.
	n.Notify(domain.NotifyEventUpdateAvailable, "v2.0.0 available", map[string]any{"version": "2.0.0"})
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		n.mu.RLock()
		inFlight := n.inFlightUpdateVersions["2.0.0"]
		n.mu.RUnlock()
		if hits.Load() >= 3 && !inFlight {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	n.mu.RLock()
	markedSentAfterFail := n.sentUpdateVersions["2.0.0"]
	n.mu.RUnlock()
	if markedSentAfterFail {
		t.Fatal("failed delivery must NOT mark version as sent")
	}

	// 2. Recover endpoint and re-notify v2.0.0 -> succeeds and marks sent.
	failMode.Store(false)
	hitsBefore := hits.Load()
	n.Notify(domain.NotifyEventUpdateAvailable, "v2.0.0 available", map[string]any{"version": "2.0.0"})
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		n.mu.RLock()
		sent := n.sentUpdateVersions["2.0.0"]
		n.mu.RUnlock()
		if sent {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	n.mu.RLock()
	markedSentAfterOK := n.sentUpdateVersions["2.0.0"]
	n.mu.RUnlock()
	if !markedSentAfterOK || hits.Load() != hitsBefore+1 {
		t.Fatalf("expected v2.0.0 delivered once and marked sent, sent=%v hits=%d (before=%d)", markedSentAfterOK, hits.Load(), hitsBefore)
	}

	// 3. Subsequent notify for v2.0.0 is deduplicated.
	n.Notify(domain.NotifyEventUpdateAvailable, "v2.0.0 duplicate", map[string]any{"version": "2.0.0"})
	time.Sleep(50 * time.Millisecond)
	if hits.Load() != hitsBefore+1 {
		t.Fatalf("expected v2.0.0 deduplicated after success, hits=%d", hits.Load())
	}
}

func TestSMTPSImplicitTLSDetectionAndDelivery(t *testing.T) {
	if !shouldUseImplicitTLS("465", nil) {
		t.Fatal("port 465 must default to implicit TLS (SMTPS)")
	}
	if shouldUseImplicitTLS("587", nil) || shouldUseImplicitTLS("25", nil) {
		t.Fatal("ports 587 and 25 must default to STARTTLS, not implicit TLS")
	}
	if !shouldUseImplicitTLS("2525", map[string]any{"implicit_tls": true}) {
		t.Fatal("explicit implicit_tls=true must enable SMTPS")
	}
	if shouldUseImplicitTLS("465", map[string]any{"tls": false}) {
		t.Fatal("explicit tls=false must disable implicit TLS even on port 465")
	}

	// Generate self-signed cert valid for 127.0.0.1 and localhost.
	serverCert, pool := generateSelfSignedLoopbackCert(t)
	tlsLn, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatalf("tls.Listen: %v", err)
	}
	var mu sync.Mutex
	var receivedData []string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			c, err := tlsLn.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func(conn net.Conn) {
				defer wg.Done()
				defer func() { _ = conn.Close() }()
				handleMinimalSMTPSConn(conn, &mu, &receivedData)
			}(c)
		}
	}()
	t.Cleanup(func() {
		_ = tlsLn.Close()
		wg.Wait()
	})

	ch := domain.NotificationChannel{
		Name:      "smtps-test",
		Kind:      domain.NotifyKindSMTP,
		Enabled:   true,
		TargetURL: tlsLn.Addr().String(),
		Secret:    "smtps-pass",
		Config: map[string]any{
			"from":         "alerts@mergerail.local",
			"to":           []string{"ops@mergerail.local"},
			"username":     "mailer",
			"implicit_tls": true,
		},
		Events: []string{domain.NotifyEventPREjected},
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	// Without allowlist, loopback SMTPS must be blocked.
	nBlocked := NewWebhookNotifier(logger, nil)
	nBlocked.smtpTLSConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if err := nBlocked.SendChannelTest(context.Background(), ch); err == nil || !strings.Contains(strings.ToLower(err.Error()), "blocked") {
		t.Fatalf("expected loopback SMTPS blocked without allowlist, got %v", err)
	}

	// With allowlist, implicit TLS SMTPS delivers cleanly via tls.DialWithDialer.
	nAllowed := NewWebhookNotifier(logger, nil).WithAllowedHosts([]string{"127.0.0.1"})
	nAllowed.smtpTLSConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if err := nAllowed.SendChannelTest(context.Background(), ch); err != nil {
		t.Fatalf("expected allowlisted SMTPS delivery to succeed, got %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(receivedData) != 1 || !strings.Contains(receivedData[0], "MergeRail test notification") {
		t.Fatalf("unexpected SMTPS delivered messages: %v", receivedData)
	}
}

func generateSelfSignedLoopbackCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv, Leaf: leaf}, pool
}

func handleMinimalSMTPSConn(c net.Conn, mu *sync.Mutex, msgs *[]string) {
	rw := bufio.NewReadWriter(bufio.NewReader(c), bufio.NewWriter(c))
	writeLine := func(line string) {
		_, _ = rw.WriteString(line + "\r\n")
		_ = rw.Flush()
	}
	writeLine("220 smtps.mock.local ESMTP")
	for {
		line, err := rw.ReadString('\n')
		if err != nil {
			return
		}
		upper := strings.ToUpper(strings.TrimRight(line, "\r\n"))
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			writeLine("250-smtps.mock.local")
			writeLine("250 AUTH PLAIN")
		case strings.HasPrefix(upper, "AUTH PLAIN"):
			writeLine("235 OK")
		case strings.HasPrefix(upper, "MAIL FROM:"), strings.HasPrefix(upper, "RCPT TO:"):
			writeLine("250 OK")
		case upper == "DATA":
			writeLine("354 Go ahead")
			var buf strings.Builder
			for {
				dLine, dErr := rw.ReadString('\n')
				if dErr != nil {
					return
				}
				if strings.TrimRight(dLine, "\r\n") == "." {
					break
				}
				buf.WriteString(dLine)
			}
			mu.Lock()
			*msgs = append(*msgs, buf.String())
			mu.Unlock()
			writeLine("250 OK")
		case upper == "QUIT":
			writeLine("221 Bye")
			return
		default:
			writeLine("250 OK")
		}
	}
}
