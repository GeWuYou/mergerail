package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/GeWuYou/mergerail/internal/domain"
	"github.com/GeWuYou/mergerail/internal/forge"
)

func TestGetPullAndListOpenPullsPopulateAndCacheMergeBase(t *testing.T) {
	var compareCalls atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/acme/app/pulls/12", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"number": 12, "state": "open", "title": "feat", "mergeable": true,
			"base": map[string]any{"ref": "main", "sha": "base-sha-1"},
			"head": map[string]any{"ref": "feat", "sha": "head-sha-1"},
		})
	})
	mux.HandleFunc("GET /repos/acme/app/pulls", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"number": 12, "state": "open", "title": "feat", "mergeable": true,
				"base": map[string]any{"ref": "main", "sha": "base-sha-1"},
				"head": map[string]any{"ref": "feat", "sha": "head-sha-1"},
			},
			{
				"number": 13, "state": "open", "title": "identical", "mergeable": true,
				"base": map[string]any{"ref": "main", "sha": "same-sha"},
				"head": map[string]any{"ref": "same", "sha": "same-sha"},
			},
		})
	})
	mux.HandleFunc("GET /repos/acme/app/compare/base-sha-1...head-sha-1", func(w http.ResponseWriter, _ *http.Request) {
		compareCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":            "ahead",
			"merge_base_commit": map[string]any{"sha": "base-sha-1"},
		})
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	ctx := context.Background()
	cli := NewClient(server.URL, "gh-tok", server.Client())

	pr, err := cli.GetPull(ctx, "acme", "app", 12)
	if err != nil {
		t.Fatalf("GetPull: %v", err)
	}
	if pr.MergeBase != "base-sha-1" {
		t.Fatalf("expected MergeBase=base-sha-1, got %q", pr.MergeBase)
	}
	if compareCalls.Load() != 1 {
		t.Fatalf("expected 1 compare call, got %d", compareCalls.Load())
	}

	// Second GetPull and ListOpenPulls reuse cached MergeBase for (base-sha-1, head-sha-1),
	// and identical base/head skips compare altogether.
	pr2, err := cli.GetPull(ctx, "acme", "app", 12)
	if err != nil || pr2.MergeBase != "base-sha-1" {
		t.Fatalf("second GetPull failed: pr=%+v err=%v", pr2, err)
	}
	list, err := cli.ListOpenPulls(ctx, "acme", "app")
	if err != nil || len(list) != 2 {
		t.Fatalf("ListOpenPulls failed: list=%+v err=%v", list, err)
	}
	if list[0].MergeBase != "base-sha-1" || list[1].MergeBase != "same-sha" {
		t.Fatalf("unexpected MergeBase values: %q, %q", list[0].MergeBase, list[1].MergeBase)
	}
	if compareCalls.Load() != 1 {
		t.Fatalf("expected cached MergeBase to keep compareCalls at 1, got %d", compareCalls.Load())
	}
}

func TestUpdatePullBranchAndMergePull422Distinction(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /repos/acme/app/pulls/1/update-branch", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"There are no new commits on the base branch. Branch is already up to date."}`))
	})
	mux.HandleFunc("PUT /repos/acme/app/pulls/2/update-branch", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"merge conflict between base and head"}`))
	})
	mux.HandleFunc("PUT /repos/acme/app/pulls/3/update-branch", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Validation Failed","errors":[{"message":"merge conflict in go.mod"}]}`))
	})
	mux.HandleFunc("PUT /repos/acme/app/pulls/4/update-branch", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Pull request is not open"}`))
	})
	mux.HandleFunc("PUT /repos/acme/app/pulls/5/merge", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Merge conflict between base and head"}`))
	})
	mux.HandleFunc("PUT /repos/acme/app/pulls/6/merge", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Expected head sha does not match"}`))
	})
	mux.HandleFunc("PUT /repos/acme/app/pulls/7/merge", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"message":"Branch is already up to date"}`))
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	ctx := context.Background()
	cli := NewClient(server.URL, "gh-tok", server.Client())

	if err := cli.UpdatePullBranch(ctx, "acme", "app", 1, "merge"); err != nil {
		t.Fatalf("expected benign already-up-to-date 422 to return nil, got %v", err)
	}
	if err := cli.UpdatePullBranch(ctx, "acme", "app", 2, "merge"); !errors.Is(err, domain.ErrMergeConflict) {
		t.Fatalf("expected ErrMergeConflict for 422 conflict message, got %v", err)
	}
	if err := cli.UpdatePullBranch(ctx, "acme", "app", 3, "merge"); !errors.Is(err, domain.ErrMergeConflict) {
		t.Fatalf("expected ErrMergeConflict for 422 nested errors[] conflict, got %v", err)
	}
	if err := cli.UpdatePullBranch(ctx, "acme", "app", 4, "merge"); err == nil || errors.Is(err, domain.ErrMergeConflict) {
		t.Fatalf("expected non-conflict error for unrelated 422, got %v", err)
	}
	if _, err := cli.MergePull(ctx, "acme", "app", 5, forge.MergeOptions{Method: "merge"}); !errors.Is(err, domain.ErrMergeConflict) {
		t.Fatalf("expected ErrMergeConflict for 422 merge conflict, got %v", err)
	}
	if _, err := cli.MergePull(ctx, "acme", "app", 6, forge.MergeOptions{Method: "merge"}); !errors.Is(err, domain.ErrHeadDrift) {
		t.Fatalf("expected ErrHeadDrift for 422 head sha mismatch, got %v", err)
	}
	if _, err := cli.MergePull(ctx, "acme", "app", 7, forge.MergeOptions{Method: "merge"}); err == nil || errors.Is(err, domain.ErrMergeConflict) {
		t.Fatalf("expected non-conflict error for benign 422 on merge endpoint, got %v", err)
	}
}
