package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/GeWuYou/mergerail/internal/domain"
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

func TestOIDCNoEmailPrefixTakeoverAndCrossProviderIsolation(t *testing.T) {
	ctx := context.Background()
	st := sqlite.OpenTest(t)

	// Seed break-glass admin and a pre-provisioned manual "alice" + gitea_oauth "bob".
	bg, err := st.EnsureBreakGlassUser(ctx)
	if err != nil || bg.Username != "admin-token" || bg.Source != "break_glass" {
		t.Fatalf("EnsureBreakGlassUser: %+v err=%v", bg, err)
	}
	manualAlice, err := st.CreateUser(ctx, domain.User{
		Username: "alice", DisplayName: "Manual Alice", Role: "admin", Source: "manual",
	})
	if err != nil {
		t.Fatalf("CreateUser manual alice: %v", err)
	}
	giteaBob, err := st.UpsertUserByExternal(ctx, domain.User{
		Username: "bob", DisplayName: "Gitea Bob", Source: "gitea_oauth", ExternalID: "gitea-10", Role: "admin",
	}, "admin")
	if err != nil {
		t.Fatalf("UpsertUserByExternal gitea bob: %v", err)
	}

	// 1. OIDC user without preferred_username must NOT derive login from email prefix ("alice@evil.example").
	parsed, err := parseProviderOAuthUser(OAuthProviderOIDC, []byte(`{
		"sub": "oidc-sub-999",
		"email": "alice@evil.example",
		"name": "Attacker"
	}`))
	if err != nil {
		t.Fatalf("parseProviderOAuthUser: %v", err)
	}
	if parsed.Login != "oidc-sub-999" || parsed.ExternalID != "oidc-sub-999" {
		t.Fatalf("expected OIDC login to fall back to sub instead of email prefix, got %+v", parsed)
	}
	upserted, err := st.UpsertUserByExternal(ctx, domain.User{
		Username: parsed.Login, DisplayName: parsed.FullName, Email: parsed.Email, Source: "oidc_oauth", ExternalID: parsed.ExternalID,
	}, "viewer")
	if err != nil {
		t.Fatalf("UpsertUserByExternal oidc: %v", err)
	}
	if upserted.ID == manualAlice.ID || upserted.Role != "viewer" {
		t.Fatalf("OIDC email prefix must never hijack manual admin account: got %+v manual=%+v", upserted, manualAlice)
	}

	// 2. Missing sub must be rejected.
	if _, err := parseProviderOAuthUser(OAuthProviderOIDC, []byte(`{"preferred_username":"alice","email":"alice@corp.example"}`)); err == nil {
		t.Fatal("expected error when OIDC sub is missing")
	}

	// 3. Cross-provider username collision must NOT take over existing gitea_oauth or break_glass user.
	if _, err := st.UpsertUserByExternal(ctx, domain.User{
		Username: "bob", DisplayName: "OIDC Bob", Source: "oidc_oauth", ExternalID: "oidc-bob",
	}, "viewer"); err == nil {
		t.Fatal("expected unique username conflict rather than cross-provider takeover of gitea_oauth bob")
	}
	reloadedBob, err := st.GetUserByID(ctx, giteaBob.ID)
	if err != nil || reloadedBob == nil || reloadedBob.Source != "gitea_oauth" || reloadedBob.ExternalID != "gitea-10" {
		t.Fatalf("gitea_oauth bob must remain untouched: %+v err=%v", reloadedBob, err)
	}
	if _, err := st.UpsertUserByExternal(ctx, domain.User{
		Username: "admin-token", DisplayName: "Spoof", Source: "oidc_oauth", ExternalID: "oidc-bg",
	}, "viewer"); err == nil {
		t.Fatal("expected rejection rather than break_glass takeover")
	}
	reloadedBG, err := st.GetUserByID(ctx, bg.ID)
	if err != nil || reloadedBG == nil || reloadedBG.Source != "break_glass" {
		t.Fatalf("break_glass admin must remain untouched: %+v err=%v", reloadedBG, err)
	}
}
