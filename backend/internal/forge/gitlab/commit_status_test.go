package gitlab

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

func TestReportCommitStatusStateMappingAndEndpoint(t *testing.T) {
	type captured struct {
		method string
		path   string
		token  string
		body   map[string]any
	}
	var reqs []captured

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		reqs = append(reqs, captured{
			method: r.Method,
			path:   r.URL.EscapedPath(),
			token:  r.Header.Get("PRIVATE-TOKEN"),
			body:   body,
		})
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1}`))
	}))
	defer server.Close()

	cli := NewClient(server.URL, "gl-tok", server.Client())
	ctx := context.Background()

	cases := []struct {
		in        string
		wantState string
		targetURL string
	}{
		{"pending", "pending", "https://mq.example.com/queues"},
		{"success", "success", ""},
		{"failure", "failed", "https://mq.example.com/queues"},
		{"error", "failed", ""},
	}
	for i, tc := range cases {
		if err := cli.ReportCommitStatus(ctx, "acme", "app", "sha1234567", tc.in, "mergerail/queue", "status text", tc.targetURL); err != nil {
			t.Fatalf("ReportCommitStatus(%q) failed: %v", tc.in, err)
		}
		got := reqs[i]
		if got.method != http.MethodPost || got.path != "/api/v4/projects/acme%2Fapp/statuses/sha1234567" {
			t.Fatalf("unexpected request: %s %s", got.method, got.path)
		}
		if got.token != "gl-tok" {
			t.Fatalf("unexpected PRIVATE-TOKEN: %q", got.token)
		}
		if got.body["state"] != tc.wantState || got.body["name"] != "mergerail/queue" || got.body["description"] != "status text" {
			t.Fatalf("unexpected body for %q: %+v", tc.in, got.body)
		}
		if tc.targetURL == "" {
			if _, exists := got.body["target_url"]; exists {
				t.Fatalf("expected empty target_url omitted for %q", tc.in)
			}
		} else if got.body["target_url"] != tc.targetURL {
			t.Fatalf("unexpected target_url for %q: %+v", tc.in, got.body["target_url"])
		}
	}
}

func TestReportCommitStatusTruncationValidationAndErrors(t *testing.T) {
	var sawDesc string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sawDesc, _ = body["description"].(string)
		if strings.HasSuffix(r.URL.EscapedPath(), "/missing") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"404 Commit Not Found"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	cli := NewClient(server.URL, "gl-tok", server.Client())
	ctx := context.Background()

	longDesc := strings.Repeat("gitlab-status-字", 30)
	if err := cli.ReportCommitStatus(ctx, "acme", "app", "abcdef01", "success", "mergerail/queue", longDesc, ""); err != nil {
		t.Fatalf("ReportCommitStatus failed: %v", err)
	}
	if utf8.RuneCountInString(sawDesc) > maxGitLabStatusDescriptionRunes || !strings.HasSuffix(sawDesc, "...") {
		t.Fatalf("expected truncated description <= %d runes, got %d: %q",
			maxGitLabStatusDescriptionRunes, utf8.RuneCountInString(sawDesc), sawDesc)
	}

	if err := cli.ReportCommitStatus(ctx, "acme", "app", "missing", "failure", "mergerail/queue", "fail", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected domain.ErrNotFound, got %v", err)
	}
	if err := cli.ReportCommitStatus(ctx, "acme", "app", "", "success", "mergerail/queue", "ok", ""); err == nil {
		t.Fatal("expected error for empty sha")
	}
	if err := cli.ReportCommitStatus(ctx, "acme", "app", "abcdef01", "unknown", "mergerail/queue", "ok", ""); err == nil {
		t.Fatal("expected error for invalid state")
	}
	if err := cli.ReportCommitStatus(ctx, "acme", "app", "abcdef01", "success", "", "ok", ""); err == nil {
		t.Fatal("expected error for empty context")
	}
}
