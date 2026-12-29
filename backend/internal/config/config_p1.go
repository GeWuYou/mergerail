package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/GeWuYou/mergerail/internal/forge"
)

func finalizeLoadedConfig(cfg *Config) error {
	if err := loadP1Config(cfg); err != nil {
		return err
	}
	if err := loadP2Config(cfg); err != nil {
		return err
	}
	return cfg.Validate()
}

func loadP1Config(cfg *Config) error {
	var err error
	cfg.WebhookSecretSecondary = strings.TrimSpace(os.Getenv("MERGERAIL_WEBHOOK_SECRET_SECONDARY"))
	cfg.GitHubAppID, err = envInt64OrDefault("MERGERAIL_GITHUB_APP_ID", 0)
	if err != nil {
		return err
	}
	cfg.GitHubAppInstallationID, err = envInt64OrDefault("MERGERAIL_GITHUB_APP_INSTALLATION_ID", 0)
	if err != nil {
		return err
	}
	cfg.GitHubAppPrivateKey = strings.TrimSpace(os.Getenv("MERGERAIL_GITHUB_APP_PRIVATE_KEY"))
	cfg.GitHubAppPrivateKeyPath = strings.TrimSpace(os.Getenv("MERGERAIL_GITHUB_APP_PRIVATE_KEY_PATH"))
	if cfg.GitHubAppPrivateKey == "" && cfg.GitHubAppPrivateKeyPath != "" {
		raw, readErr := os.ReadFile(cfg.GitHubAppPrivateKeyPath) //nolint:gosec // G304: operator-configured GitHub App private key path
		if readErr != nil {
			return fmt.Errorf("read MERGERAIL_GITHUB_APP_PRIVATE_KEY_PATH: %w", readErr)
		}
		cfg.GitHubAppPrivateKey = strings.TrimSpace(string(raw))
	}
	cfg.ForgeOAuthProvider = strings.ToLower(strings.TrimSpace(os.Getenv("MERGERAIL_FORGE_OAUTH_PROVIDER")))
	cfg.OIDCIssuerURL = strings.TrimRight(strings.TrimSpace(os.Getenv("MERGERAIL_OIDC_ISSUER_URL")), "/")
	cfg.OIDCAuthURL = strings.TrimSpace(os.Getenv("MERGERAIL_OIDC_AUTH_URL"))
	cfg.OIDCTokenURL = strings.TrimSpace(os.Getenv("MERGERAIL_OIDC_TOKEN_URL"))
	cfg.OIDCUserInfoURL = strings.TrimSpace(os.Getenv("MERGERAIL_OIDC_USERINFO_URL"))
	cfg.OIDCScopes = strings.TrimSpace(os.Getenv("MERGERAIL_OIDC_SCOPES"))
	cfg.ResolverWebhookURL = strings.TrimSpace(os.Getenv("MERGERAIL_RESOLVER_WEBHOOK_URL"))
	cfg.ResolverWebhookSecret = strings.TrimSpace(os.Getenv("MERGERAIL_RESOLVER_WEBHOOK_SECRET"))
	cfg.LockfileRegenEnabled, err = envBoolOrDefault("MERGERAIL_LOCKFILE_REGEN_ENABLED", false)
	return err
}

// HasGitHubAppAuth reports whether complete GitHub App installation credentials are configured.
func (c Config) HasGitHubAppAuth() bool {
	return strings.EqualFold(strings.TrimSpace(c.ForgeType), forge.TypeGitHub) &&
		c.GitHubAppID > 0 &&
		c.GitHubAppInstallationID > 0 &&
		strings.TrimSpace(c.GitHubAppPrivateKey) != ""
}

func (c Config) validateP1Config() error {
	if c.ForgeToken == "" && !c.HasGitHubAppAuth() {
		return errors.New("MERGERAIL_FORGE_TOKEN is required (or configure MERGERAIL_GITHUB_APP_ID, MERGERAIL_GITHUB_APP_INSTALLATION_ID, and MERGERAIL_GITHUB_APP_PRIVATE_KEY for GitHub App auth)")
	}
	if c.WebhookSecret == "" && c.WebhookSecretSecondary == "" && !c.AllowUnsignedWebhooks {
		return errors.New("MERGERAIL_WEBHOOK_SECRET is required (or opt in explicitly with --allow-unsigned-webhooks / MERGERAIL_ALLOW_UNSIGNED_WEBHOOKS=true for local development)")
	}
	if c.ForgeOAuthProvider != "" {
		switch c.ForgeOAuthProvider {
		case forge.TypeGitea, forge.TypeForgejo, forge.TypeGitHub, forge.TypeGitLab, "oidc":
		default:
			return fmt.Errorf("MERGERAIL_FORGE_OAUTH_PROVIDER must be gitea, forgejo, github, gitlab, or oidc: %q", c.ForgeOAuthProvider)
		}
	}
	for _, pair := range [][2]string{
		{"MERGERAIL_OIDC_ISSUER_URL", c.OIDCIssuerURL},
		{"MERGERAIL_OIDC_AUTH_URL", c.OIDCAuthURL},
		{"MERGERAIL_OIDC_TOKEN_URL", c.OIDCTokenURL},
		{"MERGERAIL_OIDC_USERINFO_URL", c.OIDCUserInfoURL},
		{"MERGERAIL_RESOLVER_WEBHOOK_URL", c.ResolverWebhookURL},
	} {
		if err := validateHTTPURL(pair[0], pair[1], false); err != nil {
			return err
		}
	}
	if c.ConflictResolver != "" {
		switch c.ConflictResolver {
		case "noop", "lockfile", "rebase", "webhook", "chain":
		default:
			return fmt.Errorf("MERGERAIL_CONFLICT_RESOLVER must be noop, lockfile, rebase, webhook, or chain: %q", c.ConflictResolver)
		}
	}
	return nil
}

func envInt64OrDefault(key string, fallback int64) (int64, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s: invalid integer value %q: %w", key, raw, err)
	}
	return n, nil
}
