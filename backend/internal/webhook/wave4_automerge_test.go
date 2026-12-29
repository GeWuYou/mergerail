package webhook

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/gin-gonic/gin"
)

type spyWebhookNotifier struct {
	botLogin string
	notified []string
}

func (s *spyWebhookNotifier) NotifyRepo(owner, repo string) {
	s.notified = append(s.notified, owner+"/"+repo)
}

func (s *spyWebhookNotifier) BotLogin() string {
	return s.botLogin
}

func signGitHubBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestGitHubAutoMergeAndMergeGroupWebhooks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := "gh-webhook-secret"
	notifier := &spyWebhookNotifier{botLogin: "mergerail-bot"}
	h := NewHandler(secret, notifier, httpresponse.NewWriter(nil), nil).WithForgeType(forge.TypeGitHub)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	h.now = func() time.Time { return now }

	r := gin.New()
	r.POST("/webhook", h.Handle)

	// 1. GitHub pull_request auto_merge_enabled must NOT be ignored even if sender matches bot login.
	for _, action := range []string{"auto_merge_enabled", "auto_merge_disabled"} {
		body := []byte(`{"action":"` + action + `","repository":{"full_name":"acme/app"},"sender":{"login":"mergerail-bot"}}`)
		req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
		req.Header.Set("X-GitHub-Event", "pull_request")
		req.Header.Set("X-GitHub-Delivery", "del-"+action)
		req.Header.Set("X-Hub-Signature-256", signGitHubBody(secret, body))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("action=%s expected 202, got %d (%s)", action, rec.Code, rec.Body.String())
		}
	}
	if len(notifier.notified) != 2 {
		t.Fatalf("expected 2 wakeups for auto_merge_enabled/disabled, got %v", notifier.notified)
	}

	// 2. GitHub merge_group checks_requested extracts head_sha as BurstSHA and coalesces bursts.
	mgBody := []byte(`{"action":"checks_requested","merge_group":{"head_sha":"deadbeef1234"},"repository":{"full_name":"acme/app"},"sender":{"login":"octocat"}}`)
	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(mgBody))
		req.Header.Set("X-GitHub-Event", "merge_group")
		req.Header.Set("X-GitHub-Delivery", "del-mg-"+string(rune('a'+i)))
		req.Header.Set("X-Hub-Signature-256", signGitHubBody(secret, mgBody))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("merge_group #%d expected 202, got %d (%s)", i, rec.Code, rec.Body.String())
		}
	}
	// Second identical burst within 500ms should coalesce -> only 1 additional wakeup (total 3).
	if len(notifier.notified) != 3 {
		t.Fatalf("expected merge_group burst coalesced to 3 total wakeups, got %d (%v)", len(notifier.notified), notifier.notified)
	}

	// 3. merge_group destroyed uses a distinct action key -> wakes immediately.
	mgDestroyed := []byte(`{"action":"destroyed","merge_group":{"head_sha":"deadbeef1234"},"repository":{"full_name":"acme/app"},"sender":{"login":"octocat"}}`)
	reqDest := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(mgDestroyed))
	reqDest.Header.Set("X-GitHub-Event", "merge_group")
	reqDest.Header.Set("X-GitHub-Delivery", "del-mg-destroyed")
	reqDest.Header.Set("X-Hub-Signature-256", signGitHubBody(secret, mgDestroyed))
	recDest := httptest.NewRecorder()
	r.ServeHTTP(recDest, reqDest)
	if recDest.Code != http.StatusAccepted || len(notifier.notified) != 4 {
		t.Fatalf("expected merge_group destroyed wakeup (total 4), got code=%d wakeups=%d", recDest.Code, len(notifier.notified))
	}
}

func TestGitLabMergeRequestAutoMergeWebhook(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := "gl-token-secret"
	notifier := &spyWebhookNotifier{botLogin: "mergerail-bot"}
	h := NewHandler(secret, notifier, httpresponse.NewWriter(nil), nil).WithForgeType(forge.TypeGitLab)

	r := gin.New()
	r.POST("/webhook", h.Handle)

	body := []byte(`{
		"object_kind":"merge_request",
		"project":{"path_with_namespace":"acme/app"},
		"user":{"username":"alice"},
		"object_attributes":{"iid":7,"action":"update","merge_when_pipeline_succeeds":true,"auto_merge_enabled":true}
	}`)
	req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(body))
	req.Header.Set("X-Gitlab-Event", "Merge Request Hook")
	req.Header.Set("X-Gitlab-Token", secret)
	req.Header.Set("X-Gitlab-Event-UUID", "gl-uuid-1")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || len(notifier.notified) != 1 || notifier.notified[0] != "acme/app" {
		t.Fatalf("expected GitLab MR auto-merge wakeup, got code=%d notified=%v", rec.Code, notifier.notified)
	}
}
