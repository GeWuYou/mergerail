package resolver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRebaseFirstResolverCleanRebaseAndConflictAbort(t *testing.T) {
	ctx := context.Background()

	// Clean rebase: PR edits a.txt, main edits b.txt (disjoint, cleanly rebaseable)
	cleanFix := setupConflictFixture(t,
		map[string]string{"a.txt": "base-a\n", "b.txt": "base-b\n"},
		map[string]string{"b.txt": "main-b\n"},
		map[string]string{"a.txt": "pr-a\n"},
	)
	reb := NewRebaseFirstResolver(RebaseResolverConfig{
		Enabled:       true,
		WorkDir:       filepath.Join(t.TempDir(), "work"),
		RemoteURLFunc: func(string) string { return cleanFix.bareDir },
	})
	req := Request{
		RepoFullName: "acme/app",
		PRNumber:     7,
		BaseBranch:   "main",
		HeadBranch:   "feat/pr-7",
		BaseSHA:      cleanFix.baseSHA,
		HeadSHA:      cleanFix.headSHA,
	}
	res, err := reb.Resolve(ctx, req)
	if err != nil || !res.Resolved || res.NewHead == "" || res.NewHead == cleanFix.headSHA {
		t.Fatalf("expected clean rebase success, got res=%+v err=%v", res, err)
	}
	remoteHead := runTestGit(t, cleanFix.bareDir, "rev-parse", "refs/heads/feat/pr-7")
	if remoteHead != res.NewHead {
		t.Fatalf("expected pushed branch head %s, got %s", res.NewHead, remoteHead)
	}

	// Conflicting rebase: both PR and main edit same line of a.txt -> clean abort without error
	confFix := setupConflictFixture(t,
		map[string]string{"a.txt": "line1\n"},
		map[string]string{"a.txt": "main-edit\n"},
		map[string]string{"a.txt": "pr-edit\n"},
	)
	rebConf := NewRebaseFirstResolver(RebaseResolverConfig{
		Enabled:       true,
		WorkDir:       filepath.Join(t.TempDir(), "work2"),
		RemoteURLFunc: func(string) string { return confFix.bareDir },
	})
	confRes, err := rebConf.Resolve(ctx, Request{
		RepoFullName: "acme/app",
		PRNumber:     8,
		BaseBranch:   "main",
		HeadBranch:   "feat/pr-7",
		BaseSHA:      confFix.baseSHA,
		HeadSHA:      confFix.headSHA,
	})
	if err != nil || confRes.Resolved || confRes.SkippedBy != "rebase_conflict" {
		t.Fatalf("expected rebase_conflict skip, got res=%+v err=%v", confRes, err)
	}
}

func TestExternalWebhookResolverHMACAndChainResolver(t *testing.T) {
	ctx := context.Background()
	const secret = "whsec-test-resolver"

	var sigVerified bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ts := r.Header.Get(TimestampHeader)
		sig := r.Header.Get(SignatureHeader)
		sigVerified = VerifyPayloadSignature(secret, ts, body, sig)
		if !sigVerified {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"resolved": true,
			"new_head": "resolved-sha-999",
			"summary":  "Resolved via external worker",
		})
	}))
	defer srv.Close()

	ext := NewExternalWebhookResolver(ExternalWebhookConfig{
		EndpointURL: srv.URL,
		Secret:      secret,
		Timeout:     5 * time.Second,
		HTTPClient:  srv.Client(),
	})

	chain := &ChainResolver{
		Resolvers: []ConflictResolver{NoopResolver{}, ext},
	}
	if !strings.Contains(chain.Name(), "external-webhook") {
		t.Fatalf("unexpected chain name: %q", chain.Name())
	}
	req := Request{
		RepoFullName: "acme/app",
		PRNumber:     19,
		BaseBranch:   "main",
		HeadBranch:   "feat/x",
		BaseSHA:      "base-1",
		HeadSHA:      "head-1",
	}
	if ok, reason := chain.CanResolve(ctx, req); !ok {
		t.Fatalf("expected chain CanResolve=true, got reason=%q", reason)
	}
	res, err := chain.Resolve(ctx, req)
	if err != nil || !res.Resolved || res.NewHead != "resolved-sha-999" || !sigVerified {
		t.Fatalf("expected external webhook resolution success with valid HMAC, got res=%+v err=%v verified=%v", res, err, sigVerified)
	}
}
