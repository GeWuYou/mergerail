package chatops

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

type fakeQueueController struct {
	calls []string
}

func (f *fakeQueueController) ManualHold(_ context.Context, owner, repo string, pr int) error {
	f.calls = append(f.calls, "hold:"+owner+"/"+repo+"#"+strconv.Itoa(pr))
	return nil
}

func (f *fakeQueueController) ManualUnhold(_ context.Context, owner, repo string, pr int) error {
	f.calls = append(f.calls, "unhold:"+owner+"/"+repo+"#"+strconv.Itoa(pr))
	return nil
}

func (f *fakeQueueController) ManualRetry(_ context.Context, owner, repo string, pr int) error {
	f.calls = append(f.calls, "retry:"+owner+"/"+repo+"#"+strconv.Itoa(pr))
	return nil
}

func (f *fakeQueueController) ManualDequeue(_ context.Context, owner, repo string, pr int, _ string) error {
	f.calls = append(f.calls, "dequeue:"+owner+"/"+repo+"#"+strconv.Itoa(pr))
	return nil
}

func TestSlackSignedInteractionReplayAndAudit(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()

	qc := &fakeQueueController{}
	now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	svc := NewService(Config{
		SlackSigningSecret: "slack-secret-123",
		AllowedUsers:       []string{"U123"},
		ReplayWindow:       5 * time.Minute,
	}, qc, st)
	svc.now = func() time.Time { return now }

	payloadJSON := `{"type":"block_actions","user":{"id":"U123","username":"alice"},"actions":[{"action_id":"hold","value":"{\"repo\":\"acme/app\",\"pr_number\":42}"}]}`
	formBody := []byte("payload=" + url.QueryEscape(payloadJSON))
	ts := strconv.FormatInt(now.Unix(), 10)
	sig := SignSlackRequest(ts, formBody, "slack-secret-123")

	hdr := http.Header{
		"Content-Type":              []string{"application/x-www-form-urlencoded"},
		"X-Slack-Request-Timestamp": []string{ts},
		"X-Slack-Signature":         []string{sig},
	}

	act, err := svc.VerifyAndParseSlack(hdr, formBody)
	if err != nil {
		t.Fatalf("VerifyAndParseSlack: %v", err)
	}
	res, err := svc.ExecuteAction(ctx, act, "127.0.0.1", "req-1")
	if err != nil || !res.OK {
		t.Fatalf("ExecuteAction: res=%+v err=%v", res, err)
	}
	if len(qc.calls) != 1 || qc.calls[0] != "hold:acme/app#42" {
		t.Fatalf("unexpected queue calls: %v", qc.calls)
	}

	// Exact replay must be rejected.
	if _, err := svc.VerifyAndParseSlack(hdr, formBody); !errors.Is(err, ErrReplayDetected) {
		t.Fatalf("expected ErrReplayDetected on duplicate callback, got %v", err)
	}

	// Bad signature must be rejected.
	badHdr := hdr.Clone()
	badHdr.Set("X-Slack-Signature", "v0=deadbeef")
	if _, err := svc.VerifyAndParseSlack(badHdr, formBody); !errors.Is(err, ErrInvalidSig) {
		t.Fatalf("expected ErrInvalidSig, got %v", err)
	}

	// Username spoofing: mutable UserName matching allowlisted ID must be rejected.
	_, err = svc.ExecuteAction(ctx, ActionRequest{
		Provider: "slack", UserID: "U999", UserName: "U123", Action: "dequeue", Repo: "acme/app", PRNumber: 42,
	}, "127.0.0.1", "req-2")
	if !errors.Is(err, ErrUnauthorizedOp) {
		t.Fatalf("expected ErrUnauthorizedOp on username spoof, got %v", err)
	}

	audits, total, err := st.ListSecurityAudits(ctx, domain.SecurityAuditFilter{Action: string(domain.AuditActionChatOpsAction), Limit: 10})
	if err != nil || total != 2 || len(audits) != 2 {
		t.Fatalf("expected 2 chatops audit records (success + denied), got total=%d len=%d err=%v", total, len(audits), err)
	}
}

func TestFeishuSignedChallengeAndAction(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer func() { _ = st.Close() }()

	qc := &fakeQueueController{}
	now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)
	svc := NewService(Config{
		FeishuSigningSecret: "feishu-secret-xyz",
		AllowedUsers:        []string{"ou_1"},
		ReplayWindow:        5 * time.Minute,
	}, qc, st)
	svc.now = func() time.Time { return now }

	// 1. URL verification challenge
	chalBody := []byte(`{"type":"url_verification","challenge":"chal-token-999"}`)
	ts := strconv.FormatInt(now.Unix(), 10)
	nonce := "nonce-1"
	hdr := http.Header{
		"X-Lark-Request-Timestamp": []string{ts},
		"X-Lark-Request-Nonce":     []string{nonce},
		"X-Lark-Signature":         []string{SignFeishuCallback(ts, nonce, "feishu-secret-xyz", chalBody)},
	}
	out, err := svc.VerifyAndParseFeishu(hdr, chalBody)
	if err != nil || out.Challenge != "chal-token-999" {
		t.Fatalf("expected challenge response, got %+v err=%v", out, err)
	}

	// 2. Interactive retry action
	actBody := []byte(`{"operator":{"open_id":"ou_1","name":"bob"},"action":{"value":{"action":"retry","repo":"acme/api","pr_number":7}}}`)
	nonce2 := "nonce-2"
	hdr2 := http.Header{
		"X-Lark-Request-Timestamp": []string{ts},
		"X-Lark-Request-Nonce":     []string{nonce2},
		"X-Lark-Signature":         []string{SignFeishuCallback(ts, nonce2, "feishu-secret-xyz", actBody)},
	}
	out2, err := svc.VerifyAndParseFeishu(hdr2, actBody)
	if err != nil || out2.Action == nil {
		t.Fatalf("VerifyAndParseFeishu action failed: %+v err=%v", out2, err)
	}
	res, err := svc.ExecuteAction(ctx, *out2.Action, "127.0.0.1", "req-3")
	if err != nil || !res.OK {
		t.Fatalf("ExecuteAction feishu failed: %+v err=%v", res, err)
	}
	if len(qc.calls) != 1 || qc.calls[0] != "retry:acme/api#7" {
		t.Fatalf("unexpected queue calls: %v", qc.calls)
	}
}

func TestChatOpsFailClosedEmptyAllowlistFeishuTimestampAndReplayBounds(t *testing.T) {
	ctx := context.Background()
	qc := &fakeQueueController{}
	now := time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC)

	// 1. Empty allowlist must fail closed.
	emptySvc := NewService(Config{
		SlackSigningSecret: "s",
		ReplayWindow:       5 * time.Minute,
	}, qc, nil)
	if _, err := emptySvc.ExecuteAction(ctx, ActionRequest{
		Provider: "slack", UserID: "U123", UserName: "alice", Action: "hold", Repo: "acme/app", PRNumber: 1,
	}, "127.0.0.1", "req-empty"); !errors.Is(err, ErrUnauthorizedOp) {
		t.Fatalf("expected ErrUnauthorizedOp when AllowedUsers is empty, got %v", err)
	}
	if len(qc.calls) != 0 {
		t.Fatalf("empty allowlist must not execute queue actions, got %v", qc.calls)
	}

	// 2. Feishu verification-token fallback must require X-Lark-Request-Timestamp and enforce replay.
	tokSvc := NewService(Config{
		FeishuVerificationToken: "verify-tok-1",
		AllowedUsers:            []string{"ou_1"},
		ReplayWindow:            5 * time.Minute,
	}, qc, nil)
	tokSvc.now = func() time.Time { return now }
	body := []byte(`{"token":"verify-tok-1","operator":{"open_id":"ou_1","name":"bob"},"action":{"value":{"action":"hold","repo":"acme/app","pr_number":5}}}`)
	if _, err := tokSvc.VerifyAndParseFeishu(http.Header{}, body); !errors.Is(err, ErrInvalidSig) {
		t.Fatalf("expected ErrInvalidSig when Feishu timestamp is missing in token mode, got %v", err)
	}
	tsHdr := http.Header{
		"X-Lark-Request-Timestamp": []string{strconv.FormatInt(now.Unix(), 10)},
		"X-Lark-Request-Nonce":     []string{"n-tok-1"},
	}
	if _, err := tokSvc.VerifyAndParseFeishu(tsHdr, body); err != nil {
		t.Fatalf("expected valid timestamped Feishu token callback, got %v", err)
	}
	if _, err := tokSvc.VerifyAndParseFeishu(tsHdr, body); !errors.Is(err, ErrReplayDetected) {
		t.Fatalf("expected ErrReplayDetected on duplicate Feishu token callback, got %v", err)
	}

	// 3. Deterministic eviction bounds replaySeen map size.
	tokSvc.maxReplayEntries = 3
	for i := range 6 {
		tokSvc.now = func() time.Time { return now.Add(time.Duration(i) * time.Second) }
		key := "k-" + strconv.Itoa(i)
		if err := tokSvc.checkAndRecordReplay(key, now.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatalf("checkAndRecordReplay(%s): %v", key, err)
		}
		if len(tokSvc.replaySeen) > 3 {
			t.Fatalf("replaySeen exceeded max bound 3: got %d", len(tokSvc.replaySeen))
		}
	}
}
