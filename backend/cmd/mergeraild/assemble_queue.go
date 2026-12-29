package main

import (
	"context"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/GeWuYou/mergerail/internal/config"
	"github.com/GeWuYou/mergerail/internal/forge"
	"github.com/GeWuYou/mergerail/internal/gitops"
	"github.com/GeWuYou/mergerail/internal/notify"
	"github.com/GeWuYou/mergerail/internal/policy"
	"github.com/GeWuYou/mergerail/internal/resolver"
	"github.com/GeWuYou/mergerail/internal/runnermon"
	"github.com/GeWuYou/mergerail/internal/scheduler"
	"github.com/GeWuYou/mergerail/internal/settings"
	"github.com/GeWuYou/mergerail/internal/store"
	"github.com/GeWuYou/mergerail/internal/telemetry"
)

type engineWebhookBridge struct {
	engine *scheduler.Engine
}

func (b engineWebhookBridge) NotifyRepo(owner, repo string) {
	b.engine.NotifyRepo(owner, repo)
}

func (b engineWebhookBridge) BotLogin() string {
	if u, ok := b.engine.BotUser(); ok {
		return u.Login
	}
	return ""
}

func buildConflictResolver(cfg config.Config, caps forge.Capabilities, tokenProvider func(context.Context) (string, error)) resolver.ConflictResolver {
	mode := strings.ToLower(strings.TrimSpace(cfg.ConflictResolver))
	baseURL := normalizeResolverBaseURL(cfg.ForgeURL)
	workDir := resolver.DefaultWorkDir(cfg.GitCacheDir)
	var cmdRunner resolver.CommandRunner
	if cfg.LockfileRegenEnabled {
		cmdRunner = resolver.NewExecCommandRunner(0)
	}
	newLockfile := func() *resolver.DeterministicLockfileResolver {
		return resolver.NewDeterministicLockfileResolver(resolver.LockfileResolverConfig{
			Enabled:         true,
			WorkDir:         workDir,
			BaseURL:         baseURL,
			Token:           cfg.ForgeToken,
			TokenProvider:   tokenProvider,
			PRRefFormat:     caps.PRRefFormat,
			GitAuthUsername: caps.GitAuthUsername,
			CommandRunner:   cmdRunner,
		})
	}
	newRebase := func() *resolver.RebaseFirstResolver {
		return resolver.NewRebaseFirstResolver(resolver.RebaseResolverConfig{
			Enabled:         true,
			WorkDir:         workDir,
			BaseURL:         baseURL,
			Token:           cfg.ForgeToken,
			TokenProvider:   tokenProvider,
			PRRefFormat:     caps.PRRefFormat,
			GitAuthUsername: caps.GitAuthUsername,
		})
	}
	switch mode {
	case "noop":
		return resolver.NoopResolver{}
	case "lockfile":
		return newLockfile()
	case "rebase":
		return newRebase()
	case "webhook":
		return resolver.NewExternalWebhookResolver(resolver.ExternalWebhookConfig{
			EndpointURL:  cfg.ResolverWebhookURL,
			Secret:       cfg.ResolverWebhookSecret,
			AllowedHosts: cfg.NotifyAllowedHosts,
		})
	case "chain":
		chain := []resolver.ConflictResolver{newRebase(), newLockfile()}
		if strings.TrimSpace(cfg.ResolverWebhookURL) != "" {
			chain = append(chain, resolver.NewExternalWebhookResolver(resolver.ExternalWebhookConfig{
				EndpointURL:  cfg.ResolverWebhookURL,
				Secret:       cfg.ResolverWebhookSecret,
				AllowedHosts: cfg.NotifyAllowedHosts,
			}))
		}
		return &resolver.ChainResolver{Resolvers: chain}
	default:
		if cfg.AutoResolveLockfiles {
			return newLockfile()
		}
		return resolver.NoopResolver{}
	}
}

func normalizeResolverBaseURL(rawURL string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(rawURL), "/")
	for _, suffix := range []string{"/api/v1", "/api/v3", "/api/v4"} {
		trimmed = strings.TrimSuffix(trimmed, suffix)
	}
	if u, err := url.Parse(trimmed); err == nil && strings.EqualFold(u.Host, "api.github.com") {
		return "https://github.com"
	}
	return trimmed
}

func assembleQueue(
	ctx context.Context,
	cfg config.Config,
	st store.Store,
	fc forge.Client,
	settingsMgr *settings.Manager,
	notifier *notify.WebhookNotifier,
	tracer *telemetry.Tracer,
	logger *slog.Logger,
) (*policy.Manager, *scheduler.Engine, *runnermon.Monitor, error) {
	bootstrap, err := config.LoadBootstrapPolicy(cfg.BootstrapConfig)
	if err != nil {
		return nil, nil, nil, err
	}
	pm, err := policy.NewManager(ctx, st, fc, bootstrap)
	if err != nil {
		return nil, nil, nil, err
	}
	caps := forge.CapabilitiesOf(fc, cfg.ForgeType)
	var tokenProvider func(context.Context) (string, error)
	if tp, ok := fc.(interface {
		CurrentToken(context.Context) (string, error)
	}); ok {
		tokenProvider = tp.CurrentToken
	}
	leaseTTL := time.Duration(cfg.Storage.LeaseTTLSec) * time.Second
	if leaseTTL <= 0 {
		leaseTTL = 30 * time.Second
	}
	eng := scheduler.NewEngine(st, fc, pm, buildConflictResolver(cfg, caps, tokenProvider), logger).
		WithForgeType(cfg.ForgeType).
		WithForgeURLs(cfg.ForgeURL, cfg.ForgePublicURL).
		WithPublicURL(cfg.PublicURL).
		WithPRStatusRepos(cfg.PRStatusRepos).
		WithSettingsProvider(settingsMgr).
		WithNotifier(notifier).
		WithLeaderLease(cfg.Storage.InstanceID, leaseTTL).
		WithTracer(tracer).
		WithGitBuilder(gitops.NewExecBuilder(cfg.GitCacheDir, cfg.ForgeURL, cfg.ForgeToken).
			WithForgeCapabilities(caps).
			WithTokenProvider(tokenProvider))
	runnerMon := runnermon.New(runnermon.Options{
		ForgeClient:  fc,
		BotUser:      eng.BotUser,
		KnownRepos:   st.ListKnownRepos,
		GlobalPolicy: pm.Global,
		Logger:       logger,
	})
	eng.WithRunnerMonitor(runnerMon)
	return pm, eng, runnerMon, nil
}
