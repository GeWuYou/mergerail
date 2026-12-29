package resolver

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/notify"
)

const (
	// SignatureHeader is the HMAC-SHA256 signature header sent to external conflict resolver webhooks.
	SignatureHeader = "X-MergeRail-Signature-256"
	// TimestampHeader carries the Unix timestamp (seconds) paired with the HMAC signature.
	TimestampHeader = "X-MergeRail-Timestamp"
)

// ExternalWebhookConfig configures ExternalWebhookResolver matching docs/conflict-resolver-spec.md.
type ExternalWebhookConfig struct {
	EndpointURL  string
	Secret       string
	Timeout      time.Duration
	AllowedHosts []string
	HTTPClient   *http.Client
	Now          func() time.Time
}

// ExternalWebhookResolver delegates conflict resolution to an HMAC-signed external worker service.
type ExternalWebhookResolver struct {
	cfg          ExternalWebhookConfig
	customClient bool
}

// NewExternalWebhookResolver constructs an ExternalWebhookResolver from cfg with SSRF dialer
// protection and HTTP redirect rejection.
func NewExternalWebhookResolver(cfg ExternalWebhookConfig) *ExternalWebhookResolver {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	customClient := cfg.HTTPClient != nil
	noRedirect := func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = notify.NewHardenedHTTPClient(cfg.Timeout, cfg.AllowedHosts)
	} else {
		cp := *cfg.HTTPClient
		cp.CheckRedirect = noRedirect
		cfg.HTTPClient = &cp
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	return &ExternalWebhookResolver{cfg: cfg, customClient: customClient}
}

// Name returns the stable identifier for the external webhook conflict resolver.
func (*ExternalWebhookResolver) Name() string {
	return "external-webhook"
}

// CanResolve validates that EndpointURL and Secret are configured and request inputs are valid.
func (r *ExternalWebhookResolver) CanResolve(_ context.Context, req Request) (bool, string) {
	if r == nil || strings.TrimSpace(r.cfg.EndpointURL) == "" {
		return false, "external conflict resolver webhook URL is not configured"
	}
	u, err := url.Parse(strings.TrimSpace(r.cfg.EndpointURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false, "invalid external conflict resolver webhook URL"
	}
	if !r.customClient {
		if err := notify.ValidateTargetURL(r.cfg.EndpointURL, r.cfg.AllowedHosts); err != nil {
			return false, err.Error()
		}
	}
	if strings.TrimSpace(r.cfg.Secret) == "" {
		return false, "external conflict resolver webhook secret is required"
	}
	if headRepo := strings.TrimSpace(req.HeadRepoFullName); headRepo != "" && !strings.EqualFold(headRepo, strings.TrimSpace(req.RepoFullName)) {
		return false, "fork pull requests are not eligible for automated external conflict resolution"
	}
	if req.PRNumber <= 0 || strings.TrimSpace(req.BaseSHA) == "" || strings.TrimSpace(req.HeadSHA) == "" {
		return false, "invalid conflict resolution request"
	}
	return true, ""
}

type webhookResolvePayload struct {
	RepoFullName     string `json:"repo_full_name"`
	HeadRepoFullName string `json:"head_repo_full_name,omitempty"`
	PRNumber         int    `json:"pr_number"`
	BaseBranch       string `json:"base_branch"`
	HeadBranch       string `json:"head_branch"`
	BaseSHA          string `json:"base_sha"`
	HeadSHA          string `json:"head_sha"`
}

type webhookResolveResponse struct {
	Resolved  bool   `json:"resolved"`
	NewHead   string `json:"new_head"`
	Summary   string `json:"summary"`
	SkippedBy string `json:"skipped_by"`
}

// SignPayload computes the canonical "sha256=<hex>" HMAC-SHA256 signature over "<timestamp>.<body>".
func SignPayload(secret, timestamp string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// VerifyPayloadSignature validates a received HMAC-SHA256 webhook signature in constant time.
func VerifyPayloadSignature(secret, timestamp string, body []byte, signature string) bool {
	if secret == "" || timestamp == "" || signature == "" {
		return false
	}
	expected := SignPayload(secret, timestamp, body)
	return hmac.Equal([]byte(strings.ToLower(strings.TrimSpace(signature))), []byte(expected))
}

// Resolve posts an HMAC-signed JSON conflict resolution request to the configured external worker.
func (r *ExternalWebhookResolver) Resolve(ctx context.Context, req Request) (Result, error) {
	if ok, reason := r.CanResolve(ctx, req); !ok {
		return Result{Resolved: false, SkippedBy: "disabled_or_invalid", Summary: reason}, nil
	}
	runCtx, cancel := context.WithTimeout(ctx, r.cfg.Timeout)
	defer cancel()

	body, err := json.Marshal(webhookResolvePayload(req))
	if err != nil {
		return Result{Resolved: false, Summary: err.Error()}, err
	}
	ts := strconv.FormatInt(r.cfg.Now().Unix(), 10)
	sig := SignPayload(r.cfg.Secret, ts, body)

	httpReq, err := http.NewRequestWithContext(runCtx, http.MethodPost, strings.TrimSpace(r.cfg.EndpointURL), bytes.NewReader(body))
	if err != nil {
		return Result{Resolved: false, Summary: err.Error()}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Set(TimestampHeader, ts)
	httpReq.Header.Set(SignatureHeader, sig)

	resp, err := r.cfg.HTTPClient.Do(httpReq)
	if err != nil {
		return Result{Resolved: false, Summary: err.Error()}, fmt.Errorf("external conflict resolver request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return Result{Resolved: false, Summary: err.Error()}, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return Result{
			Resolved: false,
			Summary:  fmt.Sprintf("external conflict resolver redirect blocked (HTTP %d)", resp.StatusCode),
		}, fmt.Errorf("external conflict resolver redirect blocked (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Result{
			Resolved: false,
			Summary:  fmt.Sprintf("external conflict resolver returned HTTP %d", resp.StatusCode),
		}, fmt.Errorf("external conflict resolver returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var parsed webhookResolveResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Result{Resolved: false, Summary: "invalid JSON response from external conflict resolver"}, err
	}
	if parsed.Resolved && strings.TrimSpace(parsed.NewHead) == "" {
		return Result{Resolved: false, Summary: "external resolver reported resolved=true without new_head"}, errors.New("missing new_head in external resolver response")
	}
	return Result{
		Resolved:  parsed.Resolved,
		NewHead:   strings.TrimSpace(parsed.NewHead),
		Summary:   strings.TrimSpace(parsed.Summary),
		SkippedBy: strings.TrimSpace(parsed.SkippedBy),
	}, nil
}
