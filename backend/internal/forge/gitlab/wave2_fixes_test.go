package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGitLabListPullReviewsDetectsStaleApprovalSHAAndPaginatesDiffs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/api/v4/projects/acme%2Fapp/merge_requests/15/approvals":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sha": "head-v2",
				"approved_by": []map[string]any{
					{"user": map[string]any{"id": 1, "username": "alice"}},
					{"user": map[string]any{"id": 2, "username": "bob"}},
				},
			})
		case "/api/v4/projects/acme%2Fapp/merge_requests/15/versions":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 2, "head_commit_sha": "head-v2", "created_at": "2026-12-29T12:00:00Z"},
				{"id": 1, "head_commit_sha": "head-v1", "created_at": "2026-12-29T10:00:00Z"},
			})
		case "/api/v4/projects/acme%2Fapp/merge_requests/15/notes":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 10, "system": true, "body": "approved this merge request", "author": map[string]any{"id": 1, "username": "alice"}, "created_at": "2026-12-29T11:00:00Z"},
				{"id": 11, "system": true, "body": "approved this merge request", "author": map[string]any{"id": 2, "username": "bob"}, "created_at": "2026-12-29T12:30:00Z"},
			})
		case "/api/v4/projects/acme%2Fapp/merge_requests/15/diffs":
			page := r.URL.Query().Get("page")
			if page == "1" {
				batch := make([]map[string]any, 0, 100)
				for i := 0; i < 100; i++ {
					batch = append(batch, map[string]any{"new_path": "pkg/f" + string(rune('a'+(i%26))) + string(rune('0'+(i/26))) + ".go"})
				}
				_ = json.NewEncoder(w).Encode(batch)
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{"new_path": "pkg/page2.go"}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli := NewClient(srv.URL, "gl-tok", srv.Client())
	reviews, err := cli.ListPullReviews(context.Background(), "acme", "app", 15)
	if err != nil {
		t.Fatalf("ListPullReviews: %v", err)
	}
	byUser := map[string]string{}
	for _, r := range reviews {
		if r.State == "APPROVED" {
			byUser[r.User] = r.CommitID
		}
	}
	if byUser["alice"] != "head-v1" {
		t.Fatalf("expected stale approval from alice to resolve to head-v1, got %q", byUser["alice"])
	}
	if byUser["bob"] != "head-v2" {
		t.Fatalf("expected fresh approval from bob to resolve to head-v2, got %q", byUser["bob"])
	}

	files, err := cli.ListPullFiles(context.Background(), "acme", "app", 15)
	if err != nil {
		t.Fatalf("ListPullFiles: %v", err)
	}
	if len(files) != 101 {
		t.Fatalf("expected 101 paginated diff files, got %d", len(files))
	}
}
