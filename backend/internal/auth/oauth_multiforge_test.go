package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/store/sqlite"
)

func TestMultiForgeOAuth2GitHubProvider(t *testing.T) {
	ctx := context.Background()
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login/oauth/access_token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "gho_abc"})
		case "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 77, "login": "octo", "name": "Octo Cat", "email": "octo@example.com", "site_admin": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ghSrv.Close()

	st := sqlite.OpenTest(t)
	ghSvc, err := NewService(ctx, st, Options{
		ForgeType:              forge.TypeGitHub,
		ForgeURL:               ghSrv.URL,
		ForgePublicURL:         ghSrv.URL,
		ForgeOAuthClientID:     "gh-cid",
		ForgeOAuthClientSecret: "gh-secret",
		HTTPClient:             ghSrv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ghEps, err := ghSvc.resolveOAuthEndpoints(ctx)
	if err != nil || !strings.HasSuffix(ghEps.authorizeURL, "/login/oauth/authorize") || ghEps.userSource != "github_oauth" {
		t.Fatalf("unexpected github oauth endpoints: %+v err=%v", ghEps, err)
	}
	ghUser, err := ghSvc.fetchForgeUser(ctx, "gho_abc")
	if err != nil || ghUser.Login != "octo" || !ghUser.IsAdmin {
		t.Fatalf("unexpected github user: %+v err=%v", ghUser, err)
	}
}

func TestMultiForgeOAuth2GitLabProvider(t *testing.T) {
	ctx := context.Background()
	glSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "gl_abc"})
		case "/api/v4/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 88, "username": "tanuki", "name": "Tanuki", "email": "tanuki@example.com"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer glSrv.Close()

	st := sqlite.OpenTest(t)
	glSvc, err := NewService(ctx, st, Options{
		ForgeType:              forge.TypeGitLab,
		ForgeURL:               glSrv.URL,
		ForgePublicURL:         glSrv.URL,
		ForgeOAuthClientID:     "gl-cid",
		ForgeOAuthClientSecret: "gl-secret",
		HTTPClient:             glSrv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	glEps, err := glSvc.resolveOAuthEndpoints(ctx)
	if err != nil || !strings.HasSuffix(glEps.authorizeURL, "/oauth/authorize") || glEps.userSource != "gitlab_oauth" {
		t.Fatalf("unexpected gitlab oauth endpoints: %+v err=%v", glEps, err)
	}
	glUser, err := glSvc.fetchForgeUser(ctx, "gl_abc")
	if err != nil || glUser.Login != "tanuki" {
		t.Fatalf("unexpected gitlab user: %+v err=%v", glUser, err)
	}
}

func TestMultiForgeOAuth2OIDCProvider(t *testing.T) {
	ctx := context.Background()
	var oidcSrv *httptest.Server
	oidcSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"authorization_endpoint": oidcSrv.URL + "/authorize",
				"token_endpoint":         oidcSrv.URL + "/token",
				"userinfo_endpoint":      oidcSrv.URL + "/userinfo",
			})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                "sub-12345",
				"preferred_username": "alice.oidc",
				"name":               "Alice OIDC",
				"email":              "alice@corp.example",
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer oidcSrv.Close()

	st := sqlite.OpenTest(t)
	oidcSvc, err := NewService(ctx, st, Options{
		ForgeType:              forge.TypeGitHub,
		ForgeURL:               oidcSrv.URL,
		ForgeOAuthClientID:     "oidc-cid",
		ForgeOAuthClientSecret: "oidc-secret",
		ForgeOAuthProvider:     OAuthProviderOIDC,
		OIDCIssuerURL:          oidcSrv.URL,
		HTTPClient:             oidcSrv.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !oidcSvc.ForgeOAuthEnabled() {
		t.Fatal("expected OIDC OAuth to be enabled")
	}
	oidcEps, err := oidcSvc.resolveOAuthEndpoints(ctx)
	if err != nil || oidcEps.userSource != "oidc_oauth" || oidcEps.tokenURL != oidcSrv.URL+"/token" {
		t.Fatalf("unexpected OIDC endpoints: %+v err=%v", oidcEps, err)
	}
	oidcUser, err := oidcSvc.fetchForgeUser(ctx, "oidc_tok")
	if err != nil || oidcUser.Login != "alice.oidc" || oidcUser.ExternalID != "sub-12345" {
		t.Fatalf("unexpected OIDC user: %+v err=%v", oidcUser, err)
	}
}
