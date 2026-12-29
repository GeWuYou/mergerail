package github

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

func TestReportCommitStatusSuccessAnd140CharTruncation(t *testing.T) {
	var sawMethod, sawPath, sawVersion string
	var gotBody map[string]any

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawMethod = r.Method
		sawPath = r.URL.Path
		sawVersion = r.Header.Get("X-GitHub-Api-Version")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":1,"state":"success"}`))
	}))
	defer server.Close()

	cli := NewClient(server.URL, "gh-tok", server.Client())
	longDesc := strings.Repeat("merge-queue-检查-", 15) // > 140 runes
	err := cli.ReportCommitStatus(
		context.Background(),
		"acme",
		"app",
		"0123456789abcdef",
		"SUCCESS",
		"mergerail/queue",
		longDesc,
		"https://mq.example.com/queues/1",
	)
	if err != nil {
		t.Fatalf("ReportCommitStatus returned error: %v", err)
	}
	if sawMethod != http.MethodPost || sawPath != "/repos/acme/app/statuses/0123456789abcdef" {
		t.Fatalf("unexpected request: %s %s", sawMethod, sawPath)
	}
	if sawVersion != githubAPIVersion {
		t.Fatalf("unexpected X-GitHub-Api-Version: %q", sawVersion)
	}
	if gotBody["state"] != "success" || gotBody["context"] != "mergerail/queue" || gotBody["target_url"] != "https://mq.example.com/queues/1" {
		t.Fatalf("unexpected payload: %+v", gotBody)
	}
	desc, _ := gotBody["description"].(string)
	if n := utf8.RuneCountInString(desc); n > 140 || !strings.HasSuffix(desc, "...") {
		t.Fatalf("expected description truncated to <= 140 runes ending with ..., got %d runes: %q", n, desc)
	}
}

func TestReportCommitStatusValidationAndErrors(t *testing.T) {
	var sawTargetURL bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, sawTargetURL = body["target_url"]
		if body["state"] == "error" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No commit found for SHA"}`))
			return
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer server.Close()

	cli := NewClient(server.URL, "gh-tok", server.Client())
	ctx := context.Background()

	if err := cli.ReportCommitStatus(ctx, "acme", "app", "deadbeef", "failure", "mergerail/queue", "conflict", ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sawTargetURL {
		t.Fatal("expected empty target_url to be omitted")
	}
	if err := cli.ReportCommitStatus(ctx, "acme", "app", "deadbeef", "error", "mergerail/queue", "err", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected domain.ErrNotFound, got %v", err)
	}
	if err := cli.ReportCommitStatus(ctx, "acme", "app", "", "pending", "mergerail/queue", "ok", ""); err == nil {
		t.Fatal("expected error for empty sha")
	}
	if err := cli.ReportCommitStatus(ctx, "acme", "app", "deadbeef", "unknown", "mergerail/queue", "ok", ""); err == nil {
		t.Fatal("expected error for unknown state")
	}
	if err := cli.ReportCommitStatus(ctx, "acme", "app", "deadbeef", "pending", "", "ok", ""); err == nil {
		t.Fatal("expected error for empty context")
	}
}
