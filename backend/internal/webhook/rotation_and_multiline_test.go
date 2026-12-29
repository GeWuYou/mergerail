package webhook

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/GeWuYou/mergerail/internal/httpresponse"
	"github.com/gin-gonic/gin"
)

func signHMAC(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestDualSecretWebhookRotation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewHandler("primary-secret", nil, httpresponse.NewWriter(nil), nil).
		WithSecondarySecret("secondary-secret")

	r := gin.New()
	r.POST("/webhook", h.Handle)

	payload := []byte(`{"zen":"ping"}`)
	for _, tc := range []struct {
		name     string
		secret   string
		wantCode int
	}{
		{"primary accepted", "primary-secret", http.StatusOK},
		{"secondary accepted during rotation", "secondary-secret", http.StatusOK},
		{"unknown rejected", "wrong-secret", http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/webhook", bytes.NewReader(payload))
			req.Header.Set("X-GitHub-Event", "ping")
			req.Header.Set("X-Hub-Signature-256", signHMAC(tc.secret, payload))
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("expected %d, got %d body=%s", tc.wantCode, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestIsMergeRailCommandMultilineAndFences(t *testing.T) {
	cases := []struct {
		body string
		want bool
	}{
		{"LGTM!\n/mergerail merge", true},
		{"Looks great\n\n/mergerail priority high", true},
		{"```\n/mergerail merge\n```", false},
		{"> /mergerail merge\nThanks!", false},
		{"Just a normal review comment", false},
	}
	for _, tc := range cases {
		if got := isMergeRailCommand(tc.body); got != tc.want {
			t.Errorf("isMergeRailCommand(%q) = %v, want %v", tc.body, got, tc.want)
		}
	}
}
