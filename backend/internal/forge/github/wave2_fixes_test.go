package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

func TestGetCombinedStatusPaginatesAndDeduplicatesLatestCheckRunByID(t *testing.T) {
	var pagesFetched atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/app/commits/abc123/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"state": "pending", "statuses": []any{}})
		case "/repos/acme/app/commits/abc123/check-runs":
			page := r.URL.Query().Get("page")
			pagesFetched.Add(1)
			if page == "1" {
				runs := make([]map[string]any, 0, 100)
				runs = append(runs, map[string]any{"id": 10, "name": "CI / test", "status": "completed", "conclusion": "failure", "html_url": "https://example.com/run/10"})
				for i := 1; i < 100; i++ {
					runs = append(runs, map[string]any{"id": 100 + i, "name": "other-" + string(rune('a'+(i%26))), "status": "completed", "conclusion": "success"})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"total_count": 101, "check_runs": runs})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"total_count": 101,
				"check_runs": []map[string]any{
					{"id": 500, "name": "CI / test", "status": "completed", "conclusion": "success", "html_url": "https://example.com/run/500"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli := NewClient(srv.URL, "tok", srv.Client())
	combined, err := cli.GetCombinedStatus(context.Background(), "acme", "app", "abc123")
	if err != nil {
		t.Fatalf("GetCombinedStatus: %v", err)
	}
	if pagesFetched.Load() != 2 {
		t.Fatalf("expected 2 check-runs pages fetched, got %d", pagesFetched.Load())
	}
	found := false
	for _, st := range combined.Statuses {
		if st.Context == "CI / test" {
			found = true
			if st.Status != "success" || st.TargetURL != "https://example.com/run/500" {
				t.Fatalf("expected latest rerun id=500 (success), got %+v", st)
			}
		}
	}
	if !found {
		t.Fatalf("expected CI / test in combined statuses, got %+v", combined.Statuses)
	}
}

func TestListOpenPullsDefersCompareAndClassifiesGitHub403RateLimit(t *testing.T) {
	var compareCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/app/pulls":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"number": 7, "state": "open", "title": "PR 7", "base": map[string]any{"ref": "main", "sha": "base-1"}, "head": map[string]any{"ref": "feat-7", "sha": "head-7"}},
			})
		case "/repos/acme/app/compare/base-1...head-7":
			compareCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"merge_base_commit": map[string]any{"sha": "base-1"}})
		case "/repos/acme/app/pulls/7/merge":
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("Retry-After", "45")
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "You have exceeded a secondary rate limit"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli := NewClient(srv.URL, "tok", srv.Client())
	pulls, err := cli.ListOpenPulls(context.Background(), "acme", "app")
	if err != nil || len(pulls) != 1 {
		t.Fatalf("ListOpenPulls: pulls=%+v err=%v", pulls, err)
	}
	if compareCalls.Load() != 0 {
		t.Fatalf("expected ListOpenPulls to issue 0 /compare calls, got %d", compareCalls.Load())
	}

	_, mergeErr := cli.MergePull(context.Background(), "acme", "app", 7, forge.MergeOptions{Method: "merge"})
	if !errors.Is(mergeErr, domain.ErrRateLimited) {
		t.Fatalf("expected GitHub 403 rate limit to return domain.ErrRateLimited, got %v", mergeErr)
	}
	if errors.Is(mergeErr, domain.ErrPermissionDenied) {
		t.Fatalf("GitHub 403 rate limit must NOT match domain.ErrPermissionDenied: %v", mergeErr)
	}
	var rlErr *domain.RateLimitError
	if !errors.As(mergeErr, &rlErr) || rlErr.RetryAfter != 45*time.Second {
		t.Fatalf("expected RetryAfter=45s, got %+v", rlErr)
	}
}
