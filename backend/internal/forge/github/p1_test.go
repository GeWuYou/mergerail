package github

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func generateTestRSAPEM(t *testing.T) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	block := &pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	}
	return string(pem.EncodeToMemory(block))
}

func newGitHubAppTestServer(t *testing.T, exchanges, appCalls *atomic.Int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /app/installations/4242/access_tokens", func(w http.ResponseWriter, r *http.Request) {
		authHdr := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHdr, "Bearer ") || strings.Count(authHdr, ".") != 2 {
			t.Errorf("expected RS256 JWT bearer header, got %q", authHdr)
		}
		exchanges.Add(1)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":      "ghs_install_tok_1",
			"expires_at": time.Now().UTC().Add(55 * time.Minute).Format(time.RFC3339),
		})
	})
	mux.HandleFunc("GET /app", func(w http.ResponseWriter, r *http.Request) {
		authHdr := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHdr, "Bearer ") || strings.Count(authHdr, ".") != 2 {
			t.Errorf("GET /app must authenticate with App JWT, got %q", authHdr)
		}
		appCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 99, "slug": "mergerail", "name": "MergeRail"})
	})
	mux.HandleFunc("GET /installation/repositories", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ghs_install_tok_1" {
			t.Errorf("expected cached installation token, got %q", r.Header.Get("Authorization"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"total_count": 2,
			"repositories": []map[string]any{
				{"full_name": "acme/active", "default_branch": "main", "archived": false},
				{"full_name": "acme/old", "default_branch": "main", "archived": true},
			},
		})
	})
	mux.HandleFunc("GET /user", func(w http.ResponseWriter, _ *http.Request) {
		t.Errorf("GitHub App client must not call /user")
		w.WriteHeader(http.StatusForbidden)
	})
	mux.HandleFunc("GET /user/repos", func(w http.ResponseWriter, _ *http.Request) {
		t.Errorf("GitHub App client must not call /user/repos")
		w.WriteHeader(http.StatusForbidden)
	})
	return httptest.NewServer(mux)
}

func TestGitHubAppAuthJWTAndTokenCaching(t *testing.T) {
	pemStr := generateTestRSAPEM(t)
	var exchanges, appCalls atomic.Int32
	var refreshedInstall atomic.Int64

	srv := newGitHubAppTestServer(t, &exchanges, &appCalls)
	defer srv.Close()

	cli, err := NewClient(srv.URL, "", srv.Client()).WithAppAuth(AppAuthConfig{
		AppID:          99,
		InstallationID: 4242,
		PrivateKeyPEM:  pemStr,
		OnTokenRefreshed: func(_ context.Context, installID int64, _ time.Time) {
			refreshedInstall.Store(installID)
		},
	})
	if err != nil {
		t.Fatalf("WithAppAuth failed: %v", err)
	}
	ctx := context.Background()
	u1, err := cli.GetCurrentUser(ctx)
	if err != nil || u1.Login != "mergerail[bot]" || u1.ID != 99 {
		t.Fatalf("GetCurrentUser via /app failed: %+v err=%v", u1, err)
	}
	repos, err := cli.ListAccessibleRepos(ctx)
	if err != nil || len(repos) != 1 || repos[0].FullName != "acme/active" {
		t.Fatalf("ListAccessibleRepos via /installation/repositories failed: %+v err=%v", repos, err)
	}
	if _, err := cli.ListAccessibleRepos(ctx); err != nil {
		t.Fatalf("second ListAccessibleRepos failed: %v", err)
	}
	if appCalls.Load() != 1 || exchanges.Load() != 1 || refreshedInstall.Load() != 4242 {
		t.Fatalf("unexpected counters: appCalls=%d exchanges=%d install=%d", appCalls.Load(), exchanges.Load(), refreshedInstall.Load())
	}
}

type ghP1Fixture struct {
	fileFetches   atomic.Int32
	blobSawAuth   atomic.Bool
	rerunCalled   atomic.Bool
	patchRefBody  map[string]any
	patchBaseBody map[string]any
	client        *Client
	cleanup       func()
}

func newGitHubP1Fixture(t *testing.T) *ghP1Fixture {
	t.Helper()
	fx := &ghP1Fixture{}
	blobSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			fx.blobSawAuth.Store(true)
		}
		_, _ = w.Write([]byte("2026-01-01T00:00:00Z --- FAIL: TestFlakyAlpha\nBearer ghp_secret123456\n"))
	}))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/acme/app/branches", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{})
	})
	mux.HandleFunc("GET /repos/acme/app", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"full_name": "acme/app", "default_branch": "main"})
	})
	mux.HandleFunc("GET /repos/acme/app/branches/main/protection", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	mux.HandleFunc("GET /repos/acme/app/rules/branches/main", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"rs-v1"`)
		if r.Header.Get("If-None-Match") == `"rs-v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"type": "required_status_checks", "parameters": map[string]any{
				"strict_required_status_checks_policy": true,
				"required_status_checks":               []map[string]any{{"context": "ci/unit"}},
			}},
			{"type": "pull_request", "parameters": map[string]any{"required_approving_review_count": 1}},
		})
	})
	mux.HandleFunc("GET /repos/acme/app/contents/.github/merge-queue.toml", func(w http.ResponseWriter, r *http.Request) {
		fx.fileFetches.Add(1)
		w.Header().Set("ETag", `"cfg-v1"`)
		if r.Header.Get("If-None-Match") == `"cfg-v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"encoding": "base64",
			"content":  base64.StdEncoding.EncodeToString([]byte("batch_enabled = true\n")),
		})
	})
	mux.HandleFunc("POST /repos/acme/app/actions/runs/55/rerun-failed-jobs", func(w http.ResponseWriter, _ *http.Request) {
		fx.rerunCalled.Store(true)
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /repos/acme/app/actions/jobs/77/logs", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, blobSrv.URL+"/log.txt", http.StatusFound)
	})
	mux.HandleFunc("GET /orgs/acme/actions/runners", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"runners": []map[string]any{
				{"id": 1, "name": "linux-1", "status": "online", "busy": false, "labels": []map[string]any{{"name": "ubuntu-latest"}}},
			},
		})
	})
	mux.HandleFunc("PATCH /repos/acme/app/git/refs/heads/main", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&fx.patchRefBody)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("PATCH /repos/acme/app/pulls/12", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&fx.patchBaseBody)
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("GET /repos/acme/app/commits/sha-fail/check-runs", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"check_runs": []map[string]any{{"id": 301, "name": "unit", "status": "completed", "conclusion": "failure"}},
		})
	})
	mux.HandleFunc("GET /repos/acme/app/check-runs/301/annotations", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"path": "pkg/a_test.go", "title": "TestFlakyAlpha", "message": "--- FAIL: TestFlakyAlpha", "annotation_level": "failure"},
		})
	})
	srv := httptest.NewServer(mux)
	fx.client = NewClient(srv.URL, "ghp_tok", srv.Client())
	fx.cleanup = func() {
		srv.Close()
		blobSrv.Close()
	}
	return fx
}

func TestGitHubRulesetsAndETagCaching(t *testing.T) {
	fx := newGitHubP1Fixture(t)
	defer fx.cleanup()
	ctx := context.Background()

	bps, err := fx.client.ListBranchProtections(ctx, "acme", "app")
	if err != nil || len(bps) != 1 || !bps[0].EnableStatusCheck || !bps[0].BlockOnOutdatedBranch || bps[0].RequiredApprovals != 1 || len(bps[0].StatusCheckContexts) != 1 {
		t.Fatalf("rulesets ListBranchProtections failed: %+v err=%v", bps, err)
	}
	b1, ok1, err := fx.client.GetFileContent(ctx, "acme", "app", ".github/merge-queue.toml", "main")
	b2, ok2, err2 := fx.client.GetFileContent(ctx, "acme", "app", ".github/merge-queue.toml", "main")
	if err != nil || err2 != nil || !ok1 || !ok2 || string(b1) != string(b2) || fx.fileFetches.Load() != 2 {
		t.Fatalf("ETag GetFileContent mismatch: ok1=%v ok2=%v fetches=%d", ok1, ok2, fx.fileFetches.Load())
	}
}

func TestGitHubDiagnosticsRunnersAndRefs(t *testing.T) {
	fx := newGitHubP1Fixture(t)
	defer fx.cleanup()
	ctx := context.Background()

	if err := fx.client.RerunFailedActionJobs(ctx, "acme", "app", 55); err != nil || !fx.rerunCalled.Load() {
		t.Fatalf("RerunFailedActionJobs failed: err=%v called=%v", err, fx.rerunCalled.Load())
	}
	logTail, err := fx.client.GetActionJobLog(ctx, "acme", "app", 77)
	if err != nil || !strings.Contains(logTail, "TestFlakyAlpha") || strings.Contains(logTail, "ghp_secret") {
		t.Fatalf("GetActionJobLog failed: tail=%q err=%v", logTail, err)
	}
	if fx.blobSawAuth.Load() {
		t.Fatal("cross-host log redirect must strip Authorization header")
	}
	runners, err := fx.client.ListOrgRunners(ctx, "acme")
	if err != nil || len(runners) != 1 || !runners[0].Online {
		t.Fatalf("ListOrgRunners failed: %+v err=%v", runners, err)
	}
	if err := fx.client.UpdateBranchRef(ctx, "acme", "app", "main", "new-sha", false); err != nil || fx.patchRefBody["sha"] != "new-sha" {
		t.Fatalf("UpdateBranchRef failed: body=%+v err=%v", fx.patchRefBody, err)
	}
	if err := fx.client.UpdatePullBase(ctx, "acme", "app", 12, "main"); err != nil || fx.patchBaseBody["base"] != "main" {
		t.Fatalf("UpdatePullBase failed: body=%+v err=%v", fx.patchBaseBody, err)
	}
	anns, err := fx.client.ListCheckRunAnnotations(ctx, "acme", "app", "sha-fail")
	if err != nil || len(anns) != 1 || anns[0].Title != "TestFlakyAlpha" {
		t.Fatalf("ListCheckRunAnnotations failed: %+v err=%v", anns, err)
	}
}
