package notify

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/netip"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
)

func deliverSMTP(
	ctx context.Context,
	ch domain.NotificationChannel,
	payload Payload,
	retryBaseDelay time.Duration,
	allowlist *hostAllowlist,
	tlsBaseCfg *tls.Config,
) channelDeliveryResult {
	start := time.Now()
	norm := ch.Normalized()

	host, port, err := net.SplitHostPort(norm.TargetURL)
	if err != nil || strings.TrimSpace(host) == "" {
		return channelDeliveryResult{
			OK:        false,
			Attempts:  1,
			LatencyMs: time.Since(start).Milliseconds(),
			Error:     "invalid smtp target_url host:port",
			Err:       fmt.Errorf("%w: smtp target_url must be host:port", domain.ErrInvalidPolicy),
		}
	}
	if ip, parseErr := netip.ParseAddr(host); parseErr == nil && isBlockedTarget(host, ip, allowlist) {
		blocked := fmt.Errorf("%w: blocked target IP %s", errBlockedWebhookTarget, ip)
		return channelDeliveryResult{
			OK:        false,
			Attempts:  1,
			LatencyMs: time.Since(start).Milliseconds(),
			Error:     blocked.Error(),
			Err:       blocked,
		}
	}

	fromRaw := domain.ExtractSMTPFrom(norm.Config)
	fromAddr, err := mail.ParseAddress(fromRaw)
	if err != nil {
		return channelDeliveryResult{
			OK:        false,
			Attempts:  1,
			LatencyMs: time.Since(start).Milliseconds(),
			Error:     fmt.Sprintf("invalid smtp from address: %v", err),
			Err:       err,
		}
	}
	rcptRaws := domain.ExtractSMTPRecipients(norm.Config)
	if len(rcptRaws) == 0 {
		err := fmt.Errorf("%w: smtp channel requires config.to", domain.ErrInvalidPolicy)
		return channelDeliveryResult{
			OK:        false,
			Attempts:  1,
			LatencyMs: time.Since(start).Milliseconds(),
			Error:     err.Error(),
			Err:       err,
		}
	}
	rcptAddrs := make([]string, 0, len(rcptRaws))
	for _, r := range rcptRaws {
		parsed, parseErr := mail.ParseAddress(r)
		if parseErr != nil {
			return channelDeliveryResult{
				OK:        false,
				Attempts:  1,
				LatencyMs: time.Since(start).Milliseconds(),
				Error:     fmt.Sprintf("invalid smtp recipient %q: %v", r, parseErr),
				Err:       parseErr,
			}
		}
		rcptAddrs = append(rcptAddrs, parsed.Address)
	}

	msg := buildSMTPMessage(fromRaw, rcptRaws, payload)
	baseDelay := retryBaseDelay
	if baseDelay <= 0 {
		baseDelay = defaultRetryBase
	}

	var last channelDeliveryResult
	for attempt := range defaultMaxAttempts {
		res, retryable := deliverSMTPAttempt(ctx, norm, host, port, fromAddr.Address, rcptAddrs, msg, start, attempt+1, allowlist, tlsBaseCfg)
		if res.OK || !retryable || attempt == defaultMaxAttempts-1 || ctx.Err() != nil {
			return res
		}
		last = res
		backoff := baseDelay * time.Duration(1<<attempt)
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			last.LatencyMs = time.Since(start).Milliseconds()
			return last
		case <-timer.C:
		}
	}
	return last
}

func deliverSMTPAttempt(
	ctx context.Context,
	ch domain.NotificationChannel,
	host string,
	port string,
	fromAddr string,
	rcptAddrs []string,
	msg []byte,
	start time.Time,
	attemptNum int,
	allowlist *hostAllowlist,
	tlsBaseCfg *tls.Config,
) (channelDeliveryResult, bool) {
	reqCtx, cancel := context.WithTimeout(ctx, defaultHTTPTimeout)
	defer cancel()

	implicitTLS := shouldUseImplicitTLS(port, ch.Config)
	conn, err := dialSMTPConn(reqCtx, host, port, implicitTLS, allowlist, tlsBaseCfg)
	if err != nil {
		retryable := !errors.Is(err, errBlockedWebhookTarget) && ctx.Err() == nil
		return channelDeliveryResult{
			OK:        false,
			Attempts:  attemptNum,
			LatencyMs: time.Since(start).Milliseconds(),
			Error:     err.Error(),
			Err:       err,
		}, retryable
	}
	if deadline, ok := reqCtx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}

	client, err := smtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return smtpErrorResult(ctx, err, start, attemptNum)
	}
	defer func() { _ = client.Close() }()

	if !implicitTLS {
		if err := negotiateSMTPStartTLS(client, ch.Config, host, tlsBaseCfg); err != nil {
			return smtpErrorResult(ctx, err, start, attemptNum)
		}
	}
	if err := authenticateSMTP(client, ch, host); err != nil {
		return smtpErrorResult(ctx, err, start, attemptNum)
	}
	if err := sendSMTPMail(client, fromAddr, rcptAddrs, msg); err != nil {
		return smtpErrorResult(ctx, err, start, attemptNum)
	}
	_ = client.Quit()

	return channelDeliveryResult{
		OK:        true,
		Attempts:  attemptNum,
		LatencyMs: time.Since(start).Milliseconds(),
	}, false
}

func shouldUseImplicitTLS(port string, cfg map[string]any) bool {
	if mode := strings.ToLower(extractStringConfig(cfg, "tls_mode")); mode != "" {
		switch mode {
		case "implicit", "smtps", "tls":
			return true
		case "starttls", "none", "plain":
			return false
		}
	}
	if cfg != nil {
		for _, key := range []string{"implicit_tls", "tls"} {
			if raw, ok := cfg[key]; ok {
				if b, isBool := raw.(bool); isBool {
					return b
				}
			}
		}
	}
	return strings.TrimSpace(port) == "465"
}

func buildSMTPTLSConfig(host string, base *tls.Config) *tls.Config {
	var cfg *tls.Config
	if base != nil {
		cfg = base.Clone()
	} else {
		cfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if cfg.ServerName == "" {
		cfg.ServerName = host
	}
	if cfg.MinVersion < tls.VersionTLS12 {
		cfg.MinVersion = tls.VersionTLS12
	}
	return cfg
}

func dialSMTPConn(
	ctx context.Context,
	host string,
	port string,
	implicitTLS bool,
	allowlist *hostAllowlist,
	tlsBaseCfg *tls.Config,
) (net.Conn, error) {
	ips, err := resolveSafeTargetAddrs(ctx, host, allowlist)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{
		Timeout:   3 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	if deadline, ok := ctx.Deadline(); ok {
		dialer.Deadline = deadline
	}
	if !implicitTLS {
		return dialResolvedIPs(ctx, dialer, "tcp", port, ips)
	}
	tlsDialer := &tls.Dialer{
		NetDialer: dialer,
		Config:    buildSMTPTLSConfig(host, tlsBaseCfg),
	}
	var lastErr error
	for _, ip := range ips {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		conn, dialErr := tlsDialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if dialErr == nil {
			return conn, nil
		}
		lastErr = dialErr
	}
	return nil, lastErr
}

func negotiateSMTPStartTLS(client *smtp.Client, cfg map[string]any, host string, tlsBaseCfg *tls.Config) error {
	raw, hasExplicit := cfg["starttls"]
	explicitBool, isBool := raw.(bool)
	if hasExplicit && isBool && !explicitBool {
		return nil
	}
	supported, _ := client.Extension("STARTTLS")
	if !supported {
		if hasExplicit && isBool && explicitBool {
			return errors.New("smtp server does not support STARTTLS")
		}
		return nil
	}
	return client.StartTLS(buildSMTPTLSConfig(host, tlsBaseCfg))
}

func authenticateSMTP(client *smtp.Client, ch domain.NotificationChannel, host string) error {
	username := extractStringConfig(ch.Config, "username")
	if username == "" && ch.Secret == "" {
		return nil
	}
	auth := smtp.PlainAuth("", username, ch.Secret, host)
	return client.Auth(auth)
}

func sendSMTPMail(client *smtp.Client, fromAddr string, rcptAddrs []string, msg []byte) error {
	if err := client.Mail(fromAddr); err != nil {
		return err
	}
	for _, rcpt := range rcptAddrs {
		if err := client.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

func smtpErrorResult(ctx context.Context, err error, start time.Time, attemptNum int) (channelDeliveryResult, bool) {
	retryable := ctx.Err() == nil && !errors.Is(err, errBlockedWebhookTarget)
	var tpErr *textproto.Error
	if errors.As(err, &tpErr) {
		retryable = tpErr.Code >= 400 && tpErr.Code < 500
	}
	return channelDeliveryResult{
		OK:        false,
		Attempts:  attemptNum,
		LatencyMs: time.Since(start).Milliseconds(),
		Error:     err.Error(),
		Err:       err,
	}, retryable
}

func buildSMTPMessage(from string, to []string, payload Payload) []byte {
	subject := sanitizeHeaderValue(fmt.Sprintf("[MergeRail] %s: %s", payload.Event, payload.Summary))
	body := payload.Summary + "\n"
	if detailLines := formatDetailsPlain(payload.Details); detailLines != "" {
		body += "\n" + detailLines + "\n"
	}
	headers := []string{
		"From: " + sanitizeHeaderValue(from),
		"To: " + sanitizeHeaderValue(strings.Join(to, ", ")),
		"Subject: " + subject,
		"Date: " + payload.Timestamp.UTC().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
	}
	return []byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + body)
}

func sanitizeHeaderValue(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
