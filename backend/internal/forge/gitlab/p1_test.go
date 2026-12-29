package gitlab

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type glP1Fixture struct {
	retriedJob       atomic.Int64
	protectedFetches atomic.Int32
	updatedTarget    string
	client           *Client
	cleanup          func()
}

func newGitLabP1Fixture(t *testing.T) *glP1Fixture {
	t.Helper()
	fx := &glP1Fixture{}
	routes := map[string]http.HandlerFunc{
		"GET /api/v4/projects/org%2Fsub%2Fapp": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"path_with_namespace": "org/sub/app", "default_branch": "main", "jobs_enabled": true})
		},
		"GET /api/v4/projects/org%2Fsub%2Fapp/pipelines": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 101, "iid": 1, "ref": "feat/a", "sha": "sha-push-only", "status": "success", "source": "push"},
				{"id": 102, "iid": 2, "ref": "feat/b", "sha": "sha-mr", "status": "failed", "source": "merge_request_event"},
				{"id": 103, "iid": 3, "ref": "feat/b", "sha": "sha-mr", "status": "success", "source": "push"},
			})
		},
		"GET /api/v4/projects/org%2Fsub%2Fapp/pipelines/102/jobs": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 501, "name": "test-go", "status": "failed"},
				{"id": 502, "name": "lint", "status": "success"},
			})
		},
		"POST /api/v4/projects/org%2Fsub%2Fapp/jobs/501/retry": func(w http.ResponseWriter, _ *http.Request) {
			fx.retriedJob.Store(501)
			w.WriteHeader(http.StatusCreated)
		},
		"GET /api/v4/projects/org%2Fsub%2Fapp/jobs/501/trace": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("--- FAIL: TestSubgroup\nglpat_supersecret\n"))
		},
		"GET /api/v4/projects/org%2Fsub%2Fapp/runners": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 9, "description": "gl-runner-1", "online": true, "status": "online", "tag_list": []string{"docker"}},
			})
		},
		"GET /api/v4/projects/org%2Fsub%2Fapp/jobs": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": 701, "name": "build", "status": "pending", "tag_list": []string{"docker"}},
			})
		},
		"GET /api/v4/projects/org%2Fsub%2Fapp/protected_branches": func(w http.ResponseWriter, r *http.Request) {
			fx.protectedFetches.Add(1)
			w.Header().Set("ETag", `"pb-1"`)
			if r.Header.Get("If-None-Match") == `"pb-1"` {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			_ = json.NewEncoder(w).Encode([]map[string]any{{"name": "main"}})
		},
		"GET /api/v4/projects/org%2Fsub%2Fapp/approval_rules": func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode([]map[string]any{})
		},
		"PUT /api/v4/projects/org%2Fsub%2Fapp/merge_requests/14": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			fx.updatedTarget = body["target_branch"]
			w.WriteHeader(http.StatusOK)
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h, ok := routes[r.Method+" "+r.URL.EscapedPath()]; ok {
			h(w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	fx.client = NewClient(srv.URL, "gl-secret", srv.Client())
	fx.cleanup = srv.Close
	return fx
}

func TestGitLabSubgroupsAndPushPipelines(t *testing.T) {
	fx := newGitLabP1Fixture(t)
	defer fx.cleanup()
	ctx := context.Background()

	repo, err := fx.client.GetRepo(ctx, "org/sub", "app")
	if err != nil || repo.FullName != "org/sub/app" {
		t.Fatalf("subgroup GetRepo failed: %+v err=%v", repo, err)
	}
	runs, err := fx.client.ListActionRuns(ctx, "org/sub", "app", 20)
	if err != nil || len(runs) != 3 {
		t.Fatalf("ListActionRuns failed: %+v err=%v", runs, err)
	}
	if runs[0].Event != "pull_request" {
		t.Fatalf("expected push-only pipeline to normalize as pull_request, got %q", runs[0].Event)
	}
	if runs[1].Event != "pull_request" || runs[2].Event != "push" {
		t.Fatalf("expected MR pipeline to keep push sibling as push, got %q and %q", runs[1].Event, runs[2].Event)
	}
}

func TestGitLabDiagnosticsRunnersETagAndLRU(t *testing.T) {
	fx := newGitLabP1Fixture(t)
	defer fx.cleanup()
	ctx := context.Background()

	if err := fx.client.RerunFailedActionJobs(ctx, "org/sub", "app", 102); err != nil || fx.retriedJob.Load() != 501 {
		t.Fatalf("RerunFailedActionJobs failed: retried=%d err=%v", fx.retriedJob.Load(), err)
	}
	trace, err := fx.client.GetActionJobLog(ctx, "org/sub", "app", 501)
	if err != nil || !strings.Contains(trace, "TestSubgroup") || strings.Contains(trace, "glpat_supersecret") {
		t.Fatalf("GetActionJobLog failed: trace=%q err=%v", trace, err)
	}
	runners, err := fx.client.ListRepoRunners(ctx, "org/sub", "app")
	if err != nil || len(runners) != 1 || !runners[0].Online {
		t.Fatalf("ListRepoRunners failed: %+v err=%v", runners, err)
	}
	jobs, err := fx.client.ListRepoJobs(ctx, "org/sub", "app", "queued", 10)
	if err != nil || len(jobs) != 1 || jobs[0].Name != "build" {
		t.Fatalf("ListRepoJobs failed: %+v err=%v", jobs, err)
	}
	if err := fx.client.UpdatePullBase(ctx, "org/sub", "app", 14, "main"); err != nil || fx.updatedTarget != "main" {
		t.Fatalf("UpdatePullBase failed: target=%q err=%v", fx.updatedTarget, err)
	}
	if _, err := fx.client.ListBranchProtections(ctx, "org/sub", "app"); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.client.ListBranchProtections(ctx, "org/sub", "app"); err != nil {
		t.Fatal(err)
	}
	if fx.protectedFetches.Load() != 2 {
		t.Fatalf("expected 2 requests with ETag revalidation, got %d", fx.protectedFetches.Load())
	}
	for i := 1; i <= maxNoteMRCacheSize+25; i++ {
		fx.client.rememberNoteMR("org/sub", "app", int64(i), i)
	}
	if fx.client.noteMR.Len() != maxNoteMRCacheSize {
		t.Fatalf("expected noteMR cache bounded at %d, got %d", maxNoteMRCacheSize, fx.client.noteMR.Len())
	}
}
