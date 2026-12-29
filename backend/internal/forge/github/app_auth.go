package github

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// AppAuthConfig configures GitHub App RS256 JWT authentication and installation token exchange.
type AppAuthConfig struct {
	AppID          int64
	InstallationID int64
	PrivateKeyPEM  string
	// OnTokenRefreshed is an optional persistence hook invoked whenever an installation token is refreshed.
	OnTokenRefreshed func(ctx context.Context, installationID int64, expiresAt time.Time)
}

// AppTokenProvider signs RS256 GitHub App JWTs and caches short-lived installation access tokens.
type AppTokenProvider struct {
	appID          int64
	installationID int64
	privateKey     *rsa.PrivateKey
	baseURL        string
	httpClient     *http.Client
	now            func() time.Time
	onRefreshed    func(ctx context.Context, installationID int64, expiresAt time.Time)

	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

// NewAppTokenProvider parses the RSA private key and builds a caching installation token provider.
func NewAppTokenProvider(baseURL string, cfg AppAuthConfig, httpClient *http.Client) (*AppTokenProvider, error) {
	if cfg.AppID <= 0 {
		return nil, errors.New("github app auth: app_id must be > 0")
	}
	if cfg.InstallationID <= 0 {
		return nil, errors.New("github app auth: installation_id must be > 0")
	}
	key, err := parseRSAPrivateKey(cfg.PrivateKeyPEM)
	if err != nil {
		return nil, fmt.Errorf("github app auth: %w", err)
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &AppTokenProvider{
		appID:          cfg.AppID,
		installationID: cfg.InstallationID,
		privateKey:     key,
		baseURL:        normalizeBaseURL(baseURL),
		httpClient:     httpClient,
		now:            func() time.Time { return time.Now().UTC() },
		onRefreshed:    cfg.OnTokenRefreshed,
	}, nil
}

// Token returns a valid installation access token, refreshing it when empty or within 2 minutes of expiry.
func (p *AppTokenProvider) Token(ctx context.Context) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()
	if p.token != "" && now.Add(2*time.Minute).Before(p.expiresAt) {
		return p.token, nil
	}
	jwtStr, err := p.SignAppJWT(now)
	if err != nil {
		return "", err
	}
	tok, exp, err := p.exchangeInstallationToken(ctx, jwtStr)
	if err != nil {
		return "", err
	}
	p.token = tok
	p.expiresAt = exp
	if p.onRefreshed != nil {
		p.onRefreshed(ctx, p.installationID, exp)
	}
	return p.token, nil
}

// SignAppJWT produces an RS256-signed GitHub App JWT valid for 9 minutes (clock-skew adjusted by -60s).
func (p *AppTokenProvider) SignAppJWT(now time.Time) (string, error) {
	headerJSON := `{"alg":"RS256","typ":"JWT"}`
	payloadMap := map[string]any{
		"iat": now.Add(-60 * time.Second).Unix(),
		"exp": now.Add(9 * time.Minute).Unix(),
		"iss": strconv.FormatInt(p.appID, 10),
	}
	payloadJSON, err := json.Marshal(payloadMap)
	if err != nil {
		return "", err
	}
	encHeader := base64.RawURLEncoding.EncodeToString([]byte(headerJSON))
	encPayload := base64.RawURLEncoding.EncodeToString(payloadJSON)
	signingInput := encHeader + "." + encPayload

	digest := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign github app jwt: %w", err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

func (p *AppTokenProvider) exchangeInstallationToken(ctx context.Context, jwtStr string) (string, time.Time, error) {
	endpoint := fmt.Sprintf("%s/app/installations/%d/access_tokens", p.baseURL, p.installationID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, nil)
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Authorization", "Bearer "+jwtStr)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return "", time.Time{}, classifyTransportError("github", http.MethodPost, "/app/installations/access_tokens", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", time.Time{}, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractErrorMessage(raw, resp.Status)
		return "", time.Time{}, classifyHTTPError("github", http.MethodPost, "/app/installations/access_tokens", resp.StatusCode, resp.Header, msg)
	}
	var res struct {
		Token     string `json:"token"`
		ExpiresAt string `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return "", time.Time{}, fmt.Errorf("decode installation token response: %w", err)
	}
	if strings.TrimSpace(res.Token) == "" {
		return "", time.Time{}, errors.New("github installation token response missing token")
	}
	exp := parseOptionalRFC3339(res.ExpiresAt)
	if exp.IsZero() {
		exp = p.now().Add(55 * time.Minute)
	}
	return strings.TrimSpace(res.Token), exp, nil
}

func parseRSAPrivateKey(rawPEM string) (*rsa.PrivateKey, error) {
	trimmed := strings.TrimSpace(rawPEM)
	if trimmed == "" {
		return nil, errors.New("private key PEM is required")
	}
	// Support env vars with literal "\n" escapes.
	trimmed = strings.ReplaceAll(trimmed, `\n`, "\n")
	block, _ := pem.Decode([]byte(trimmed))
	if block == nil {
		return nil, errors.New("failed to decode PEM block for RSA private key")
	}
	if key, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse RSA private key: %w", err)
	}
	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not an RSA key")
	}
	return rsaKey, nil
}
