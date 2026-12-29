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

func TestMergePullDeletesHeadBranchWhenRequestedForNonForkOnly(t *testing.T) {
	var deletedRefs []string
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /repos/acme/app/pulls/10/merge", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"merged": true, "sha": "merged-sha-10"})
	})
	mux.HandleFunc("GET /repos/acme/app/pulls/10", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"number": 10, "state": "closed", "merged": true,
			"base": map[string]any{"ref": "main", "sha": "base-sha", "repo": map[string]any{"full_name": "acme/app"}},
			"head": map[string]any{"ref": "feat/clean-me", "sha": "head-sha", "repo": map[string]any{"full_name": "acme/app"}},
		})
	})
	mux.HandleFunc("PUT /repos/acme/app/pulls/11/merge", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"merged": true, "sha": "merged-sha-11"})
	})
	mux.HandleFunc("GET /repos/acme/app/pulls/11", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"number": 11, "state": "closed", "merged": true,
			"base": map[string]any{"ref": "main", "sha": "base-sha", "repo": map[string]any{"full_name": "acme/app"}},
			"head": map[string]any{"ref": "feat/fork-branch", "sha": "head-sha", "repo": map[string]any{"full_name": "contrib/app"}},
		})
	})
	mux.HandleFunc("DELETE /repos/acme/app/git/refs/{ref...}", func(w http.ResponseWriter, r *http.Request) {
		deletedRefs = append(deletedRefs, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	ctx := context.Background()
	cli := NewClient(server.URL, "gh-tok", server.Client())

	sha, err := cli.MergePull(ctx, "acme", "app", 10, forge.MergeOptions{Method: "merge", DeleteBranchAfterMerge: true})
	if err != nil || sha != "merged-sha-10" {
		t.Fatalf("MergePull #10 failed: sha=%q err=%v", sha, err)
	}
	if len(deletedRefs) != 1 || deletedRefs[0] != "/repos/acme/app/git/refs/heads/feat/clean-me" {
		t.Fatalf("expected head branch deletion for same-repo PR #10, got %v", deletedRefs)
	}

	// Fork PR must NOT delete head branch in base repo.
	sha, err = cli.MergePull(ctx, "acme", "app", 11, forge.MergeOptions{Method: "merge", DeleteBranchAfterMerge: true})
	if err != nil || sha != "merged-sha-11" {
		t.Fatalf("MergePull #11 failed: sha=%q err=%v", sha, err)
	}
	if len(deletedRefs) != 1 {
		t.Fatalf("expected fork PR #11 not to delete branch, got %v", deletedRefs)
	}
}

func TestListPullReviewsPopulatesCommitID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/acme/app/pulls/21/reviews", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"id":           101,
				"user":         map[string]any{"id": 1, "login": "alice"},
				"state":        "APPROVED",
				"commit_id":    "  sha-approved-1  ",
				"submitted_at": "2026-12-25T10:00:00Z",
			},
			{
				"id":           102,
				"user":         map[string]any{"id": 2, "login": "bob"},
				"state":        "CHANGES_REQUESTED",
				"commit_id":    "sha-changes-2",
				"submitted_at": "2026-12-25T11:00:00Z",
			},
			{
				"id":           103,
				"user":         map[string]any{"id": 3, "login": "carol"},
				"state":        "DISMISSED",
				"commit_id":    "sha-old-3",
				"submitted_at": "2026-12-25T12:00:00Z",
			},
		})
	})

	server := httptest.NewServer(mux)
	defer server.Close()

	cli := NewClient(server.URL, "gh-tok", server.Client())
	reviews, err := cli.ListPullReviews(context.Background(), "acme", "app", 21)
	if err != nil {
		t.Fatalf("ListPullReviews failed: %v", err)
	}
	if len(reviews) != 3 {
		t.Fatalf("expected 3 reviews, got %d", len(reviews))
	}
	if reviews[0].CommitID != "sha-approved-1" || reviews[0].State != "APPROVED" || reviews[0].Dismissed {
		t.Fatalf("unexpected review[0]: %+v", reviews[0])
	}
	if reviews[1].CommitID != "sha-changes-2" || reviews[1].State != "REQUEST_CHANGES" {
		t.Fatalf("unexpected review[1]: %+v", reviews[1])
	}
	if reviews[2].CommitID != "sha-old-3" || !reviews[2].Dismissed {
		t.Fatalf("unexpected review[2]: %+v", reviews[2])
	}
}
