package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/GeWuYou/mergerail/internal/forge"
)

// OAuthProviderOIDC identifies generic OpenID Connect OAuth2 authentication.
const OAuthProviderOIDC = "oidc"

type oauthProviderEndpoints struct {
	provider     string
	authorizeURL string
	tokenURL     string
	userInfoURL  string
	scopes       string
	userSource   string
}

type oidcDiscoveryCache struct {
	mu           sync.RWMutex
	issuer       string
	authorizeURL string
	tokenURL     string
	userInfoURL  string
	expiresAt    time.Time
}

func (s *Service) effectiveOAuthProvider() string {
	if p := strings.ToLower(strings.TrimSpace(s.opts.ForgeOAuthProvider)); p != "" {
		return p
	}
	if strings.TrimSpace(s.opts.OIDCIssuerURL) != "" || strings.TrimSpace(s.opts.OIDCAuthURL) != "" {
		return OAuthProviderOIDC
	}
	return s.opts.ForgeType
}

func (s *Service) resolveOAuthEndpoints(ctx context.Context) (oauthProviderEndpoints, error) {
	provider := s.effectiveOAuthProvider()
	switch provider {
	case forge.TypeGitHub:
		pubBase := githubWebBase(s.opts.ForgePublicURL)
		apiBase := githubAPIBase(s.opts.ForgeURL)
		webTokenBase := githubWebBase(s.opts.ForgeURL)
		return oauthProviderEndpoints{
			provider:     forge.TypeGitHub,
			authorizeURL: pubBase + "/login/oauth/authorize",
			tokenURL:     webTokenBase + "/login/oauth/access_token",
			userInfoURL:  apiBase + "/user",
			scopes:       "read:user user:email repo",
			userSource:   "github_oauth",
		}, nil
	case forge.TypeGitLab:
		pubBase := strings.TrimSuffix(strings.TrimRight(s.opts.ForgePublicURL, "/"), "/api/v4")
		intBase := strings.TrimSuffix(strings.TrimRight(s.opts.ForgeURL, "/"), "/api/v4")
		return oauthProviderEndpoints{
			provider:     forge.TypeGitLab,
			authorizeURL: pubBase + "/oauth/authorize",
			tokenURL:     intBase + "/oauth/token",
			userInfoURL:  intBase + "/api/v4/user",
			scopes:       "read_user api",
			userSource:   "gitlab_oauth",
		}, nil
	case OAuthProviderOIDC:
		return s.resolveOIDCEndpoints(ctx)
	default:
		pubBase := strings.TrimSuffix(strings.TrimRight(s.opts.ForgePublicURL, "/"), "/api/v1")
		intBase := strings.TrimSuffix(strings.TrimRight(s.opts.ForgeURL, "/"), "/api/v1")
		return oauthProviderEndpoints{
			provider:     provider,
			authorizeURL: pubBase + "/login/oauth/authorize",
			tokenURL:     intBase + "/login/oauth/access_token",
			userInfoURL:  intBase + "/api/v1/user",
			scopes:       "read:user write:repository read:organization",
			userSource:   provider + "_oauth",
		}, nil
	}
}

func (s *Service) resolveOIDCEndpoints(ctx context.Context) (oauthProviderEndpoints, error) {
	authURL := strings.TrimSpace(s.opts.OIDCAuthURL)
	tokenURL := strings.TrimSpace(s.opts.OIDCTokenURL)
	userInfoURL := strings.TrimSpace(s.opts.OIDCUserInfoURL)
	if (authURL == "" || tokenURL == "" || userInfoURL == "") && strings.TrimSpace(s.opts.OIDCIssuerURL) != "" {
		discAuth, discTok, discUser, err := s.discoverOIDC(ctx, strings.TrimRight(strings.TrimSpace(s.opts.OIDCIssuerURL), "/"))
		if err != nil {
			return oauthProviderEndpoints{}, err
		}
		if authURL == "" {
			authURL = discAuth
		}
		if tokenURL == "" {
			tokenURL = discTok
		}
		if userInfoURL == "" {
			userInfoURL = discUser
		}
	}
	if authURL == "" || tokenURL == "" || userInfoURL == "" {
		return oauthProviderEndpoints{}, fmt.Errorf("oidc endpoints incomplete (authorize/token/userinfo required)")
	}
	scopes := strings.TrimSpace(s.opts.OIDCScopes)
	if scopes == "" {
		scopes = "openid profile email"
	}
	return oauthProviderEndpoints{
		provider:     OAuthProviderOIDC,
		authorizeURL: authURL,
		tokenURL:     tokenURL,
		userInfoURL:  userInfoURL,
		scopes:       scopes,
		userSource:   "oidc_oauth",
	}, nil
}

func (s *Service) discoverOIDC(ctx context.Context, issuer string) (string, string, string, error) {
	if s.oidcCache != nil {
		s.oidcCache.mu.RLock()
		if s.oidcCache.issuer == issuer && s.now().Before(s.oidcCache.expiresAt) {
			a, t, u := s.oidcCache.authorizeURL, s.oidcCache.tokenURL, s.oidcCache.userInfoURL
			s.oidcCache.mu.RUnlock()
			return a, t, u, nil
		}
		s.oidcCache.mu.RUnlock()
	}
	wellKnown := issuer + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wellKnown, nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return "", "", "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", "", fmt.Errorf("oidc discovery returned %d", resp.StatusCode)
	}
	var doc struct {
		AuthorizationEndpoint string `json:"authorization_endpoint"`
		TokenEndpoint         string `json:"token_endpoint"`
		UserInfoEndpoint      string `json:"userinfo_endpoint"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", "", "", err
	}
	if s.oidcCache != nil {
		s.oidcCache.mu.Lock()
		s.oidcCache.issuer = issuer
		s.oidcCache.authorizeURL = doc.AuthorizationEndpoint
		s.oidcCache.tokenURL = doc.TokenEndpoint
		s.oidcCache.userInfoURL = doc.UserInfoEndpoint
		s.oidcCache.expiresAt = s.now().Add(1 * time.Hour)
		s.oidcCache.mu.Unlock()
	}
	return doc.AuthorizationEndpoint, doc.TokenEndpoint, doc.UserInfoEndpoint, nil
}

func githubWebBase(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	trimmed = strings.TrimSuffix(trimmed, "/api/v3")
	if u, err := url.Parse(trimmed); err == nil && strings.EqualFold(u.Host, "api.github.com") {
		return "https://github.com"
	}
	if trimmed == "" {
		return "https://github.com"
	}
	return trimmed
}

func githubAPIBase(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" || strings.EqualFold(trimmed, "https://github.com") || strings.EqualFold(trimmed, "http://github.com") {
		return "https://api.github.com"
	}
	return trimmed
}

func parseProviderOAuthUser(provider string, body []byte) (forgeOAuthUser, error) {
	switch provider {
	case forge.TypeGitHub:
		var gh struct {
			ID        int64  `json:"id"`
			Login     string `json:"login"`
			Name      string `json:"name"`
			Email     string `json:"email"`
			AvatarURL string `json:"avatar_url"`
			SiteAdmin bool   `json:"site_admin"`
		}
		if err := json.Unmarshal(body, &gh); err != nil {
			return forgeOAuthUser{}, err
		}
		return forgeOAuthUser{
			ID:         gh.ID,
			ExternalID: strconv.FormatInt(gh.ID, 10),
			Login:      strings.TrimSpace(gh.Login),
			FullName:   strings.TrimSpace(gh.Name),
			Email:      strings.TrimSpace(gh.Email),
			AvatarURL:  strings.TrimSpace(gh.AvatarURL),
			IsAdmin:    gh.SiteAdmin,
		}, nil
	case forge.TypeGitLab:
		var gl struct {
			ID        int64  `json:"id"`
			Username  string `json:"username"`
			Name      string `json:"name"`
			Email     string `json:"email"`
			AvatarURL string `json:"avatar_url"`
			IsAdmin   bool   `json:"is_admin"`
		}
		if err := json.Unmarshal(body, &gl); err != nil {
			return forgeOAuthUser{}, err
		}
		return forgeOAuthUser{
			ID:         gl.ID,
			ExternalID: strconv.FormatInt(gl.ID, 10),
			Login:      strings.TrimSpace(gl.Username),
			FullName:   strings.TrimSpace(gl.Name),
			Email:      strings.TrimSpace(gl.Email),
			AvatarURL:  strings.TrimSpace(gl.AvatarURL),
			IsAdmin:    gl.IsAdmin,
		}, nil
	case OAuthProviderOIDC:
		var oidc struct {
			Sub               string `json:"sub"`
			PreferredUsername string `json:"preferred_username"`
			Nickname          string `json:"nickname"`
			Name              string `json:"name"`
			Email             string `json:"email"`
			Picture           string `json:"picture"`
		}
		if err := json.Unmarshal(body, &oidc); err != nil {
			return forgeOAuthUser{}, err
		}
		login := strings.TrimSpace(oidc.PreferredUsername)
		if login == "" {
			login = strings.TrimSpace(oidc.Nickname)
		}
		if login == "" && strings.Contains(oidc.Email, "@") {
			login = strings.TrimSpace(strings.SplitN(oidc.Email, "@", 2)[0])
		}
		if login == "" {
			login = strings.TrimSpace(oidc.Sub)
		}
		return forgeOAuthUser{
			ExternalID: strings.TrimSpace(oidc.Sub),
			Login:      login,
			FullName:   strings.TrimSpace(oidc.Name),
			Email:      strings.TrimSpace(oidc.Email),
			AvatarURL:  strings.TrimSpace(oidc.Picture),
		}, nil
	default:
		var u forgeOAuthUser
		if err := json.Unmarshal(body, &u); err != nil {
			return forgeOAuthUser{}, err
		}
		u.ExternalID = strconv.FormatInt(u.ID, 10)
		return u, nil
	}
}
