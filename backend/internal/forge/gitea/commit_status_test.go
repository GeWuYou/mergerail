package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/GeWuYou/mergerail/internal/domain"
)

func TestReportCommitStatusSuccessAndTruncation(t *testing.T) {
	var sawMethod, sawPath, sawAuth string
	var gotBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawMethod = r.Method
		sawPath = r.URL.Path
		sawAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1,"status":"pending"}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "gt-secret", server.Client())
	longDesc := strings.Repeat("queue-status-字", 30) // > 255 runes
	err := client.ReportCommitStatus(
		context.Background(),
		"acme",
		"app",
		"abc1234567890",
		"  PENDING ",
		"mergerail/queue",
		longDesc,
		"https://mq.example.com/queues",
	)
	if err != nil {
		t.Fatalf("ReportCommitStatus returned error: %v", err)
	}
	if sawMethod != http.MethodPost || sawPath != "/api/v1/repos/acme/app/statuses/abc1234567890" {
		t.Fatalf("unexpected request: %s %s", sawMethod, sawPath)
	}
	if sawAuth != "token gt-secret" {
		t.Fatalf("unexpected auth header: %q", sawAuth)
	}
	if gotBody["state"] != "pending" || gotBody["context"] != "mergerail/queue" || gotBody["target_url"] != "https://mq.example.com/queues" {
		t.Fatalf("unexpected payload: %+v", gotBody)
	}
	desc, _ := gotBody["description"].(string)
	if utf8.RuneCountInString(desc) > maxGiteaStatusDescriptionRunes || !strings.HasSuffix(desc, "...") {
		t.Fatalf("expected truncated description <= %d runes ending with ..., got len=%d %q",
			maxGiteaStatusDescriptionRunes, utf8.RuneCountInString(desc), desc)
	}
}

func TestReportCommitStatusStateNormalizationAndValidation(t *testing.T) {
	var seenStates []string
	var sawTargetURLKey bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		seenStates = append(seenStates, body["state"].(string))
		_, sawTargetURLKey = body["target_url"]
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	client := NewClient(server.URL, "gt-secret", server.Client())
	ctx := context.Background()

	for _, tc := range []struct {
		in   string
		want string
	}{
		{"success", "success"},
		{"failure", "failure"},
		{"failed", "failure"},
		{"ERROR", "error"},
	} {
		if err := client.ReportCommitStatus(ctx, "acme", "app", "deadbeef", tc.in, "mergerail/queue", "ok", ""); err != nil {
			t.Fatalf("ReportCommitStatus(%q) failed: %v", tc.in, err)
		}
		if got := seenStates[len(seenStates)-1]; got != tc.want {
			t.Fatalf("state(%q) = %q, want %q", tc.in, got, tc.want)
		}
		if sawTargetURLKey {
			t.Fatal("expected empty target_url to be omitted from JSON payload")
		}
	}

	if err := client.ReportCommitStatus(ctx, "acme", "app", "", "success", "mergerail/queue", "ok", ""); err == nil {
		t.Fatal("expected error for empty sha")
	}
	if err := client.ReportCommitStatus(ctx, "acme", "app", "deadbeef", "", "mergerail/queue", "ok", ""); err == nil {
		t.Fatal("expected error for empty state")
	}
	if err := client.ReportCommitStatus(ctx, "acme", "app", "deadbeef", "bogus", "mergerail/queue", "ok", ""); err == nil {
		t.Fatal("expected error for invalid state")
	}
	if err := client.ReportCommitStatus(ctx, "acme", "app", "deadbeef", "success", "  ", "ok", ""); err == nil {
		t.Fatal("expected error for empty context")
	}
}

func TestReportCommitStatusHTTPErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"token lacks write:repository scope"}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "gt-secret", server.Client())
	err := client.ReportCommitStatus(context.Background(), "acme", "app", "deadbeef", "failure", "mergerail/queue", "failed", "")
	if !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("expected domain.ErrPermissionDenied, got %v", err)
	}
}
